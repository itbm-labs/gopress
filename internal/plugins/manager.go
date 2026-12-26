package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/models"
)

// PluginHealth summarizes runtime process health for the Admin Site Health screen.
type PluginHealth struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Version      string  `json:"version"`
	Running      bool    `json:"running"`
	CrashCount   int     `json:"crash_count"`
	RPCCount     int64   `json:"rpc_count"`
	RPCErrors    int64   `json:"rpc_errors"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

type runningProcess struct {
	manifest   *Manifest
	client     *goplugin.Client
	loaded     *LoadedPlugin
	stopCh     chan struct{}
	crashCount int
	tempDir    string
}

// Manager discovers, validates, spawns, supervises, hot-reloads, and shuts down
// out-of-process gRPC plugin binaries via HashiCorp go-plugin.
type Manager struct {
	pluginsDir string
	logger     *slog.Logger
	dispatcher *Dispatcher
	hostServer *HostServer
	dataDir    string
	sandbox    SandboxMode

	// lifecycle serializes activation, deactivation, and crash respawns, so that a
	// respawn cannot re-register a plugin that is being deactivated or replaced.
	lifecycle sync.Mutex
	// retryAt holds back Sync from plugins that failed to start. The lifecycle lock guards it.
	retryAt map[string]time.Time

	mu      sync.RWMutex
	running map[string]*runningProcess
}

// NewManager returns a manager for the plugins in pluginsDir. Each plugin gets its own
// directory in dataDir, where it can keep files.
func NewManager(
	pluginsDir string,
	dataDir string,
	sandbox SandboxMode,
	logger *slog.Logger,
	dispatcher *Dispatcher,
	hostServer *HostServer,
) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if hostServer != nil {
		hostServer.activeOn = dispatcher.ActiveOn
	}
	return &Manager{
		pluginsDir: pluginsDir,
		logger:     logger,
		dispatcher: dispatcher,
		hostServer: hostServer,
		dataDir:    dataDir,
		sandbox:    sandbox,
		running:    make(map[string]*runningProcess),
		retryAt:    make(map[string]time.Time),
	}
}

func (m *Manager) PluginsDir() string      { return m.pluginsDir }
func (m *Manager) Dispatcher() *Dispatcher { return m.dispatcher }

// Discover scans pluginsDir for valid plugin directories containing manifest.json.
func (m *Manager) Discover() ([]*Manifest, error) {
	entries, err := os.ReadDir(m.pluginsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var manifests []*Manifest
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		manifest, err := ParseManifest(filepath.Join(m.pluginsDir, entry.Name()))
		if err != nil {
			m.logger.Warn("skipping invalid plugin manifest", "dir", entry.Name(), "err", err)
			continue
		}
		manifests = append(manifests, manifest)
	}
	sort.Slice(manifests, func(i, j int) bool { return manifests[i].ID < manifests[j].ID })
	return manifests, nil
}

// FindManifest locates a discovered plugin manifest by its ID.
func (m *Manager) FindManifest(pluginID string) (*Manifest, error) {
	list, err := m.Discover()
	if err != nil {
		return nil, err
	}
	for _, mf := range list {
		if mf.ID == pluginID {
			return mf, nil
		}
	}
	return nil, fmt.Errorf("plugin %q not found in %s", pluginID, m.pluginsDir)
}

// Activate spawns the plugin subprocess, establishes bidirectional gRPC with HostService,
// and wires all hooks and custom capabilities into GoPress without restarting the binary.
func (m *Manager) Activate(ctx context.Context, pluginID string) (*Manifest, error) {
	manifest, err := m.FindManifest(pluginID)
	if err != nil {
		return nil, err
	}
	return manifest, m.ActivateManifest(ctx, manifest)
}

// ActivateManifest spawns and activates a parsed manifest directly.
func (m *Manager) ActivateManifest(ctx context.Context, manifest *Manifest) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()

	// Stop any previous instance so that activating a running plugin reloads it.
	m.stop(manifest.ID)
	return m.start(ctx, manifest)
}

// syncRetryDelay is the time that Sync waits before it starts a failed plugin again.
const syncRetryDelay = time.Minute

// Sync makes this process run exactly the plugins in sites, which maps the ID of each
// active plugin to the sites on which it is active. The database holds the list, so each
// server and queue worker calls Sync regularly to follow changes made by other processes.
func (m *Manager) Sync(ctx context.Context, sites map[string][]int64) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.dispatcher.SetActiveSites(sites)

	m.mu.RLock()
	running := slices.Collect(maps.Keys(m.running))
	m.mu.RUnlock()
	for _, id := range running {
		if len(sites[id]) == 0 {
			m.stop(id)
		}
	}

	var errs []error
	for _, id := range slices.Sorted(maps.Keys(sites)) {
		if len(sites[id]) == 0 || slices.Contains(running, id) || time.Now().Before(m.retryAt[id]) {
			continue
		}
		manifest, err := m.FindManifest(id)
		if err == nil {
			err = m.start(ctx, manifest)
		}
		if err != nil {
			m.retryAt[id] = time.Now().Add(syncRetryDelay)
			errs = append(errs, fmt.Errorf("start plugin %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// start does the work of ActivateManifest for callers that hold the lifecycle lock.
func (m *Manager) start(ctx context.Context, manifest *Manifest) error {
	delete(m.retryAt, manifest.ID)

	proc, err := m.spawnProcess(ctx, manifest, 0)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.running[manifest.ID] = proc
	m.mu.Unlock()

	if len(manifest.Capabilities) > 0 {
		models.RegisterPluginCapabilities(manifest.Capabilities)
	}

	go m.supervise(manifest, proc)
	return nil
}

// pluginCommand returns the command that runs a plugin, in the sandbox when possible.
func (m *Manager) pluginCommand(manifest *Manifest, dirs pluginDirs) (*exec.Cmd, error) {
	binary, err := manifest.ExecutablePath()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary)
	if m.sandbox == SandboxOff {
		return cmd, nil
	}
	if err := sandboxError(); err != nil {
		if m.sandbox == SandboxRequired {
			return nil, fmt.Errorf("plugin %s needs a sandbox: %w", manifest.ID, err)
		}
		m.logger.Warn("the plugin runs without a sandbox, so it can read the files of the server", "plugin_id", manifest.ID, "reason", err)
		return cmd, nil
	}
	if binary, err = filepath.Abs(binary); err != nil {
		return nil, err
	}
	pluginDir, err := filepath.Abs(manifest.Dir)
	if err != nil {
		return nil, err
	}
	return exec.Command(selfExe, sandboxArg, binary, pluginDir, dirs.data, dirs.temp), nil
}

func (m *Manager) spawnProcess(ctx context.Context, manifest *Manifest, crashCount int) (_ *runningProcess, err error) {
	dirs, err := makePluginDirs(m.dataDir, manifest.ID)
	if err != nil {
		return nil, fmt.Errorf("create the directories of plugin %s: %w", manifest.ID, err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dirs.temp)
		}
	}()
	cmd, err := m.pluginCommand(manifest, dirs)
	if err != nil {
		return nil, err
	}

	token, err := generateRandomToken()
	if err != nil {
		return nil, err
	}
	perms := manifest.PermissionSet()

	cmd.Env = append(pluginEnv(os.Environ()),
		TokenEnvVar+"="+token,
		DataDirEnvVar+"="+dirs.data,
		"HOME="+dirs.data,
		"TMPDIR="+dirs.temp, "TMP="+dirs.temp, "TEMP="+dirs.temp,
	)

	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig: Handshake,
		Plugins: map[string]goplugin.Plugin{
			PluginName: &GRPCPlugin{},
		},
		Cmd:              cmd,
		SkipHostEnv:      true, // cmd.Env holds the variables that are safe to share.
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC},
		Logger:           hclog.NewNullLogger(),
	})

	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return nil, fmt.Errorf("connect plugin %s: %w", manifest.ID, err)
	}

	raw, err := rpcClient.Dispense(PluginName)
	if err != nil {
		client.Kill()
		return nil, fmt.Errorf("dispense plugin %s: %w", manifest.ID, err)
	}

	brokered, ok := raw.(*BrokeredClient)
	if !ok {
		client.Kill()
		return nil, fmt.Errorf("plugin %s returned unexpected client type", manifest.ID)
	}

	// Register per-plugin token + permissions on HostServer and expose HostService over GRPCBroker.
	var brokerID uint32
	if m.hostServer != nil {
		m.hostServer.RegisterPlugin(manifest.ID, token, perms)
		brokerID = brokered.Broker.NextId()
		go brokered.Broker.AcceptAndServe(brokerID, func(opts []grpc.ServerOption) *grpc.Server {
			opts = append(opts, grpc.UnaryInterceptor(m.hostServer.UnaryAuthInterceptor))
			srv := grpc.NewServer(opts...)
			pb.RegisterHostServiceServer(srv, m.hostServer)
			return srv
		})
	}

	initCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := brokered.Client.Init(initCtx, &pb.InitRequest{
		HostBrokerId: brokerID,
		PluginId:     manifest.ID,
	}); err != nil {
		if m.hostServer != nil {
			m.hostServer.UnregisterPlugin(manifest.ID)
		}
		client.Kill()
		return nil, fmt.Errorf("init plugin %s: %w", manifest.ID, err)
	}

	loaded := &LoadedPlugin{
		ID:          manifest.ID,
		Manifest:    manifest,
		Client:      brokered.Client,
		Permissions: perms,
	}
	m.dispatcher.Register(loaded)

	return &runningProcess{
		manifest:   manifest,
		client:     client,
		loaded:     loaded,
		stopCh:     make(chan struct{}),
		crashCount: crashCount,
		tempDir:    dirs.temp,
	}, nil
}

// supervise watches a running plugin process and respawns it with exponential backoff if it crashes.
func (m *Manager) supervise(manifest *Manifest, proc *runningProcess) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-proc.stopCh:
			return
		case <-ticker.C:
			if !proc.client.Exited() {
				continue
			}

			m.mu.Lock()
			proc.crashCount++
			crashes := proc.crashCount
			m.mu.Unlock()

			backoff := min(time.Duration(1<<min(crashes-1, 5))*250*time.Millisecond, 10*time.Second)
			m.logger.Error("plugin subprocess crashed; scheduling respawn",
				"plugin_id", manifest.ID,
				"crash_count", crashes,
				"backoff", backoff,
			)

			select {
			case <-proc.stopCh:
				return
			case <-time.After(backoff):
			}

			if err := m.respawn(manifest, proc, crashes); err != nil {
				m.logger.Error("plugin respawn failed", "plugin_id", manifest.ID, "err", err)
				continue
			}
			return
		}
	}
}

// respawn replaces a crashed process, unless it has been deactivated or replaced meanwhile.
func (m *Manager) respawn(manifest *Manifest, crashed *runningProcess, crashes int) error {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()

	m.mu.RLock()
	current := m.running[manifest.ID]
	m.mu.RUnlock()
	if current != crashed {
		return nil
	}

	proc, err := m.spawnProcess(context.Background(), manifest, crashes)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(crashed.tempDir)
	m.mu.Lock()
	m.running[manifest.ID] = proc
	m.mu.Unlock()

	go m.supervise(manifest, proc)
	return nil
}

// Deactivate unregisters hooks, revokes HostService credentials, and terminates the subprocess.
func (m *Manager) Deactivate(pluginID string) {
	m.lifecycle.Lock()
	defer m.lifecycle.Unlock()
	m.stop(pluginID)
}

// stop does the work of Deactivate for callers that hold the lifecycle lock.
func (m *Manager) stop(pluginID string) {
	m.mu.Lock()
	proc, ok := m.running[pluginID]
	if ok {
		delete(m.running, pluginID)
	}
	m.mu.Unlock()

	if !ok {
		return
	}

	close(proc.stopCh)
	m.dispatcher.Unregister(pluginID)
	if m.hostServer != nil {
		m.hostServer.UnregisterPlugin(pluginID)
	}
	proc.client.Kill()
	_ = os.RemoveAll(proc.tempDir)
}

// IsRunning reports whether a plugin subprocess is currently active and alive.
func (m *Manager) IsRunning(pluginID string) bool {
	m.mu.RLock()
	proc, ok := m.running[pluginID]
	m.mu.RUnlock()
	return ok && !proc.client.Exited()
}

// Health returns live diagnostics for every running plugin process.
func (m *Manager) Health() []PluginHealth {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]PluginHealth, 0, len(m.running))
	for _, proc := range m.running {
		st := proc.loaded.Stats()
		out = append(out, PluginHealth{
			ID:           st.ID,
			Name:         st.Name,
			Version:      st.Version,
			Running:      !proc.client.Exited(),
			CrashCount:   proc.crashCount,
			RPCCount:     st.RPCCount,
			RPCErrors:    st.RPCErrors,
			AvgLatencyMs: st.AvgLatencyMs,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Shutdown cleanly terminates every spawned plugin subprocess.
func (m *Manager) Shutdown() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.RUnlock()

	for _, id := range ids {
		m.Deactivate(id)
	}
}

// sharedEnv lists the environment variables that plugins need to run and to reach the
// network. The rest of the server's environment holds secrets, such as APP_KEY and the
// database password.
var sharedEnv = []string{
	"PATH", "USER", "LANG", "TZ",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
	"SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "PATHEXT", "USERPROFILE",
	"APPDATA", "LOCALAPPDATA", "PROGRAMDATA",
}

// customEnvPrefix marks the variables that an operator wants to share with plugins.
const customEnvPrefix = "GOPRESS_PLUGIN_ENV_"

// pluginEnv returns the entries of environ that plugins may see.
func pluginEnv(environ []string) []string {
	var env []string
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		if slices.Contains(sharedEnv, name) || strings.HasPrefix(name, "LC_") || strings.HasPrefix(name, customEnvPrefix) {
			env = append(env, entry)
		}
	}
	return env
}

func generateRandomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
