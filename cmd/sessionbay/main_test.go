package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
)

const asProgram = "SESSIONBAY_TEST_PROGRAM"

// The test program also plays the app's.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "ssh" {
		os.Exit(fakeSSH(os.Args[1:]))
	}
	if os.Getenv(asProgram) != "" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type home struct {
	t    *testing.T
	dir  string
	path string   // folders before the usual ones
	more []string // of its environment
}

func newHome(t *testing.T) *home {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return &home{t: t, dir: dir}
}

// program is the app with nothing of the test's environment.
func (h *home) program(args ...string) (*exec.Cmd, *lockedBuffer) {
	h.t.Helper()
	self, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	tmux, err := exec.LookPath("tmux") // on a Mac it is Homebrew's
	if err != nil {
		h.t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = []string{asProgram + "=1", "HOME=" + h.dir, "PATH=" + strings.TrimPrefix(h.path+":/usr/bin:/bin:", ":") + filepath.Dir(tmux),
		"SESSIONBAY_DATA_DIR=" + filepath.Join(h.dir, "data"), "SESSIONBAY_TMUX_DIR=" + filepath.Join(h.dir, "run"),
		"XDG_CONFIG_HOME=" + h.dir, "SESSIONBAY_ADDR=127.0.0.1:0",
		"GOCOVERDIR=" + h.dir} // keeps a covered test program quiet
	cmd.Env = append(cmd.Env, h.more...)
	out := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	return cmd, out
}

func (h *home) exit(args ...string) (int, string) {
	h.t.Helper()
	cmd, out := h.program(args...)
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	return wait(h.t, cmd), out.String()
}

func wait(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	kill := time.AfterFunc(30*time.Second, func() { _ = cmd.Process.Kill() })
	defer kill.Stop()
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode()
}

func (h *home) config(content string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Join(h.dir, "sessionbay"), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.dir, "sessionbay", "config.yaml"), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"nonsense"}, {"config"}, {"config", "other"}, {"serve", "extra"}, {"serve", "--nope"}} {
		var out bytes.Buffer
		if code := run(args, &out, &out); code != 2 || out.Len() == 0 {
			t.Errorf("%v: %d %q", args, code, out.String())
		}
	}
}

func TestConfigCheck(t *testing.T) {
	h := newHome(t)
	if code, out := h.exit("config", "check"); code != 0 || !strings.Contains(out, "no file") {
		t.Errorf("%d %q", code, out)
	}
	h.config("hook_folders: [~/nowhere]\n")
	if code, out := h.exit("config", "check"); code != 0 || !strings.Contains(out, "warning: config.yaml:1") || !strings.Contains(out, "is valid") {
		t.Errorf("%d %q", code, out)
	}
	h.config("nope: 1\n")
	if code, out := h.exit("config", "check"); code != 2 || !strings.Contains(out, "config.yaml:1: nope: unknown key") {
		t.Errorf("%d %q", code, out)
	}
}

func TestServeRefusesAndTouchesNothing(t *testing.T) {
	h := newHome(t)
	h.config("nope: 1\n")
	if code, out := h.exit("serve"); code != service.ExitRefused || !strings.Contains(out, "unknown key") {
		t.Errorf("%d %q", code, out)
	}
	h.config("")
	if code, out := h.exit("serve", "--addr", "example.com:80"); code != service.ExitRefused || !strings.Contains(out, "IP address") {
		t.Errorf("%d %q", code, out)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "data")); !os.IsNotExist(err) {
		t.Errorf("the data folder was made: %v", err)
	}
}

func TestOneDaemonAndACleanEnd(t *testing.T) {
	h := newHome(t)
	first, out := h.program("serve")
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Process.Kill() })
	info := filepath.Join(h.dir, "data", "daemon.json")
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), "listening"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no daemon: %s", out.String())
		}
	}
	if code, said := h.exit("serve"); code != service.ExitInUse || !strings.Contains(said, "runs already") {
		t.Errorf("a second daemon: %d %q", code, said)
	}
	if err := first.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := wait(t, first); code != 0 {
		t.Errorf("exit %d: %s", code, out.String())
	}
	if _, err := os.Stat(info); !os.IsNotExist(err) {
		t.Errorf("daemon.json stayed: %v", err)
	}
}

func TestLaunchExecComesFirst(t *testing.T) {
	h := newHome(t)
	h.config("nope: 1\n") // is not even read
	code, out := h.exit("launch-exec", filepath.Join(h.dir, "none"), "run")
	if code != 126 || strings.Contains(out, "unknown key") {
		t.Errorf("%d %q", code, out)
	}
}

// A file that was asked for by name and is not there is a mistake, not a wish for defaults.
func TestAMissingNamedConfigIsAnError(t *testing.T) {
	h := newHome(t)
	named := filepath.Join(h.dir, "named.yaml")
	for _, broken := range []string{"missing", "dangling"} {
		if broken == "dangling" {
			if err := os.Symlink(filepath.Join(h.dir, "nowhere"), named); err != nil {
				t.Fatal(err)
			}
		}
		for command, want := range map[string]int{"config check": exitUsage, "serve": service.ExitRefused} {
			cmd, out := h.program(strings.Fields(command)...)
			cmd.Env = append(cmd.Env, "SESSIONBAY_CONFIG="+named)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if code := wait(t, cmd); code != want || !strings.Contains(out.String(), "SESSIONBAY_CONFIG") {
				t.Errorf("%s %s: %d %q", broken, command, code, out.String())
			}
		}
	}
}
