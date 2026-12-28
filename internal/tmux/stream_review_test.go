package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The pane's screen behind the alternate one keeps its size while the window changes, so
// leaving the alternate screen after a resize must still show what tmux shows.
func TestStreamLeavesTheAlternateScreenAfterAResize(t *testing.T) {
	for _, step := range []struct {
		name       string
		cols, rows uint16
	}{{"taller", 60, 20}, {"narrower", 35, 12}} {
		t.Run(step.name, func(t *testing.T) {
			r := newStreamRig(t, 60, 12)
			text := filepath.Join(r.Dir(), "text")
			if err := os.WriteFile(text, []byte(strings.Repeat("a line of the text\n", 40)), 0o600); err != nil {
				t.Fatal(err)
			}
			r.run("respawn-pane", "-k", "-t", exactPane("a"), "exec env PS1='$ ' HISTFILE=/dev/null sh")
			p := r.view(60, 12)
			send := func(shows string, keys ...string) {
				t.Helper()
				r.run(append([]string{"send-keys", "-t", exactPane("a")}, keys...)...)
				r.shows("a", shows)
			}
			send("60", "seq 1 60", "Enter")
			send("a line of the text", "less "+text, "Enter")
			p.same("less")
			if err := p.stream.SetSize(step.cols, step.rows); err != nil {
				t.Fatal(err)
			}
			p.same("the resize")
			send("$", "q")
			p.same("leaving less")
			send("after", "echo after", "Enter")
			p.same("the next command")
		})
	}
}

// A size that is back before it is looked at still changed what the program drew.
func TestStreamSnapshotsAfterASizeThatCameBack(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	p := r.view(80, 24)
	r.print(strings.Repeat("line\r\n", 30))
	p.same("the start")
	f, err := os.OpenFile(r.feed, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r.run("resize-window", "-t", exactPane("a"), "-x", "80", "-y", "12")
	if _, err := f.WriteString("\x1b[12;1Hdrawn at twelve rows"); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "drawn at twelve")
	r.run("resize-window", "-t", exactPane("a"), "-x", "80", "-y", "24", ";", "set-option", "-w", "-u", "-t", exactPane("a"), "window-size")
	p.same("there and back")
}

