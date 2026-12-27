package tmux

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A low window that somebody has open is a few rows higher for a moment, at its width. Nobody who types
// or reads back there is disturbed, and tmux takes the rows back by itself.
func TestBorrowRows(t *testing.T) {
	r := newRig(t)
	r.shell("a", "seq 1 60; exec cat")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	const size = "#{window_width}x#{window_height}"
	borrow := func(when string, want error, wantSize string) func() error {
		t.Helper()
		giveBack, err := r.BorrowRows(ctx, pane)
		if got := r.run("display-message", "-p", "-t", pane.ID, size); !errors.Is(err, want) || got != wantSize {
			t.Fatalf("%s: %v, size %s; want %v, %s", when, err, got, want, wantSize)
		}
		return giveBack
	}
	back := func(giveBack func() error) {
		t.Helper()
		if err := giveBack(); err != nil {
			t.Fatal(err)
		}
		r.until("a", size, "45x11")
	}
	if borrow("nobody has it open", nil, r.run("display-message", "-p", "-t", pane.ID, size)) != nil {
		t.Fatal("borrowed without a terminal")
	}
	r.attach("a", 45, 12)
	r.until("a", size, "45x11")
	borrow("it was only just used", ErrInUse, "45x11")
	quiet, long := terminalQuiet, borrowedFor
	t.Cleanup(func() { terminalQuiet, borrowedFor = quiet, long })
	terminalQuiet, borrowedFor = 0, time.Second
	back(borrow("a quiet one", nil, "45x24"))
	borrow("the daemon is gone then", nil, "45x24")
	r.until("a", size, "45x11")
	back(borrow("another loan", nil, "45x24"))
	last := borrow("right after it", nil, "45x24")
	time.Sleep(500 * time.Millisecond)
	back(last)
	// The page that asked is gone before the end.
	short, end := context.WithCancel(ctx)
	giveBack, err := r.BorrowRows(short, pane)
	if err != nil {
		t.Fatal(err)
	}
	end()
	back(giveBack)
	r.run("copy-mode", "-t", pane.ID)
	if borrow("scrolled back", nil, "45x11") != nil {
		t.Fatal("borrowed from a reader")
	}
}
