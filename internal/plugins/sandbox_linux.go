package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/landlock-lsm/go-landlock/landlock"
	llsys "github.com/landlock-lsm/go-landlock/landlock/syscall"
)

// selfExe stays valid when an update replaces the file of the running program.
const selfExe = "/proc/self/exe"

// systemPaths lists what programs need to run, to look up host names, and to check TLS
// certificates. None of it is secret. Do not add /proc, because it shows the environment
// of the server, or all of /etc, because some hosts keep secrets there.
var (
	systemDirs = []string{
		"/usr", "/lib", "/lib32", "/lib64", "/bin", "/sbin", "/nix/store",
		"/etc/ssl", "/etc/pki", "/etc/ca-certificates", "/etc/alternatives", "/etc/ld.so.conf.d", "/run/systemd/resolve",
	}
	systemFiles = []string{
		"/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/etc/host.conf",
		"/etc/gai.conf", "/etc/services", "/etc/protocols", "/etc/localtime", "/etc/mime.types", "/etc/passwd", "/etc/group",
		"/dev/random", "/dev/urandom", "/dev/zero", "/sys/kernel/mm/transparent_hugepage/hpage_pmd_size",
	}
)

func platformSandboxError() error {
	version, err := llsys.LandlockGetABIVersion()
	if err != nil || version < 1 {
		return errors.New("this Linux kernel does not have Landlock turned on")
	}
	return nil
}

// enterSandbox runs the plugin with an executable and a directory. It limits this process to the files that a plugin may use, and replaces it
// with the plugin. It returns only when that fails.
func enterSandbox(binary, pluginDir, dataDir, tempDir string) error {
	rules := []landlock.Rule{
		landlock.RODirs(systemDirs...).IgnoreIfMissing(),
		landlock.ROFiles(systemFiles...).IgnoreIfMissing(),
		landlock.RWFiles("/dev/null").IgnoreIfMissing(),
		landlock.RODirs(pluginDir),
		landlock.RWDirs(dataDir, tempDir),
	}
	if file := os.Getenv("SSL_CERT_FILE"); file != "" {
		rules = append(rules, landlock.ROFiles(file).IgnoreIfMissing())
	}
	for _, dir := range filepath.SplitList(os.Getenv("SSL_CERT_DIR")) {
		rules = append(rules, landlock.RODirs(dir).IgnoreIfMissing())
	}
	// Older kernels support fewer restrictions, and all of them can restrict files.
	config := landlock.V6.BestEffort()
	if err := config.RestrictPaths(rules...); err != nil {
		return err
	}
	// The plugin cannot send signals to the server.
	if err := config.RestrictScoped(); err != nil {
		return err
	}
	return syscall.Exec(binary, []string{binary}, os.Environ())
}
