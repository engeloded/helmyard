package supervisor

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

// codexHome is a Codex folder with one conversation, and the folder of its logs.
func codexHome(t *testing.T) (dir, rollout, logs string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	day := filepath.Join(dir, "sessions", "2026", "09", "16")
	logs = harness.CodexLiveLogRoot(dir)
	rollout = filepath.Join(day, "rollout-2026-09-16T08-24-17-01a1d65c-6c05-7fe1-8d68-3440c875cfba.jsonl")
	if err := errors.Join(os.MkdirAll(day, 0o700), os.MkdirAll(logs, 0o700), os.WriteFile(rollout, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	return dir, rollout, logs
}

// holds keeps the file open in the test's own process.
func holds(t *testing.T, path string, flag int) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// Codex can have its conversations in an app-server, a child of the terminal that has the log.
func TestCodexLiveLogOfAnAppServer(t *testing.T) {
	dir, own, logs := codexHome(t)
	path := filepath.Join(logs, "a.1.log")
	holds(t, path, os.O_CREATE|os.O_WRONLY|os.O_APPEND)
	rollout, err := os.OpenFile(own, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sleep", "60")
	child.ExtraFiles = []*os.File{rollout}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	if err := rollout.Close(); err != nil {
		t.Fatal(err)
	}
	live, err := codexLiveLog(os.Getpid(), dir, own)
	if err != nil || live == nil || !isSameFile(live.Path, path) || len(live.Others) != 0 {
		t.Errorf("%+v, %v", live, err)
	}
	if live, err = codexLiveLog(child.Process.Pid, dir, own); err != nil || live != nil {
		t.Errorf("a log from outside the pane: %+v, %v", live, err)
	}
}

// The log is only taken from the processes of the pane that writes the conversation, with all other
// conversations that they have open for writing.
func TestCodexLiveLog(t *testing.T) {
	dir, own, logs := codexHome(t)
	open := func(name string, flag int) string {
		path := filepath.Join(logs, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		holds(t, path, flag)
		return path
	}
	find := func() *chat.LiveLog {
		t.Helper()
		live, err := codexLiveLog(os.Getpid(), dir, own)
		if err != nil {
			t.Fatal(err)
		}
		return live
	}
	open("read.1.log", os.O_RDONLY)
	path := open("a.1.log", os.O_WRONLY|os.O_APPEND)
	if live := find(); live != nil {
		t.Errorf("of a process without the conversation: %+v", live)
	}
	holds(t, own, os.O_RDWR|os.O_APPEND)
	live := find()
	if live == nil || live.Name != "a.1.log" || !isSameFile(live.Path, path) || live.Inode == 0 || len(live.Others) != 0 {
		t.Fatalf("%+v", live)
	}
	// The log does not say whose text it is, so a subagent counts as well.
	other := filepath.Join(filepath.Dir(own), "rollout-2026-09-16T08-24-17-01a1d467-6b25-7d70-9fb3-7bed7100ee41.jsonl")
	holds(t, other, os.O_CREATE|os.O_RDWR|os.O_APPEND)
	if live = find(); live == nil || len(live.Others) != 1 || live.Others[0] != other {
		t.Errorf("%+v", live)
	}
	// Another Codex deletes a log that got nothing new for days, also of one that still runs.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if live = find(); runtime.GOOS == "darwin" {
		if live != nil { // there is no link to an open file, so it cannot be read any more
			t.Errorf("deleted: %+v", live)
		}
		return
	}
	if live == nil || live.Name != "a.1.log" {
		t.Fatalf("deleted: %+v", live)
	}
	if text, err := os.ReadFile(live.Path); err != nil || len(text) != 0 {
		t.Errorf("deleted: %q, %v", text, err)
	}
	// Another Codex under the same pane.
	open("b.1.log", os.O_WRONLY|os.O_APPEND)
	if live = find(); live != nil {
		t.Errorf("one of two: %+v", live)
	}
}

func isSameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func TestCodexLiveLogIsARegularFileOfItsFolder(t *testing.T) {
	dir, own, logs := codexHome(t)
	holds(t, own, os.O_RDWR|os.O_APPEND)
	elsewhere, linked, fifo := filepath.Join(dir, "private.log"), filepath.Join(logs, "a.1.log"), filepath.Join(logs, "b.1.log")
	if err := errors.Join(os.WriteFile(elsewhere, []byte("private"), 0o600), os.Symlink(elsewhere, linked), syscall.Mkfifo(fifo, 0o600)); err != nil {
		t.Fatal(err)
	}
	holds(t, linked, os.O_WRONLY|os.O_APPEND)
	if live, err := codexLiveLog(os.Getpid(), dir, own); live != nil || err != nil {
		t.Errorf("a link: %+v, %v", live, err)
	}
	holds(t, fifo, os.O_RDWR)
	if live, err := codexLiveLog(os.Getpid(), dir, own); live != nil || err != nil {
		t.Errorf("a FIFO: %+v, %v", live, err)
	}
}
