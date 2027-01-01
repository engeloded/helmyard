package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reader has the pane write what reaches it to a file, raw.
func (r *streamRig) reader(before string) (got func() string) {
	r.t.Helper()
	file := filepath.Join(r.Dir(), "input")
	r.run("respawn-pane", "-k", "-t", exactPane("a"),
		"stty raw -echo; printf '"+before+"ready'; exec cat >"+quote(file))
	r.shows("a", "ready")
	return func() string {
		data, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			r.t.Fatal(err)
		}
		return string(data)
	}
}

func (r *streamRig) receives(got func() string, want string) {
	r.t.Helper()
	var last string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if last = got(); last == want {
			return
		}
	}
	r.t.Fatalf("the program got %q, want %q", last, want)
}

// Keys reach the program byte for byte and in order, and a terminal's answers do not.
func TestStreamInputReachesTheProgram(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	got := r.reader("")
	p := r.view(80, 24)
	var want strings.Builder
	for _, input := range []string{
		"a", "\r", "\x03", "\x00", "\x1b", "\x1b[A", "\x1bx", "日本 é 😀", "';\"#{pane_id}\\", "\x7f", "\x1b[I",
		"\x1b[<0;3;4M", strings.Repeat("0123456789", 300),
	} {
		if n, err := p.stream.Write([]byte(input)); err != nil || n != len(input) {
			t.Fatal(n, err)
		}
		want.WriteString(input)
	}
	for _, answer := range []string{"\x1b[?1;2c", "\x1b[12;40R", "\x1b]11;rgb:0000/0000/0000\x07"} {
		if _, err := p.stream.Write([]byte(answer)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.stream.Write([]byte("z")); err != nil {
		t.Fatal(err)
	}
	want.WriteString("z")
	r.receives(got, want.String())
}

// A paste is bracketed for a program that asks for that, keeps its place among the keys, has
// no control characters that could end the brackets, and leaves no buffer behind.
func TestStreamPastes(t *testing.T) {
	for _, step := range []struct{ name, asks, open, close string }{
		{"a program that asks for brackets", `\033[?2004h`, "\x1b[200~", "\x1b[201~"},
		{"one that does not", "", "", ""},
	} {
		t.Run(step.name, func(t *testing.T) {
			r := newStreamRig(t, 80, 24)
			got := r.reader(step.asks)
			p := r.view(80, 24)
			write := func(s string) {
				if _, err := p.stream.Write([]byte(s)); err != nil {
					t.Fatal(err)
				}
			}
			write("before ")
			if err := p.stream.Paste(context.Background(), "one\ntwo\x1b[201~ #(x); 'q' 日", false); err != nil {
				t.Fatal(err)
			}
			write(" after")
			if err := p.stream.Paste(context.Background(), "", false); err != nil {
				t.Fatal(err)
			}
			r.receives(got, "before "+step.open+"one\rtwo #(x); 'q' 日"+step.close+" after")
			r.wait("no buffer", func() bool { return r.run("list-buffers") == "" })
		})
	}
}

// Text typed while a tmux of the user's own has the pane scrolled up goes to the prompt.
func TestStreamInputLeavesCopyMode(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	got := r.reader("")
	p := r.view(80, 24)
	mode := func() string { return r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_mode}") }
	scroll := func() {
		r.run("copy-mode", "-t", exactPane("a"))
		r.until("a", "#{pane_mode}", "copy-mode")
	}
	scroll()
	if _, err := p.stream.Write([]byte("\x1b")); err != nil {
		t.Fatal(err)
	}
	r.wait("Escape to leave", func() bool { return mode() == "" })
	scroll()
	if _, err := p.stream.Write([]byte("typed")); err != nil {
		t.Fatal(err)
	}
	r.receives(got, "typed")
	scroll()
	if err := p.stream.Paste(context.Background(), " and pasted", false); err != nil {
		t.Fatal(err)
	}
	r.receives(got, "typed and pasted")
}

// The window has the size of the viewer that claimed it last. Another's size only counts
// once it claims.
func TestStreamSizesTheWindow(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	size := func(want string) { t.Helper(); r.until("a", "#{window_width}x#{window_height}", want) }
	desktop := r.view(100, 30)
	size("100x30")
	phone := r.open(StreamOptions{Cols: 40, Rows: 20, Yield: true})
	p := func(s *page, cols, rows uint16) {
		t.Helper()
		if err := s.stream.SetSize(cols, rows); err != nil {
			t.Fatal(err)
		}
	}
	p(phone, 42, 20)
	size("100x30")
	phone.same("joining without taking the size")
	if err := phone.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	size("42x20")
	desktop.same("the phone took the window")
	p(desktop, 110, 30)
	p(phone, 44, 21)
	size("44x21")
	if err := desktop.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	size("110x30")
	phone.same("the desktop took it back")
	// The loan of rows for a plan is refused while somebody types, and given back to the
	// viewer's size.
	quiet := terminalQuiet
	terminalQuiet = time.Second
	t.Cleanup(func() { terminalQuiet = quiet })
	p(desktop, 110, 10)
	size("110x10")
	pane := Pane{ID: r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")}
	time.Sleep(terminalQuiet + 1100*time.Millisecond)
	if _, err := desktop.stream.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CanBorrowRows(context.Background(), pane); !errors.Is(err, ErrInUse) {
		t.Fatal("borrowed under somebody's typing:", err)
	}
	time.Sleep(terminalQuiet)
	giveBack, err := r.BorrowRows(context.Background(), pane)
	if err != nil {
		t.Fatal(err)
	}
	if giveBack == nil {
		t.Fatal("nothing was borrowed")
	}
	size("110x24")
	if err := giveBack(); err != nil {
		t.Fatal(err)
	}
	size("110x10")
}

// A tmux of the user's own that was used before a viewer yields to it, and takes the window
// back when it is used again.
func TestStreamAndAnOwnTerminal(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("set-option", "-t", exactPane("a"), "status", "off")
	own := r.attach("a", 90, 25)
	r.until("a", "#{window_width}x#{window_height}", "90x25")
	time.Sleep(1100 * time.Millisecond) // tmux counts a client's use in seconds
	p := r.view(50, 15)
	r.until("a", "#{window_width}x#{window_height}", "50x15")
	p.same("the viewer took the window")
	time.Sleep(1100 * time.Millisecond)
	r.send(own, "x")
	r.until("a", "#{window_width}x#{window_height}", "90x25")
	p.same("the own terminal took it back")

	if err := p.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "50x15")
	if err := p.stream.Close(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "90x25")
}

// A window with several panes shows the active one, and follows it.
func TestStreamFollowsTheActivePane(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.print("the first pane\r\n")
	p := r.view(80, 24)
	p.same("one pane")
	first := r.run("display-message", "-p", "-t", exactPane("a"), "#{pane_id}")
	r.run("split-window", "-t", exactPane("a"), "stty -echo; echo the second pane; exec cat")
	r.shows("a", "the second pane")
	p.same("a split")
	if _, err := p.stream.Write([]byte("for the second\r")); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "for the second")
	p.same("input to the shown pane")
	r.run("select-pane", "-t", first)
	p.same("back to the first pane")
	r.print("more of the first\r\n")
	p.same("its output")
	r.run("resize-pane", "-Z", "-t", first)
	p.same("zoomed")
	r.run("new-window", "-t", exactPane("a"), "echo another window; exec sleep 3600")
	r.shows("a", "another window")
	p.same("another window")
	r.run("kill-window", "-t", exactPane("a"))
	p.same("that window is gone")
}

// More history comes when it is asked for, and stays with later snapshots.
func TestStreamLoadsAllHistory(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "seq 1 9000; exec sleep 3600")
	r.shows("a", "9000")
	p := r.view(80, 24)
	oldest := func() string { return p.r.e.dump(p.id).Normal[0] }
	r.wait("the first snapshot", func() bool { n, _ := p.seen(); return n > 0 })
	if _, last := p.seen(); last.AllHistory || !strings.HasPrefix(oldest(), "39") {
		t.Fatalf("the first line is %q", oldest())
	}
	if err := p.stream.LoadHistory(); err != nil {
		t.Fatal(err)
	}
	r.wait("all of it", func() bool { return oldest() == "1" })
	if err := p.stream.Refresh(); err != nil {
		t.Fatal(err)
	}
	r.wait("another", func() bool { n, last := p.seen(); return n >= 3 && last.AllHistory })
	if oldest() != "1" {
		t.Fatal(oldest())
	}
}
