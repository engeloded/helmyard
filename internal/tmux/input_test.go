package tmux

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestClassifyInput(t *testing.T) {
	for input, want := range map[string]inputKind{
		"a": inputText, "\r": inputText, "\x03": inputText, "日本": inputText,
		"\x1bx":                          inputText, // Alt+x
		"\x1b[200~one\rtwo\x1b[201~":     inputText,
		"\x1b[A\x1b[Als\r":               inputText,
		"\x1b":                           inputEscape,
		"\x1b[A":                         inputControl,
		"\x1bOB":                         inputControl,
		"\x1b[1;5C":                      inputControl,
		"\x1b[5~\x1b[6~":                 inputControl,
		"\x1b[<64;10;5M\x1b[<64;10;5M":   inputControl,
		"\x1b[I":                         inputControl,
		"\x1b[?1;2c":                     inputControl,
		"\x1b]11;rgb:0000/0000/0000\x07": inputControl,
		"\x1bP>|xterm\x1b\\":             inputControl,
		"":                               inputControl,
	} {
		if got := classifyInput([]byte(input)); got != want {
			t.Errorf("classifyInput(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestWheelRows(t *testing.T) {
	for input, want := range map[string]int{
		"\x1b[<64;10;5M":                  -1,
		"\x1b[<64;10;5M\x1b[<64;10;5M":    -2,
		"\x1b[<65;1;1M\x1b[<65;120;40M":   2,
		"\x1b[<64;10;5M\x1b[<65;10;5M":    0,
		"\x1b[<0;10;5M":                   0,
		"\x1b[<65;10;5MM":                 0,
		"\x1b[200~\x1b[<65;1;1M\x1b[201~": 0,
		"":                                0,
	} {
		if got := wheelRows([]byte(input)); got != want {
			t.Errorf("wheelRows(%q) = %d, want %d", input, got, want)
		}
	}
}

// Where the wheel is tmux's own, the pane moves one row for each report. A program that
// tracks the mouse gets the reports, unless the user has scrolled up over it.
func TestTheWheelScrollsByRows(t *testing.T) {
	r := newRig(t)
	r.shell("a", "stty -icanon -echo; seq 100; read -r go; printf '\\033[?1000h\\033[?1006hready'; exec cat -v")
	r.run("set-option", "-g", "mouse", "on")
	c := r.attach("a", 80, 11)
	r.shows("a", "100")
	wheel := func(button string, rows int) {
		t.Helper()
		r.send(c, strings.Repeat("\x1b[<"+button+";5;5M", rows))
	}
	const position = "#{pane_mode} #{scroll_position}"
	for _, step := range []struct {
		button string
		rows   int
		want   string
	}{
		{"65", 3, ""}, {"64", 7, "copy-mode 7"}, {"64", 1, "copy-mode 8"}, {"65", 3, "copy-mode 5"},
		{"65", 9, ""}, // the end leaves copy mode, as with tmux's own wheel
	} {
		wheel(step.button, step.rows)
		r.until("a", position, step.want)
	}
	r.send(c, "go\r")
	r.shows("a", "ready")
	wheel("64", 2)
	r.shows("a", "^[[<64;5;5M^[[<64;5;5M")
	r.until("a", position, "")
	r.run("copy-mode", "-e", "-t", exactPane("a"))
	wheel("64", 4)
	r.until("a", position, "copy-mode 4")
	r.run("send-keys", "-X", "-t", exactPane("a"), "cancel")

	// Only tmux knows which of several panes the mouse is over.
	r.run("split-window", "-t", exactPane("a"), "seq 100; exec cat")
	r.until("a", "#{window_panes}", "2")
	wheel("64", 1)
	r.until("a", "#{pane_index} "+position, "1")
}

// The viewer whose input is handled here gets the window at its size, as one whose input
// reaches tmux does.
func TestHandledInputTakesTheWindow(t *testing.T) {
	r := newRig(t)
	r.shell("a", "seq 100; exec cat")
	desktop := r.attach("a", 100, 20)
	r.until("a", "#{window_width}", "100")
	phone := r.attach("a", 40, 20)
	r.until("a", "#{window_width}", "40")
	r.send(desktop, "\x1b[<64;5;5M")
	r.until("a", "#{window_width}", "100")
	r.send(phone, "\x1b[<64;5;5M")
	r.until("a", "#{window_width}", "40")
	time.Sleep(handledBurst + 100*time.Millisecond) // the next input is a gesture of its own
	r.send(desktop, "\x1b")
	r.until("a", "#{window_width}", "100")
}

// Whatever the user sends to a scrolled-up shell arrives at the prompt, complete and in
// order. Moving around stays in copy mode, and Escape only leaves it.
func TestTextReturnsAScrolledPaneToItsPrompt(t *testing.T) {
	r := newRig(t)
	const name = "in'put"
	r.shell(name, "seq 50; exec cat -v")
	r.run("set-option", "-g", "mode-keys", "vi") // where Escape alone would not leave
	mode := func() string { return r.run("display-message", "-p", "-t", exactPane(name), "#{pane_mode}") }
	c := r.attach(name, 80, 11)
	r.shows(name, "50")
	for _, input := range [][]string{strings.Split("quit now", ""), {"\x1b[200~pasted text\x1b[201~"}, {"one command\r"}} {
		r.run("copy-mode", "-t", exactPane(name))
		r.send(c, "\x1b[5~")
		if mode() != "copy-mode" {
			t.Fatal("paging must stay in copy mode")
		}
		for _, key := range input {
			r.send(c, key)
		}
		r.shows(name, strings.TrimSpace(escapeSequence.ReplaceAllString(strings.Join(input, ""), "")))
		if mode() != "" {
			t.Fatalf("after %q the pane is still in %s", input, mode())
		}
	}

	// Someone detaches the control client: the next text gets a new one.
	r.run("detach-client", "-t", r.run("list-clients", "-f", "#{client_control_mode}", "-F", "#{client_name}"))
	r.run("copy-mode", "-t", exactPane(name))
	r.send(c, "\x1b")
	if mode() != "" {
		t.Fatal("Escape must leave copy mode")
	}
	r.send(c, "\x1b")
	r.send(c, "\r")
	r.shows(name, "^[")
	if shown := r.screen(name); strings.Contains(shown, "^[^[") {
		t.Fatalf("the Escape that left copy mode reached the program too: %q", shown)
	}
	// One control client served all of that, and it leaves the window's size alone.
	if n := strings.Count(r.run("list-clients", "-F", "#{client_control_mode}"), "1"); n != 1 {
		t.Fatalf("%d control clients", n)
	}
	r.until(name, "#{window_width}x#{window_height}", "80x10")
	_ = c.Close()
	r.wait("no client outlives the viewer", func() bool { return r.run("list-clients") == "" })
}

// An agent that asks for focus reports learns that the user looked away, also right after
// typing.
func TestFocusOutReachesTheAgentRightAfterTyping(t *testing.T) {
	r := newRig(t)
	r.shell("a", "stty -icanon -echo; read -r go; printf '\\033[?1004hready'; exec cat -v")
	r.run("set-option", "-g", "focus-events", "on")
	c := r.attach("a", 80, 11)
	r.send(c, "go\r")
	r.shows("a", "ready")
	for _, input := range []string{"\x1b[I", "typed", "\x1b[O"} {
		r.send(c, input)
	}
	r.shows("a", "typed^[[O")
}

// The text arrives at a scrolled-up pane's prompt too, marked as a paste for a program that
// asked for that, and without an Enter.
func TestPasteReachesThePrompt(t *testing.T) {
	r := newRig(t)
	r.shell("a", `bash -c 'seq 50; stty raw -echo; printf "\033[?2004hready"; cat -v'`)
	r.shows("a", "ready")
	r.run("copy-mode", "-t", exactPane("a"))
	if err := r.PasteActive(ctx, "a", "/data/photo.png "); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "ready^[[200~/data/photo.png ^[[201~")
	r.until("a", "#{pane_in_mode}", "0")
	if err := r.PasteActive(ctx, "gone", "x"); err == nil {
		t.Fatal("a missing session must be reported")
	}
}

// The end mark of a paste in the text would end it early, and what follows would be typed.
func TestAPasteCannotPressKeys(t *testing.T) {
	r := newRig(t)
	r.shell("a", `bash -c 'stty raw -echo; printf "\033[?2004hready"; cat -v'`)
	r.shows("a", "ready")
	if err := r.PasteActive(ctx, "a", "one\x1b[201~\rrm\x03\u009b201~\x7f\r\ntab\tend"); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "end^[[201~")
	shown := r.screen("a")
	if strings.Count(shown, "^[") != 2 || strings.Contains(shown, "^M") || strings.Contains(shown, "^C") {
		t.Fatalf("keys got through: %q", shown)
	}
}

func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"a\tb\nc": "a\tb\nc", "a\r\nb\rc": "a\nb\nc", "\x1b[201~\r": "[201~\n", "\x00\x03\x7f\u009bשלום 🙂": "שלום 🙂",
	} {
		if got := PlainText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestSubmitPressesEnterOnlyWhenReady(t *testing.T) {
	r := newRig(t)
	if err := r.start("a", "run-1", "/bin/bash", "-c", `stty raw -echo; printf ready; cat -v`); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "ready")
	s, _ := r.session("a")
	pane, _ := s.AgentPane()
	if err := r.Submit(ctx, pane, nil, "one", func() string { return "Enter" }); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "readyone^M")
	if err := r.Submit(ctx, pane, nil, "two", func() string { return "" }); !errors.Is(err, ErrNotSubmitted) {
		t.Fatalf("got %v", err)
	}
	r.shows("a", "readyone^Mtwo")
	if shown := r.screen("a"); strings.Contains(shown, "two^M") {
		t.Fatalf("Enter was pressed: %q", shown)
	}
	view, err := r.View(ctx, pane)
	if err != nil || view.CursorY != 0 || view.CursorX != len("readyone^Mtwo") || view.Scrolled {
		t.Fatalf("%+v %v", view, err)
	}
	if err := r.Submit(ctx, Pane{ID: "a"}, nil, "x", nil); err == nil {
		t.Fatal("accepted a session in place of a pane")
	}
}

