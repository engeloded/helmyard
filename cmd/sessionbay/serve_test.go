package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
)

// The same refusals as above, in this process.
func TestRefusals(t *testing.T) {
	h := newHome(t)
	t.Setenv("HOME", h.dir)
	t.Setenv("SESSIONBAY_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", h.dir)
	t.Setenv("SESSIONBAY_DATA_DIR", filepath.Join(h.dir, "data"))
	t.Setenv("SESSIONBAY_TMUX_DIR", filepath.Join(h.dir, "run"))
	want := func(code int, said string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if got := run(args, &out, &out); got != code || !strings.Contains(out.String(), said) {
			t.Errorf("%v: %d %q", args, got, out.String())
		}
	}
	want(exitOK, "no file", "config", "check")
	h.config("hook_folders: [~/nowhere]\n")
	want(exitOK, "warning", "config", "check")
	h.config("nope: 1\n")
	want(exitUsage, "unknown key", "config", "check")
	want(service.ExitRefused, "unknown key", "serve")
	h.config("")
	want(service.ExitRefused, "IP address", "serve", "--addr", ":7171")
	h.config("listen: here\n")
	want(service.ExitRefused, "listen: needs an IP address", "serve")
	h.config("")

	ledger, err := store.Open(filepath.Join(h.dir, "data", "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	want(service.ExitInUse, "runs already", "serve", "--addr", "127.0.0.1:0")
	if runtime.GOOS == "darwin" {
		return // it needs no runtime folder
	}
	t.Setenv("SESSIONBAY_TMUX_DIR", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	want(exitFailed, "XDG_RUNTIME_DIR", "serve", "--addr", "127.0.0.1:0")
}

// The service asks the login shell, and an older program would not notice. What the daemon starts does not ask again.
func TestTheServiceAsksTheLoginShell(t *testing.T) {
	before, umask := os.Environ(), syscall.Umask(0) // all of it is replaced
	syscall.Umask(umask)
	t.Cleanup(func() {
		syscall.Umask(umask)
		os.Clearenv()
		for _, kv := range before {
			name, value, _ := strings.Cut(kv, "=")
			_ = os.Setenv(name, value)
		}
	})
	for profile, want := range map[string]struct{ named, said string }{
		"export NAMED=yes\n": {"yes", ""}, "exit 3\n": {"", "could not be asked"},
	} {
		h := newHome(t)
		t.Setenv(asProgram, "1") // the shell runs this test as the program
		t.Setenv("HOME", h.dir)
		t.Setenv("SHELL", "/bin/bash")
		t.Setenv("NAMED", "")
		t.Setenv(service.AskLoginEnv, "1")
		if err := os.WriteFile(filepath.Join(h.dir, ".bash_profile"), []byte(profile), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		shell := askLogin(&out)
		if shell == nil || shell.Path != "/bin/bash" || os.Getenv("NAMED") != want.named || os.Getenv(service.AskLoginEnv) != "" ||
			!strings.Contains(out.String(), want.said) || want.said == "" && out.Len() != 0 {
			t.Errorf("%q: %+v, NAMED=%q, %s", profile, shell, os.Getenv("NAMED"), out.String())
		}
		if askLogin(&out) != nil {
			t.Error("a daemon that is started by hand asks")
		}
	}
}
