package tmux

import (
	"errors"
	"fmt"
	"strings"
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
	keep := func(loan *RowLoan, want bool) {
		t.Helper()
		if resized, err := loan.Keep(); err != nil || resized != want {
			t.Fatalf("resized %t, %v; want %t", resized, err, want)
		}
	}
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
	first := r.attach("a", 45, 20)
	r.until("a", size, "45x20")
	lend("it was only just used", ErrInUse, false, "45x20")
	terminalQuiet = 0

	loan := lend("a quiet one", nil, true, "45x255")
	r.send(first, "typed")
	r.shows("a", "typed")
	r.until("a", size, "45x255")
	ok(first.SetSize(50, 24))
	time.Sleep(200 * time.Millisecond)
	r.until("a", size, "45x255") // its own size counts after the loan
	ok(loan.GiveBack())
	r.until("a", size, "50x24")
	ok(loan.GiveBack())
	r.until("a", size, "50x24")

	borrowedFor = time.Second
	kept := time.Now()
	loan = lend("kept", nil, true, "50x250")
	for range 6 {
		time.Sleep(400 * time.Millisecond)
		now := time.Now()
		resized, err := loan.Keep()
		ok(err)
		got := r.run("display-message", "-p", "-t", pane.ID, size)
		// Where the computer was too slow to keep it in time, tmux was right to end it.
		if inTime := time.Since(kept) < borrowedFor; inTime && (resized || got != "50x250") {
			t.Fatalf("a loan that is kept: %s, resized %t", got, resized)
		}
		kept = now
	}
	r.until("a", size, "50x24") // the daemon is gone then

	borrowedFor = long
	loan = lend("another terminal comes", nil, true, "50x250")
	ok(r.FollowLatestClient(ctx, "a")) // as Supervisor.Attach does
	second := r.attach("a", 40, 12)
	r.until("a", size, "40x12")
	keep(loan, true)
	r.until("a", size, "40x260")
	_, _ = first.Close(), second.Close()
	r.until("a", "#{session_attached}", "0")
	keep(loan, false)
	r.until("a", size, "40x260")
	ok(loan.GiveBack())
	if got := r.run("show-options", "-w", "-t", pane.ID); got != "" {
		t.Errorf("the window keeps options: %s", got)
	}
	r.attach("a", 60, 30)
	r.until("a", size, "60x30")
	r.attach("a", 60, 41)
	r.until("a", size, "60x41")
	lend("it is high enough", nil, false, "60x41")

	r.attach("a", 45, 20)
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
	r.attach("a", 45, 20)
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

// A line with the name of the pane, above or below it, makes the pane lower than its window. Panes beside
// each other keep their places too.
func TestLendRowsBesideAPaneBorder(t *testing.T) {
	quiet := terminalQuiet
	t.Cleanup(func() { terminalQuiet = quiet })
	terminalQuiet = 0
	for _, border := range []string{"top", "bottom"} {
		t.Run(border, func(t *testing.T) {
			r := newRig(t)
			r.shell("a", "exec cat")
			r.run("set-option", "-g", "pane-border-status", border)
			pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
			r.attach("a", 45, 20)
			const sizes = "#{window_height} #{pane_height}"
			r.until("a", sizes, "20 19")
			lend := func(needed int) *RowLoan {
				t.Helper()
				loan, err := r.LendRows(ctx, pane, func(int) int { return needed }, func(int) int { return 100 })
				if err != nil {
					t.Fatal(err)
				}
				return loan
			}
			if lend(19) != nil {
				t.Fatal("the pane is high enough")
			}
			lentAndBack := func(needed int) {
				t.Helper()
				loan := lend(needed)
				if loan == nil {
					t.Fatal("no loan")
				}
				r.until("a", sizes, "101 100")
				if _, err := loan.Keep(); err != nil {
					t.Fatal(err)
				}
				r.until("a", sizes, "101 100")
				if err := loan.GiveBack(); err != nil {
					t.Fatal(err)
				}
				r.until("a", sizes, "20 19")
			}
			lentAndBack(20) // one row is missing
			r.run("split-window", "-h", "-t", pane.ID, "exec cat")
			lentAndBack(50)
			r.run("split-window", "-v", "-t", pane.ID, "exec cat")
			if lend(50) != nil {
				t.Fatal("another pane is below it")
			}
		})
	}
}

// Somebody splits the window while it is lent. A renewal makes it no higher for that.
func TestLendRowsToAWindowThatIsSplitMeanwhile(t *testing.T) {
	quiet := terminalQuiet
	t.Cleanup(func() { terminalQuiet = quiet })
	terminalQuiet = 0
	r := newRig(t)
	r.shell("a", "exec cat")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	r.attach("a", 45, 20)
	r.until("a", "#{window_height}", "20")
	high := func(int) int { return 400 }
	loan, err := r.LendRows(ctx, pane, high, high)
	if err != nil || loan == nil {
		t.Fatalf("no loan: %v", err)
	}
	r.run("split-window", "-v", "-t", pane.ID, "exec cat")
	for range 3 {
		if resized, err := loan.Keep(); err != nil || resized {
			t.Fatalf("resized %t, %v", resized, err)
		}
		if got := r.run("display-message", "-p", "-t", pane.ID, "#{window_height}"); got != "400" {
			t.Fatalf("the window is %s high", got)
		}
	}
	if err := loan.GiveBack(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_height}", "20")
}

// tmux shows a zoomed pane small for a moment whenever its window is resized, even to the size it has. A
// renewal does not do that, so what runs there has nothing to draw anew.
func TestKeepLeavesAZoomedPaneAlone(t *testing.T) {
	quiet := terminalQuiet
	t.Cleanup(func() { terminalQuiet = quiet })
	terminalQuiet = 0
	r := newRig(t)
	r.shell("a", `exec bash -c 'n=0; trap "n=\$((n+1))" WINCH; echo ready; while read -r what; do echo "$what: $(stty size) $n"; done'`)
	r.shows("a", "ready")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	r.attach("a", 45, 20)
	r.until("a", "#{window_height}", "20")
	r.run("split-window", "-v", "-t", pane.ID, "exec cat")
	r.run("resize-pane", "-Z", "-t", pane.ID)
	high := func(int) int { return 400 }
	loan, err := r.LendRows(ctx, pane, high, high)
	if err != nil || loan == nil {
		t.Fatalf("no loan: %v", err)
	}
	r.until("a", "#{pane_height}", "400")
	// What runs there answers with its size, and how often it was told of a new one. That is after all
	// that tmux had told it before the question, however slow either of them is.
	ask := func(what string) (answer string) {
		t.Helper()
		r.run("send-keys", "-t", pane.ID, what, "Enter")
		r.wait("the answer to "+what, func() bool {
			_, after, isThere := strings.Cut(r.run("capture-pane", "-p", "-t", pane.ID), what+": ")
			answer, _, _ = strings.Cut(after, "\n")
			return isThere
		})
		return answer
	}
	// tmux can tell it of the last size a moment after it has that itself.
	looks := 0
	r.wait("the last size", func() bool {
		looks++
		return strings.HasPrefix(ask(fmt.Sprintf("look%d", looks)), "400 45 ")
	})
	before := ask("before")
	for range 3 {
		if resized, err := loan.Keep(); err != nil || resized {
			t.Fatalf("resized %t, %v", resized, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if after := ask("after"); after != before {
		t.Errorf("it was drawn anew: %q, before %q", after, before)
	}
	if err := loan.GiveBack(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_height} #{window_zoomed_flag}", "20 1")
}