// The window has the size of the viewer used last, a viewer gets it back without changing
// its own size, and a pinned window recovers.
func TestTheWindowFollowsTheViewerUsedLast(t *testing.T) {
	r := newRig(t)
	r.shell("a", "exec cat")
	size := func(want string) { t.Helper(); r.until("a", "#{window_width}x#{window_height}", want) }
	resize := func(c *Client, cols, rows uint16) {
		t.Helper()
		if err := c.SetSize(cols, rows); err != nil {
			t.Fatal(err)
		}
	}
	r.run("resize-window", "-t", exactPane("a"), "-x", "37", "-y", "5")
	if err := r.FollowLatestClient(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	desktop := r.attach("a", 140, 40)
	size("140x39")
	phone := r.attach("a", 40, 12)
	size("40x11")
	resize(desktop, 140, 40)
	size("140x39")
	resize(phone, 40, 12)
	size("40x11")
	_ = phone.Close()
	size("140x39")
	if err := r.FollowLatestClient(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
}

// Chat gives a window room only while no terminal has it open, and the next terminal has its own
// size at once.
func TestGiveRoom(t *testing.T) {
	r := newRig(t)
	r.shell("a", "seq 1 60; exec cat")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	const size = "#{window_width}x#{window_height}"
	give := func(when string, want bool, wantSize string) {
		t.Helper()
		if v, err := r.View(ctx, pane); err != nil || v.Cramped != want || v.Roomy && want {
			t.Fatalf("%s: cramped %t, %v", when, v.Cramped, err)
		}
		changed, err := r.GiveRoom(ctx, pane)
		if got := r.run("display-message", "-p", "-t", pane.ID, size); err != nil || changed != want || got != wantSize {
			t.Fatalf("%s: changed %t, %v, size %s; want %t, %s", when, changed, err, got, want, wantSize)
		}
	}
	roomy := fmt.Sprintf("%dx%d", roomCols, roomRows)
	r.run("resize-window", "-t", exactPane("a"), "-x", "37", "-y", "6", ";", "copy-mode", "-t", exactPane("a"))
	give("left small and scrolled up", true, roomy)
	give("once", false, roomy)
	phone := r.attach("a", 40, 12)
	r.until("a", size, "40x11")
	give("open in a terminal", false, "40x11")
	_ = phone.Close()
	r.until("a", "#{session_attached}", "0")
	give("after it", true, roomy)
}

func TestAYieldingClientLeavesTheWindowAlone(t *testing.T) {
	r := newRig(t)
	r.shell("a", "exec cat")
	r.attach("a", 100, 20)
	r.until("a", "#{window_width}", "100")
	c, err := r.Attach("a", 40, 20, true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}", "100")
	if err := c.StopYielding(); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSize(40, 20); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}", "40")
}

// In a split window the text goes to the pane that is named, not to the one the user is in.
func TestPasteReachesTheNamedPaneOfASplitWindow(t *testing.T) {
	r := newRig(t)
	agent := `bash -c 'seq 50; stty raw -echo; printf "\033[?2004hready"; cat -v'`
	r.shell("a", agent)
	r.shows("a", "ready")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	r.run("split-window", "-t", pane.ID, `bash -c 'stty raw -echo; printf other; cat -v'`)
	r.shows("a", "other") // the new pane is the active one
	shown := func() string { return r.run("capture-pane", "-p", "-t", pane.ID) }
	mode := func() string { return r.run("display-message", "-p", "-t", pane.ID, "#{pane_in_mode}") }

	r.run("copy-mode", "-t", pane.ID)
	if err := r.LeaveCopyMode(ctx, pane); err != nil || mode() != "0" {
		t.Fatalf("in mode %s: %v", mode(), err)
	}
	if err := r.LeaveCopyMode(ctx, pane); err != nil {
		t.Fatalf("a pane at its prompt: %v", err)
	}
	r.run("copy-mode", "-t", pane.ID)
	if err := r.Paste(ctx, pane, "words"); err != nil {
		t.Fatal(err)
	}
	r.wait("the paste", func() bool { return strings.Contains(shown(), "^[[200~words^[[201~") })
	if other := r.screen("a"); strings.Contains(other, "words") || mode() != "0" {
		t.Fatalf("the other pane: %q, mode %s", other, mode())
	}
	if err := r.Paste(ctx, Pane{ID: "a"}, "x"); err == nil {
		t.Fatal("a name is not an exact pane")
	}
}
