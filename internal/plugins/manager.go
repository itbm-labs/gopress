package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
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
}

// Manager discovers, validates, spawns, supervises, hot-reloads, and shuts down
// out-of-process gRPC plugin binaries via HashiCorp go-plugin.
type Manager struct {
	pluginsDir string
	logger     *slog.Logger
	dispatcher *Dispatcher
	hostServer *HostServer

	// lifecycle serializes activation, deactivation, and crash respawns, so that a
	// respawn cannot re-register a plugin that is being deactivated or replaced.
	lifecycle sync.Mutex

	mu      sync.RWMutex
	running map[string]*runningProcess
}

func NewManager(
	pluginsDir string,
	logger *slog.Logger,
	dispatcher *Dispatcher,
	hostServer *HostServer,
) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		pluginsDir: pluginsDir,
		logger:     logger,
		dispatcher: dispatcher,
		hostServer: hostServer,
		running:    make(map[string]*runningProcess),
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

func (m *Manager) spawnProcess(ctx context.Context, manifest *Manifest, crashCount int) (*runningProcess, error) {
	binPath, err := manifest.ExecutablePath()
	if err != nil {
		return nil, err
	}

	token, err := generateRandomToken()
	if err != nil {
		return nil, err
	}
	perms := manifest.PermissionSet()

	cmd := exec.Command(binPath)
	cmd.Env = append(os.Environ(), TokenEnvVar+"="+token)

	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig: Handshake,
		Plugins: map[string]goplugin.Plugin{
			PluginName: &GRPCPlugin{},
		},
		Cmd:              cmd,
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

func generateRandomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
