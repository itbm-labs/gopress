package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A plugin runs with the operating system account of the server. The sandbox keeps it
// away from the other files of that account, such as .env, the database, and uploads.
//
// Linux can only restrict a process from the inside. So the manager starts this program
// again with sandboxArg, and [RunSandbox] then restricts itself and becomes the plugin.

// SandboxMode says when plugins run in a sandbox.
type SandboxMode string

const (
	// SandboxOn uses the sandbox where the operating system has one.
	SandboxOn SandboxMode = "on"
	// SandboxRequired refuses to start plugins without the sandbox.
	SandboxRequired SandboxMode = "required"
	// SandboxOff gives plugins the access of the server.
	SandboxOff SandboxMode = "off"
)

// ParseSandboxMode returns the mode with a name. The default is SandboxOn.
func ParseSandboxMode(name string) (SandboxMode, error) {
	switch mode := SandboxMode(strings.ToLower(strings.TrimSpace(name))); mode {
	case "":
		return SandboxOn, nil
	case SandboxOn, SandboxRequired, SandboxOff:
		return mode, nil
	}
	return SandboxRequired, fmt.Errorf("unknown sandbox mode %q: use on, required, or off", name)
}

const (
	sandboxArg = "__gopress-plugin-sandbox"

	// DataDirEnvVar tells a plugin where it can keep files.
	DataDirEnvVar = "GOPRESS_PLUGIN_DATA_DIR"
)

// canReexec reports whether this program calls RunSandbox. Without that call, the program
// would start a second server and not a plugin.
var canReexec bool

// RunSandbox must be the first call in main. In a process that the manager started to run
// a plugin, it does not return. In all other processes, it does nothing.
func RunSandbox() {
	canReexec = true
	if len(os.Args) != 6 || os.Args[1] != sandboxArg {
		return
	}
	err := enterSandbox(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
	fmt.Fprintln(os.Stderr, "gopress: cannot start the plugin in its sandbox:", err)
	os.Exit(1)
}

// sandboxError says why this process cannot use the sandbox, or returns nil.
func sandboxError() error {
	if !canReexec {
		return errors.New("the program does not call plugins.RunSandbox")
	}
	return platformSandboxError()
}

// pluginDirs holds the directories that a plugin can write to.
type pluginDirs struct {
	data string // stays when the plugin stops
	temp string // for this process, with the sockets between the server and the plugin
}

func makePluginDirs(dataRoot, pluginID string) (pluginDirs, error) {
	data, err := filepath.Abs(filepath.Join(dataRoot, pluginID))
	if err != nil {
		return pluginDirs{}, err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return pluginDirs{}, err
	}
	// The path of a socket must be short, so this cannot be in the data directory.
	temp, err := os.MkdirTemp("", "gopress-plugin-")
	return pluginDirs{data: data, temp: temp}, err
}
