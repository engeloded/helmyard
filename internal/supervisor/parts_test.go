package supervisor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
)

func TestSessionLocks(t *testing.T) {
	var locks sessionLocks
	release, err := locks.acquire(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := locks.tryAcquire("a"); ok {
		t.Fatal("two hold one lock")
	}
	other, ok := locks.tryAcquire("b")
	if !ok {
		t.Fatal("another session has to wait")
	}
	other()
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := locks.acquire(short, "a"); err == nil {
		t.Fatal("did not give up")
	}
	got := make(chan func())
	go func() {
		next, err := locks.acquire(ctx, "a")
		if err != nil {
			t.Error(err)
		}
		got <- next
	}()
	release()
	release() // does nothing more
	next := <-got
	if _, ok := locks.tryAcquire("a"); ok {
		t.Fatal("a second release freed another's lock")
	}
	next()
	if len(locks.locks) != 0 {
		t.Fatalf("%d locks are kept", len(locks.locks))
	}
}

func TestSignalOf(t *testing.T) {
	for status, want := range map[int]string{0: "", 1: "", 128: "", 130: "SIGINT", 137: "SIGKILL", 143: "SIGTERM", 192: "SIG64", 193: "", 255: ""} {
		if got := signalOf(status); got != want {
			t.Errorf("%d: %q, want %q", status, got, want)
		}
	}
}

func TestFindProgram(t *testing.T) {
	dir := t.TempDir()
	program, text := filepath.Join(dir, "agent"), filepath.Join(dir, "text")
	for file, mode := range map[string]os.FileMode{program: 0o700, text: 0o600} {
		if err := os.WriteFile(file, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	path := "relative::/nonexistent:" + dir
	for _, name := range []string{"agent", program} {
		if got, err := FindProgram(name, path); err != nil || got != program {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "text", text, "./agent", "missing", dir} {
		if got, err := FindProgram(name, path); err == nil {
			t.Errorf("%q: found %q", name, got)
		}
	}
}

func TestLoginCommandOfMacOS(t *testing.T) {
	for shell, want := range map[string]string{"/bin/zsh": "/bin/zsh -ilc", "": "/bin/zsh -ilc", "/opt/homebrew/bin/fish": "/bin/zsh -ilc", "/bin/bash": "/bin/bash -lc"} {
		if got := loginCommand("darwin", shell, loginNames); strings.Join(got[:2], " ") != want {
			t.Errorf("%q: %q", shell, got)
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "/a b\n'c")
	t.Setenv("CODEX_HOME", "")
	argv := loginCommand("darwin", "/bin/bash", loginNames)
	out, err := exec.Command(argv[0], argv[1:]...).Output()
	_, listed, _ := strings.Cut(string(out), "\n"+loginMark)
	values := strings.Split(listed, "\x00")
	if err != nil || len(values) != len(loginNames)+1 || values[0] == "" || values[1] != "/a b\n'c" || values[2] != "" {
		t.Errorf("%q, %v", out, err)
	}
}

func TestLoginPathOfMacOS(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("PATH=/of/the/profile:$PATH\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoginPath("darwin", "/bin/bash", "/of/the/daemon:/usr/bin:/bin")
	if dirs := filepath.SplitList(got); err != nil || dirs[0] != "/of/the/profile" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := LoginPath("darwin", filepath.Join(home, "bash"), "/bin"); err == nil {
		t.Error("a shell that is not there gave an answer")
	}
}

func TestLoginEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash") // which macOS asks, for .profile
	t.Setenv("CLAUDE_CONFIG_DIR", "/of/the/daemon")
	t.Setenv("CODEX_HOME", "/of/the/daemon")
	profile := "echo hello\nPATH=/of/the/profile:$PATH\nexport CODEX_HOME='/with a\nbreak'\nsleep 5 &\nfalse\n"
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoginEnv()
	if err != nil || filepath.SplitList(got["PATH"])[0] != "/of/the/profile" || got["CODEX_HOME"] != "/with a\nbreak" || got["CLAUDE_CONFIG_DIR"] != "/of/the/daemon" {
		t.Fatalf("%q", got)
	}
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("exit 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := LoginEnv(); err == nil || got["CODEX_HOME"] != "/of/the/daemon" || got["PATH"] == "" {
		t.Fatalf("without an answer: %q", got)
	}
	t.Setenv("SESSIONBAY_SESSION_PATH", "/pinned")
	if got, err := LoginEnv(); err == nil || got["PATH"] != "/pinned" || got["CODEX_HOME"] != "/of/the/daemon" {
		t.Fatalf("with a pinned PATH: %q", got)
	}
}

func TestADamagedExitRecordIsNoEnd(t *testing.T) {
	r := newRig(t)
	for _, content := range []string{"", "{", `{"run_id":"other","status":0}`} {
		if err := os.WriteFile(r.exitFile("x"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ended, err := r.readExit("x"); err != nil || ended {
			t.Errorf("%q: %v %v", content, ended, err)
		}
	}
}

func TestParseSystemState(t *testing.T) {
	for out, want := range map[string]bool{"stopping\n": true, "running\n": false, "degraded\n": false, "starting\n": false} {
		if got, err := parseSystemState(out, errors.New("exit status 1")); err != nil || got != want {
			t.Errorf("%q: %v, %v", out, got, err)
		}
	}
	for _, out := range []string{"", "offline\n", "unknown\n"} {
		if _, err := parseSystemState(out, errors.New("no bus")); err == nil {
			t.Errorf("%q is no answer", out)
		}
	}
}

func TestNothingIsSettledWhileTheHostStops(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.endByItself(r.started(1), row)
	r.cfg.HostStopping = func(context.Context) (bool, error) { return true, nil }
	r.reconcile()
	if _, err := r.Resume(ctx, row.ID, ""); !errors.Is(err, ErrHostStopping) {
		t.Fatalf("got %v", err)
	}
	r.cfg.HostStopping = func(context.Context) (bool, error) { return false, errors.New("no answer") }
	if err := r.Reconcile(ctx); err == nil {
		t.Fatal("not known is not running")
	}
	if events, err := r.store.ListEvents(row.ID); err != nil || len(events) != 0 {
		t.Fatalf("%+v %v", events, err)
	}
	r.killed(row.ID) // the user can still stop it
}

func TestTheScriptsOwnChildrenAreSpared(t *testing.T) {
	cmd := exec.Command("sh", "-c", "sleep 60 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	var tree []procfs.Process
	waitFor(t, "the child", func() bool {
		var err error
		tree, err = procfs.Tree(cmd.Process.Pid)
		return err == nil && len(tree) == 2
	})
	if got, err := notOfScript(tree, os.Getpid()); err != nil || !slices.Equal(got, tree[1:]) {
		t.Errorf("%v, %v, want %v", got, err, tree[1:])
	}
	if got, err := notOfScript(tree, 0); err != nil || !slices.Equal(got, tree) {
		t.Errorf("without a pane: %v, %v", got, err)
	}
}

func TestDropExitLeavesNothing(t *testing.T) {
	s := &Supervisor{exits: t.TempDir()}
	for _, name := range []string{"x.json", "x.json.tmp"} {
		if err := os.WriteFile(filepath.Join(s.exits, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.dropExit("x"); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir(s.exits); err != nil || len(left) != 0 {
		t.Errorf("%v, %v", left, err)
	}
}
