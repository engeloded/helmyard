package tmux

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Rows that are lent for longer than one borrowedFor stay hidden as long as the loan is kept,
// also from a viewer that comes meanwhile.
func TestStreamDoesNotShowALongLoan(t *testing.T) {
	quiet, loan := terminalQuiet, borrowedFor
	terminalQuiet, borrowedFor = time.Second, 2*time.Second
	t.Cleanup(func() { terminalQuiet, borrowedFor = quiet, loan })
	r := newStreamRig(t, 80, 10)
	p := r.view(80, 10)
	r.print(strings.Repeat("line\r\n", 30))
	p.same("the start")
	time.Sleep(terminalQuiet + 1100*time.Millisecond)
	before, _ := p.seen()
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	high := func(int) int { return 30 }
	lent, err := r.LendRows(context.Background(), pane, high, high)
	if err != nil || lent == nil {
		t.Fatal("nothing was lent:", err)
	}
	for range 4 {
		time.Sleep(borrowedFor / 2)
		if _, err := lent.Keep(); err != nil {
			t.Fatal(err)
		}
	}
	r.until("a", "#{window_height}", "30")
	late := make(chan *page)
	go func() { late <- r.open(StreamOptions{Cols: 80, Rows: 10, Yield: true}) }()
	other := <-late
	time.Sleep(sizeSettleMax)
	if now, _ := p.seen(); now != before {
		t.Errorf("during the loan the page got %d snapshots", now-before)
	}
	if n, _ := other.seen(); n != 0 {
		t.Errorf("a viewer that came during the loan got %d snapshots of it", n)
	}
	if err := lent.GiveBack(); err != nil {
		t.Fatal(err)
	}
	p.same("the loan")
	other.same("the loan, for the one that came")
	for _, viewer := range []*page{p, other} {
		if _, last := viewer.seen(); last.Rows != 10 {
			t.Errorf("the last snapshot has %d rows", last.Rows)
		}
	}
}

// What is typed through a stream keeps rows from being lent, as from being borrowed.
func TestStreamTypingKeepsRowsFromBeingLent(t *testing.T) {
	r := newStreamRig(t, 80, 10)
	p := r.view(80, 10)
	time.Sleep(terminalQuiet + 1100*time.Millisecond)
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	if _, err := p.stream.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	high := func(int) int { return 30 }
	if _, err := r.LendRows(context.Background(), pane, high, high); !errors.Is(err, ErrInUse) {
		t.Fatal("lent while somebody types:", err)
	}
}