// The user's own tmux gets its window back, however often viewers claimed it.
func TestStreamUnpinsAfterRepeatedClaims(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("set-option", "-t", exactPane("a"), "status", "off")
	own := r.attach("a", 90, 25)
	pinned := func() string { return r.run("show-options", "-w", "-q", "-v", "-t", exactPane("a"), "window-size") }
	first := r.view(50, 15)
	r.used(own) // used after the viewer: taking the window back needs a pinned size
	if err := first.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	second := r.view(50, 15)
	r.until("a", "#{window_width}x#{window_height}", "50x15")
	for _, p := range []*page{second, first} {
		if err := p.stream.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := pinned(); got != "" {
		t.Fatalf("the window stays %s", got)
	}
	r.until("a", "#{window_width}x#{window_height}", "90x25")
}

// What is typed, a password among it, is not in the server's log.
func TestStreamInputIsNotLogged(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	got := r.reader("")
	p := r.view(80, 24)
	for _, input := range []string{"secret", "\r", "\x1b"} {
		if _, err := p.stream.Write([]byte(input)); err != nil {
			t.Fatal(err)
		}
	}
	r.receives(got, "secret\r\x1b")
	if log := r.run("show-messages"); strings.Contains(log, "send-keys") {
		t.Fatalf("the log has the keys:\n%s", log)
	}
}

// Rows that are given back leave the window with the viewer that holds it, also beside the
// user's own tmux.
func TestStreamKeepsItsSizeAfterALoan(t *testing.T) {
	quiet := terminalQuiet
	terminalQuiet = time.Second
	t.Cleanup(func() { terminalQuiet = quiet })
	r := newStreamRig(t, 80, 24)
	r.run("set-option", "-t", exactPane("a"), "status", "off")
	own := r.attach("a", 90, 25)
	p := r.view(50, 10)
	r.used(own)
	if err := p.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "50x10")
	time.Sleep(1100 * time.Millisecond)
	giveBack := r.borrow(p)
	if err := giveBack(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	r.until("a", "#{window_width}x#{window_height}", "50x10")
}

// used types in the user's own tmux, which makes it the one tmux sizes the window for, and
// waits until a later use counts as later.
func (r *streamRig) used(own *Client) {
	r.t.Helper()
	r.send(own, "x")
	r.until("a", "#{window_width}x#{window_height}", "90x25")
	time.Sleep(1100 * time.Millisecond)
}

func (r *streamRig) borrow(p *page) (giveBack func() error) {
	r.t.Helper()
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	giveBack, err := r.BorrowRows(context.Background(), pane)
	if err != nil {
		r.t.Fatal(err)
	}
	if giveBack == nil {
		r.t.Fatal("nothing was borrowed")
	}
	return giveBack
}

// Moving through a dialog with the arrows is typing too.
func TestStreamArrowsKeepRowsFromBeingBorrowed(t *testing.T) {
	r := newStreamRig(t, 80, 10)
	p := r.view(80, 10)
	time.Sleep(terminalQuiet + 1100*time.Millisecond)
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	if _, err := p.stream.Write([]byte("\x1b[B")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CanBorrowRows(context.Background(), pane); !errors.Is(err, ErrInUse) {
		t.Fatal("borrowed while somebody moves in a dialog:", err)
	}
}

// A loan of rows is not seen: no snapshot of the taller screen, and one at the viewer's own
// size once the rows are back.
func TestStreamDoesNotShowALoan(t *testing.T) {
	quiet := terminalQuiet
	terminalQuiet = time.Second
	t.Cleanup(func() { terminalQuiet = quiet })
	r := newStreamRig(t, 80, 10)
	p := r.view(80, 10)
	r.print(strings.Repeat("line\r\n", 30))
	p.same("the start")
	time.Sleep(terminalQuiet + 1100*time.Millisecond)
	before, _ := p.seen()
	bytes := func() int { p.mu.Lock(); defer p.mu.Unlock(); return p.bytes }
	sent := bytes()
	giveBack := r.borrow(p)
	r.print("\x1b[20;1Hdrawn while borrowed")
	time.Sleep(sizeSettleMax + 200*time.Millisecond)
	if now, _ := p.seen(); now != before || bytes() != sent {
		t.Errorf("during the loan the page got %d snapshots and %d bytes", now-before, bytes()-sent)
	}
	if err := giveBack(); err != nil {
		t.Fatal(err)
	}
	p.same("the loan")
	time.Sleep(sizeSettleMax)
	if now, last := p.seen(); now != before+1 || last.Rows != 10 {
		t.Errorf("%d snapshots after the loan, the last of %d rows", now-before, last.Rows)
	}
}

// Without detach-on-destroy tmux moves a client on to another session, where the stream ends.
func TestStreamEndsRatherThanMoveOn(t *testing.T) {
	r := newStreamRig(t, 80, 10)
	r.run("set-option", "-g", "detach-on-destroy", "off")
	p := r.view(80, 10)
	r.run("kill-session", "-t", "=a")
	select {
	case <-p.gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream went on to " + r.run("list-clients", "-F", "#{session_name}"))
	}
	// Nor does the client stay on there, where it would give that window its size.
	r.wait("the client to leave", func() bool { return r.run("list-clients") == "" })
}

// The session a client attached to is known from the start, whatever tmux announces.
func TestControlKnowsItsSession(t *testing.T) {
	c := &control{nonce: "n"}
	readLines(c, answer(1, c.mark("ready $1"))...)
	if got := readLines(c, "%session-changed $2 other"); !slices.Equal(kinds(got), []eventKind{eventEnd}) {
		t.Fatal("moved on to another session:", kinds(got))
	}
}

// A snapshot that was asked for before LoadHistory does not have all of it.
func TestStreamMarksOnlyWholeSnapshots(t *testing.T) {
	r := newStreamRig(t, 80, 10)
	s, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.Next(); err != nil {
		t.Fatal(err)
	}
	s.queue.mu.Lock() // holds the reader at the next output
	r.print("x")
	err = s.Refresh()
	s.mu.Lock()
	s.all = true // as LoadHistory does, while the snapshot is on its way
	s.mu.Unlock()
	s.queue.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for {
		f, err := s.Next()
		if err != nil {
			t.Fatal(err)
		}
		if f.Snapshot {
			if f.AllHistory {
				t.Fatal("a snapshot of the last lines says that it has all of them")
			}
			return
		}
	}
}

// A daemon that died may have left a window pinned, which the next one lets go like its own.
func TestStreamLetsGoOfAPinThatWasLeftBehind(t *testing.T) {
	for name, yield := range map[string]bool{"a viewer that takes the window": false, "one that yields": true} {
		t.Run(name, func(t *testing.T) {
			r := newStreamRig(t, 80, 24)
			r.run("set-option", "-t", exactPane("a"), "status", "off")
			own := r.attach("a", 90, 25)
			r.run("resize-window", "-t", exactPane("a"), "-x", "50", "-y", "15") // what was left
			r.open(StreamOptions{Cols: 50, Rows: 15, Yield: yield})
			time.Sleep(1100 * time.Millisecond) // tmux counts a client's use in seconds
			r.send(own, "x")
			r.until("a", "#{window_width}x#{window_height}", "90x25")
		})
	}
}
