//go:build hostinstall

// TestOnThisHost installs into the account that runs it, with the real systemd or launchd. It is
// for a machine that is thrown away, as those of CI are, and refuses one that has a Helmyard:
//
//	HELMYARD_TEST_HOST_INSTALL=yes go test -tags hostinstall -run TestOnThisHost ./packaging
//
// The other tests of this folder do the same in a home of their own, with a stand-in for systemd.
package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestOnThisHost(t *testing.T) {
	if os.Getenv("HELMYARD_TEST_HOST_INSTALL") != "yes" {
		t.Fatal("this changes the account that runs it: set HELMYARD_TEST_HOST_INSTALL=yes on a machine for tests")
	}
	home, err := os.UserHomeDir()
	check(t, err)
	program := filepath.Join(home, ".local", "bin", "helmyard")
	data := filepath.Join(home, ".local", "share", "helmyard")
	config := filepath.Join(home, ".config", "helmyard")
	service := filepath.Join(home, ".config", "systemd", "user", "helmyard.service")
	if runtime.GOOS == "darwin" {
		service = filepath.Join(home, "Library", "LaunchAgents", "local.helmyard.plist")
	}
	places := []string{program, data, config, service}
	for _, path := range places {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s is there: this account has a Helmyard", path)
		}
	}

	web, address := threeReleases(t)
	s := &sandbox{t: t, home: home, data: data, env: hostEnv(home, address)}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the service:\n%s", serviceLog(data))
			out, err := exec.Command(program, "uninstall", "--stop-sessions").CombinedOutput()
			t.Logf("uninstall: %v\n%s", err, out)
		}
	})
	// The service does not get the variables of the installer, so its manager has to know this one.
	if runtime.GOOS == "darwin" {
		s.run("launchctl", "setenv", "HELMYARD_RELEASES_URL", address)
		t.Cleanup(func() { _ = exec.Command("launchctl", "unsetenv", "HELMYARD_RELEASES_URL").Run() })
	} else {
		s.run("systemctl", "--user", "set-environment", "HELMYARD_RELEASES_URL="+address)
		t.Cleanup(func() { _ = exec.Command("systemctl", "--user", "unset-environment", "HELMYARD_RELEASES_URL").Run() })
	}

	installUpdateAndGoBack(t, s, web)
	for _, path := range places {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v", path, err)
		}
	}
}

// hostEnv is the account's own, as a new user has it: without the program's folder in the PATH.
func hostEnv(home, address string) []string {
	bin := filepath.Join(home, ".local", "bin")
	path := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool { return filepath.Clean(dir) == bin })
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "PATH=") || strings.HasPrefix(kv, "HELMYARD_") && !strings.HasPrefix(kv, "HELMYARD_ADDR=")
	})
	return append(env, "PATH="+strings.Join(path, string(filepath.ListSeparator)), "HELMYARD_RELEASES_URL="+address)
}

func serviceLog(data string) string {
	if runtime.GOOS == "darwin" {
		raw, _ := os.ReadFile(filepath.Join(data, "daemon.log")) // none when it never started
		return string(raw)
	}
	out, _ := exec.Command("journalctl", "--user", "--no-pager", "-n", "100", "-u", "helmyard").CombinedOutput()
	return string(out)
}
