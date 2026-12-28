package tmux

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// A question is answered in more rows than a plan, for longer than tmux lends them at once, and a terminal
// that is opened, closed or used meanwhile does not end that. All is as before after it.
func TestLendRows(t *testing.T) {
	r := newRig(t)
	r.shell("a", "seq 1 60; exec cat")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	const size = "#{window_width}x#{window_height}"
	quiet, long := terminalQuiet, borrowedFor
	t.Cleanup(func() { terminalQuiet, borrowedFor = quiet, long })
	needed := func(cols int) int { return 100 - cols } // a narrow window needs more
	high := func(cols int) int { return 300 - cols }
	lend := func(when string, want error, wantLoan bool, wantSize string) *RowLoan {
		t.Helper()
		loan, err := r.LendRows(ctx, pane, needed, high)
		if got := r.run("display-message", "-p", "-t", pane.ID, size); !errors.Is(err, want) || (loan != nil) != wantLoan || got != wantSize {
			t.Fatalf("%s: loan %t, %v, size %s; want %t, %v, %s", when, loan != nil, err, got, wantLoan, want, wantSize)
		}
		return loan
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	lend("nobody has it open", nil, false, "80x10")
	first := r.attach("a", 45, 21)
	r.until("a", size, "45x20")
	lend("it was only just used", ErrInUse, false, "45x20")
	terminalQuiet = 0

	loan := lend("a quiet one", nil, true, "45x255")
	r.send(first, "typed")
	r.shows("a", "typed")
	r.until("a", size, "45x255")
	ok(first.SetSize(50, 25))
	time.Sleep(200 * time.Millisecond)
	r.until("a", size, "45x255") // its own size counts after the loan
	ok(loan.GiveBack())
	r.until("a", size, "50x24")
	ok(loan.GiveBack())
	r.until("a", size, "50x24")

	borrowedFor = time.Second
	loan = lend("kept", nil, true, "50x250")
	for range 6 {
		time.Sleep(400 * time.Millisecond)
		ok(loan.Keep())
		if got := r.run("display-message", "-p", "-t", pane.ID, size); got != "50x250" {
			t.Fatalf("a loan that is kept: %s", got)
		}
	}
	r.until("a", size, "50x24") // the daemon is gone then

	borrowedFor = long
	loan = lend("another terminal comes", nil, true, "50x250")
	ok(r.FollowLatestClient(ctx, "a")) // as Supervisor.Attach does
	second := r.attach("a", 40, 13)
	r.until("a", size, "40x12")
	ok(loan.Keep())
	r.until("a", size, "40x260")
	_, _ = first.Close(), second.Close()
	r.until("a", "#{session_attached}", "0")
	ok(loan.Keep())
	r.until("a", size, "40x260")
	ok(loan.GiveBack())
	if got := r.run("show-options", "-w", "-t", pane.ID); got != "" {
		t.Errorf("the window keeps options: %s", got)
	}
	r.attach("a", 60, 31)
	r.until("a", size, "60x30")
	r.attach("a", 60, 42)
	r.until("a", size, "60x41")
	lend("it is high enough", nil, false, "60x41")

	r.attach("a", 45, 21)
	r.until("a", size, "45x20")
	r.run("copy-mode", "-t", pane.ID)
	lend("somebody reads back", nil, false, "45x20")
	r.run("send-keys", "-X", "-t", pane.ID, "cancel")
	r.run("split-window", "-v", "-t", pane.ID, "exec cat")
	before := r.run("list-panes", "-t", exactPane("a"), "-F", "#{pane_height}")
	lend("split", nil, false, "45x20")
	if after := r.run("list-panes", "-t", exactPane("a"), "-F", "#{pane_height}"); after != before {
		t.Errorf("the panes were %q, are %q", before, after)
	}
	if _, err := r.LendRows(ctx, Pane{ID: "a"}, needed, high); err == nil {
		t.Error("a name is no exact pane")
	}
	r.run("kill-session", "-t", exact("a"))
	if loan, err := r.LendRows(ctx, pane, needed, high); err == nil || loan != nil {
		t.Errorf("a session that is gone: %v", err)
	}
	ok(loan.GiveBack())
}

// What is open in a terminal has the same rows after the loan, and its history too.
func TestLendRowsLeavesTheHistory(t *testing.T) {
	r := newRig(t)
	r.shell("a", "seq 1 600; exec cat")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	r.attach("a", 45, 21)
	r.until("a", "#{window_height}", "20")
	quiet := terminalQuiet
	t.Cleanup(func() { terminalQuiet = quiet })
	terminalQuiet = 0
	all := func() string {
		return fmt.Sprint(r.screen("a"), "\n--\n", r.run("capture-pane", "-p", "-S", "-", "-t", pane.ID))
	}
	before := all()
	loan, err := r.LendRows(ctx, pane, func(int) int { return 400 }, func(int) int { return 400 })
	if err != nil || loan == nil {
		t.Fatalf("no loan: %v", err)
	}
	r.until("a", "#{window_height}", "400")
	if err := loan.GiveBack(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_height}", "20")
	if after := all(); after != before {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
}
