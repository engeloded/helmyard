package supervisor

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestTerminalPasteWaitsForChat(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	release, ok := r.sending.tryAcquire(row.ID)
	if !ok {
		t.Fatal("could not hold the send lock")
	}
	pasted := make(chan error, 1)
	go func() { pasted <- r.PasteText(ctx, row.ID, "a photo path") }()
	select {
	case err := <-pasted:
		release()
		t.Fatalf("paste completed while Chat held the lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	select {
	case err := <-pasted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("paste did not finish after Chat released the lock")
	}
}

func TestAttachNeedsALiveTerminal(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	req := AttachRequest{Viewer: "page", Cols: 80, Rows: 24}
	if _, err := r.Attach(ctx, row.ID, req); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("got %v", err)
	}
	if err := r.CheckAttach(ctx, row.ID, "page"); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.Attach(ctx, "nobody", req); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

// watch attaches through real tmux and collects what the page would show.
func (r *rig) watch(id string, req AttachRequest) (Terminal, func() string) {
	r.t.Helper()
	terminal, err := r.Attach(ctx, id, req)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = terminal.Close() })
	var mu sync.Mutex
	var seen strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := terminal.Read(buf)
			mu.Lock()
			seen.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return terminal, func() string {
		mu.Lock()
		defer mu.Unlock()
		return seen.String()
	}
}

func TestAViewerSeesAndTypesAndLeavesTheAgentRunning(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("routed-claude"))
	agent := r.started(1)
	terminal, seen := r.watch(row.ID, AttachRequest{Viewer: "page", Cols: 90, Rows: 30})
	waitFor(t, "the agent's screen", func() bool { return strings.Contains(seen(), "an answer") })
	if _, err := terminal.Write([]byte("typed-here")); err != nil {
		t.Fatal(err)
	}
	shows := func(want string) func() bool {
		return func() bool {
			text, err := r.TerminalText(ctx, row.ID, false)
			return err == nil && strings.Contains(text.Text, want)
		}
	}
	waitFor(t, "the typed text", shows("typed-here"))
	if err := r.PasteText(ctx, row.ID, "-pasted"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pasted text", shows("typed-here-pasted"))
	for range 2 {
		if err := terminal.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !alive(agent.PID) || !r.hasTerminal(row) {
		t.Fatal("the agent went with its viewer")
	}
}

// Whoever used the session last has the window's size, whatever order the pages come in.
func TestTheWindowHasTheSizeOfTheViewerInUse(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	width := func(want string) {
		t.Helper()
		waitFor(t, "a width of "+want, func() bool {
			return r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_width}") == want
		})
	}
	desk, deskSeen := r.watch(row.ID, AttachRequest{Viewer: "desk", Cols: 112, Rows: 24, Idle: time.Minute})
	width("112")
	phone, phoneSeen := r.watch(row.ID, AttachRequest{Viewer: "phone", Cols: 45, Rows: 28, Idle: time.Second})
	width("45")
	_, wallSeen := r.watch(row.ID, AttachRequest{Viewer: "wall", Cols: 142, Rows: 36, Idle: time.Hour})
	waitFor(t, "all screens", func() bool { return deskSeen() != "" && phoneSeen() != "" && wallSeen() != "" })
	width("45")
	if err := desk.SetSize(112, 24, true); err != nil {
		t.Fatal(err)
	}
	width("112")
	if _, err := phone.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	width("45")
}
