//go:build hostinstall

// TestOnThisHost installs into the account that runs it, with the real systemd or launchd. It is
// for a machine that is thrown away, as those of CI are, and refuses one that has a SessionBay:
//
//	SESSIONBAY_TEST_HOST_INSTALL=yes go test -tags hostinstall -run TestOnThisHost ./packaging
//
// The other tests of this folder do the same in a home of their own, with a stand-in for systemd.
package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
)

func TestOnThisHost(t *testing.T) {
	if os.Getenv("SESSIONBAY_TEST_HOST_INSTALL") != "yes" {
		t.Fatal("this changes the account that runs it: set SESSIONBAY_TEST_HOST_INSTALL=yes on a machine for tests")
	}
	home, err := os.UserHomeDir()
	check(t, err)
	program := filepath.Join(home, ".local", "bin", "sessionbay")
	data := filepath.Join(home, ".local", "share", "sessionbay")
	config := filepath.Join(home, ".config", "sessionbay")
	unit := filepath.Join(home, ".config", "systemd", "user", "sessionbay.service")
	if runtime.GOOS == "darwin" {
		unit = filepath.Join(home, "Library", "LaunchAgents", "local.sessionbay.plist")
	}
	places := []string{program, data, config, unit}
	for _, path := range places {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s is there: this account has a SessionBay", path)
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
		s.run("launchctl", "setenv", "SESSIONBAY_RELEASES_URL", address)
		t.Cleanup(func() { _ = exec.Command("launchctl", "unsetenv", "SESSIONBAY_RELEASES_URL").Run() })
	} else {
		s.run("systemctl", "--user", "set-environment", "SESSIONBAY_RELEASES_URL="+address)
		t.Cleanup(func() { _ = exec.Command("systemctl", "--user", "unset-environment", "SESSIONBAY_RELEASES_URL").Run() })
	}

	installUpdateAndGoBack(t, s, web, func() {
		s.comesBackAfterACrash()
		s.staysDownWhenRefused(filepath.Join(config, "config.yaml"))
	})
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
		return strings.HasPrefix(kv, "PATH=") || strings.HasPrefix(kv, "SESSIONBAY_") && !strings.HasPrefix(kv, "SESSIONBAY_ADDR=")
	})
	return append(env, "PATH="+strings.Join(path, string(filepath.ListSeparator)), "SESSIONBAY_RELEASES_URL="+address)
}

// servicePID is the daemon's process as systemd or launchd knows it, 0 while there is none.
func (s *sandbox) servicePID() int {
	s.t.Helper()
	if runtime.GOOS == "darwin" {
		return service.Launchd{Run: service.Run, UID: os.Getuid()}.PID(s.t.Context())
	}
	pid, err := strconv.Atoi(strings.TrimSpace(s.run("systemctl", "--user", "show", service.DaemonName, "--property=MainPID", "--value")))
	check(s.t, err)
	return pid
}

func (s *sandbox) restartService() {
	s.t.Helper()
	if runtime.GOOS == "darwin" {
		s.run("launchctl", "kickstart", "-k", "gui/"+strconv.Itoa(os.Getuid())+"/"+service.Label)
		return
	}
	s.run("systemctl", "--user", "restart", service.DaemonName)
}

// answers waits for a daemon that is not the process old, and returns its process.
func (s *sandbox) answers(old int) int {
	s.t.Helper()
	for range 600 {
		if pid := s.servicePID(); pid != 0 && pid != old {
			if status, _ := s.ask("GET", "/api/healthz", ""); status == 200 {
				return pid
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.t.Fatalf("no daemon after process %d", old)
	return 0
}

// SIGQUIT ends a Go program as a panic does: the runtime writes the stacks and exits with 2.
func (s *sandbox) comesBackAfterACrash() {
	s.t.Helper()
	old := s.answers(0)
	check(s.t, syscall.Kill(old, syscall.SIGQUIT))
	s.answers(old)
}

// staysDownWhenRefused breaks the configuration, which no restart mends, and repairs it again.
func (s *sandbox) staysDownWhenRefused(config string) {
	s.t.Helper()
	before, err := os.ReadFile(config)
	existed := err == nil
	if !existed && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	_, err = os.Stat(filepath.Dir(config))
	noFolder := os.IsNotExist(err)
	write(s.t, config, "nope: 1\n", 0o600)
	s.restartService()
	for range 100 {
		if s.servicePID() == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// systemd would try again after 5 seconds, launchd after 10.
	for range 150 {
		if pid := s.servicePID(); pid != 0 {
			s.t.Fatalf("started again as %d with a configuration that is refused", pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if runtime.GOOS == "linux" { // and not "activating", as between two tries
		if state := s.run("systemctl", "--user", "show", service.DaemonName, "--property=ActiveState", "--value"); state != "failed\n" {
			s.t.Fatalf("the service is %s", state)
		}
	}
	switch {
	case existed:
		check(s.t, os.WriteFile(config, before, 0o600))
	case noFolder:
		check(s.t, os.RemoveAll(filepath.Dir(config)))
	default:
		check(s.t, os.Remove(config))
	}
	s.restartService()
	s.answers(0)
}

func serviceLog(data string) string {
	if runtime.GOOS == "darwin" {
		raw, _ := os.ReadFile(filepath.Join(data, "daemon.log")) // none when it never started
		return string(raw)
	}
	out, _ := exec.Command("journalctl", "--user", "--no-pager", "-n", "100", "-u", "sessionbay").CombinedOutput()
	return string(out)
}
