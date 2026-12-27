package tmux

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// rig is a real tmux server of the test's own.
type rig struct {
	*Server
	t *testing.T
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir) // no configuration of the user's
	t.Setenv("TMUX_TMPDIR", dir)
	s, err := New(Options{Dir: dir, NoSystemd: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = s.ask(context.Background(), "kill-server")
		_ = os.RemoveAll(dir)
	})
	return &rig{Server: s, t: t}
}

func (r *rig) run(args ...string) string {
	r.t.Helper()
	out, err := r.ask(context.Background(), args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// shell starts a session that runs a shell command in a window of 80x10.
func (r *rig) shell(name, command string) {
	r.t.Helper()
	r.run("new-session", "-d", "-x", "80", "-y", "10", "-s", name, command)
}

func (r *rig) wait(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out: %s", what)
		}
	}
}

func (r *rig) until(name, format, want string) {
	r.t.Helper()
	var got string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got = r.run("display-message", "-p", "-t", exactPane(name), format); got == want {
			return
		}
	}
	r.t.Fatalf("%s is %q, want %q", format, got, want)
}

func (r *rig) screen(name string) string {
	r.t.Helper()
	return r.run("capture-pane", "-p", "-t", exactPane(name))
}

func (r *rig) shows(name, text string) {
	r.t.Helper()
	var shown string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if shown = r.screen(name); strings.Contains(shown, text) {
			return
		}
	}
	r.t.Fatalf("%q is not shown: %q", text, shown)
}

func (r *rig) attach(name string, cols, rows uint16) *Client {
	r.t.Helper()
	c, err := r.Attach(name, cols, rows, false)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = c.Close() })
	go func() { _, _ = io.Copy(io.Discard, c) }()
	r.wait("the attach", func() bool {
		clients, err := r.Clients(context.Background(), name)
		if err != nil {
			return false
		}
		for _, other := range clients {
			if other.PID == c.PID() {
				return true
			}
		}
		return false
	})
	return c
}

func (r *rig) send(c *Client, input string) {
	r.t.Helper()
	if n, err := c.Write([]byte(input)); err != nil || n != len(input) {
		r.t.Fatalf("write %q: %d, %v", input, n, err)
	}
}
