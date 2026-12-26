package plugins_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/itbm-labs/gopress/internal/plugins"
)

func TestMain(m *testing.M) {
	plugins.RunSandbox() // the tests of the manager start this program again
	os.Exit(m.Run())
}

func TestSandboxHidesTheFilesOfTheServer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the sandbox needs Linux")
	}
	if err := plugins.SandboxError(); err != nil {
		t.Skip(err)
	}
	pluginDir, data, temp, server := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	secret := filepath.Join(server, ".env")
	if err := os.WriteFile(secret, []byte("APP_KEY=secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pluginDir, "plugin")
	code := `#!/bin/sh
cat "$SECRET" 2>/dev/null && echo "read .env"
cat "/proc/$SERVER_PID/environ" 2>/dev/null && echo "read environment"
kill -0 "$SERVER_PID" 2>/dev/null && echo "can signal"
echo x 2>/dev/null > "$SECRET.new" && echo "wrote next to .env"
echo x 2>/dev/null > "$DATA/x" && echo "keeps data"
echo x 2>/dev/null > "$PLUGIN/x" && echo "changed itself"
cat "$0" > /dev/null && echo "reads itself"
exit 0
`
	if err := os.WriteFile(script, []byte(code), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/proc/self/exe", plugins.SandboxArg, script, pluginDir, data, temp)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "SECRET=" + secret, "DATA=" + data, "PLUGIN=" + pluginDir,
		"SERVER_PID=" + strconv.Itoa(os.Getpid()),
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := strings.ReplaceAll(strings.TrimSpace(string(out)), "can signal\n", "") // needs Linux 6.12
	if got != "keeps data\nreads itself" {
		t.Errorf("the plugin can do this:\n%s", out)
	}
}

func TestParseSandboxMode(t *testing.T) {
	for name, want := range map[string]plugins.SandboxMode{"": plugins.SandboxOn, "OFF": plugins.SandboxOff, "required": plugins.SandboxRequired} {
		if got, err := plugins.ParseSandboxMode(name); err != nil || got != want {
			t.Errorf("ParseSandboxMode(%q) = %q, %v", name, got, err)
		}
	}
	if got, err := plugins.ParseSandboxMode("yes"); err == nil || got != plugins.SandboxRequired {
		t.Errorf("a typing error gives mode %q", got)
	}
}
