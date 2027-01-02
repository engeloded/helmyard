package tmux

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

// escapeOutput writes bytes as tmux does in %output.
func escapeOutput(p []byte) []byte {
	var b []byte
	for _, c := range p {
		if c < ' ' || c == '\\' {
			b = fmt.Appendf(b, "\\%03o", c)
		} else {
			b = append(b, c)
		}
	}
	return b
}

func TestUnescape(t *testing.T) {
	for _, step := range []struct{ name, in, want string }{
		{"plain", "abc", "abc"},
		{"controls", `a\015\012\033[31m`, "a\r\n\x1b[31m"},
		{"the backslash", `a\134b`, `a\b`},
		{"half a character", "\xe6\x97", "\xe6\x97"},
		{"a byte that is no text", "\xff\xfe", "\xff\xfe"},
		{"an escape cut off", `a\01`, `a\01`},
		{"not octal", `a\0x1b`, `a\0x1b`},
		{"above a byte", `a\777b`, `a\777b`},
		{"at the end", `\`, `\`},
	} {
		if got := unescape([]byte(step.in)); string(got) != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}

func FuzzUnescape(f *testing.F) {
	for _, seed := range []string{"abc", "\x1b[31m\r\n", `\\`, "\xe6\x97\xa5", "\xff\x00"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		unescape(p) // no panic whatever comes
		if got := unescape(escapeOutput(p)); !bytes.Equal(got, p) {
			t.Fatalf("%q came back as %q", p, got)
		}
	})
}

func FuzzControl(f *testing.F) {
	for _, seed := range []string{"%begin 1 2 1", "%end 1 2 1", "%output %1 a\\015", "%extended-output %1 3 : x", "%pause %1", "%exit", "%session-changed $1 a"} {
		f.Add([]byte(seed), []byte("sessionbay-stream-n head %1 80"))
	}
	f.Fuzz(func(_ *testing.T, a, b []byte) {
		c := &control{nonce: "n", pane: "%1"}
		for _, line := range bytes.Split(slices.Concat(a, []byte("\n"), b, []byte("\n"), a), []byte("\n")) {
			c.line(line)
		}
	})
}

// read feeds a control with lines, and tells what they mean.
func readLines(c *control, lines ...string) []event {
	var events []event
	for _, line := range lines {
		if e, ok := c.line([]byte(line)); ok {
			events = append(events, e)
		}
	}
	return events
}

func kinds(events []event) []eventKind {
	var k []eventKind
	for _, e := range events {
		k = append(k, e.kind)
	}
	return k
}

// answer is what tmux says for one command.
func answer(number int, lines ...string) []string {
	all := []string{fmt.Sprintf("%%begin 100 %d 1", number)}
	all = append(all, lines...)
	return append(all, fmt.Sprintf("%%end 100 %d 1", number))
}

// Output before a snapshot is in it, and output after it is not.
func TestControlOrdersAnswersAndOutput(t *testing.T) {
	c := &control{nonce: "n"}
	mark := func(s string) string { return c.mark(s) }
	lines := []string{"%output %1 before the pane is known"}
	lines = append(lines, answer(1, mark("head end "+headOfAShell))...)
	lines = append(lines, "%output %1 while it is answered")
	lines = append(lines, answer(2, "half", "%end 9 9 1 is only text")...)
	lines = append(lines, answer(3, mark("screen"))...)
	lines = append(lines, answer(4, "screen row")...)
	lines = append(lines, answer(5, mark("body"))...)
	lines = append(lines, answer(6)...) // if-shell itself
	lines = append(lines, answer(7, "body row")...)
	lines = append(lines, answer(8, mark("joined"))...)
	lines = append(lines, answer(9, "body row")...)
	lines = append(lines, answer(10, mark("saved"))...)
	lines = append(lines, answer(11, "saved row")...)
	lines = append(lines, answer(12, mark("savedjoined"))...)
	lines = append(lines, answer(13, "saved row")...)
	lines = append(lines, answer(14, mark("end"))...)
	lines = append(lines, "%output %1 after\\012", "%output %2 another pane", "%extended-output %1 12 : later \\134")
	events := readLines(c, lines...)
	if want := []eventKind{eventSnapshot, eventOutput, eventOutput}; !slices.Equal(kinds(events), want) {
		t.Fatalf("%v", kinds(events))
	}
	parts := events[0].parts
	for _, step := range []struct {
		got  [][]byte
		want []string
	}{
		{parts.pending, []string{"half", "%end 9 9 1 is only text"}},
		{parts.screen, []string{"screen row"}},
		{parts.body, []string{"body row"}},
		{parts.joined, []string{"body row"}},
		{parts.saved, []string{"saved row"}},
		{parts.savedJoined, []string{"saved row"}},
	} {
		if got := string(bytes.Join(step.got, []byte("|"))); got != strings.Join(step.want, "|") {
			t.Errorf("%q, want %q", got, step.want)
		}
	}
	if string(events[1].data) != "after\n" || string(events[2].data) != "later \\" {
		t.Errorf("%q %q", events[1].data, events[2].data)
	}
}

func TestControlNotices(t *testing.T) {
	c := &control{nonce: "n"}
	if got := readLines(c, "%session-changed $1 a", "%sessions-changed", "", "noise", "%extended-output %1 no colon"); len(got) != 0 {
		t.Fatal(got)
	}
	for line, want := range map[string]eventKind{
		"%pause %3": eventPause, "%layout-change @1 x": eventChanged, "%window-pane-changed @1 %2": eventChanged,
		"%session-window-changed $1 @2": eventChanged, "%window-close @1": eventChanged,
		"%exit": eventEnd, "%session-changed $2 b": eventEnd,
	} {
		if got := readLines(c, line); len(got) != 1 || got[0].kind != want {
			t.Errorf("%q: %v", line, kinds(got))
		}
	}
	look := readLines(c, answer(1, c.mark("look %4 90 30 0"))...)
	if len(look) != 1 || look[0].pane != "%4" || look[0].cols != 90 || look[0].rows != 30 {
		t.Fatalf("%+v", look)
	}
	if got := readLines(c, answer(2, c.mark("ready"))...); !slices.Equal(kinds(got), []eventKind{eventReady}) {
		t.Fatal(kinds(got))
	}
}

// A command that fails ends the snapshot it was part of, and no other.
func TestControlFailedSnapshot(t *testing.T) {
	c := &control{nonce: "n"}
	if got := readLines(c, "%begin 1 1 1", "can't find pane", "%error 1 1 1"); len(got) != 0 {
		t.Fatal("a failed command of input tells nothing", kinds(got))
	}
	got := readLines(c, append(answer(2, c.mark("head end %1")), "%begin 1 3 1", "no", "%error 1 3 1")...)
	if !slices.Equal(kinds(got), []eventKind{eventSnapshotFailed}) {
		t.Fatal(kinds(got))
	}
	if got := readLines(c, answer(4, c.mark("end"))...); len(got) != 0 || c.pane != "" {
		t.Fatal("the rest of it counted", kinds(got))
	}
}

// What tmux cuts after 100 ms is asked for again, and is never taken for the state of the pane.
func TestControlCutAnswers(t *testing.T) {
	layout := strings.LastIndex(headOfAShell, " ") + 1
	for _, said := range []string{"head end %1 20 3 ", "head end " + headOfAShell[:layout], "look %1 20 ", "look "} {
		c := &control{nonce: "n"}
		lines := answer(1, c.mark(said))
		if strings.HasPrefix(said, "head") {
			lines = append(lines, answer(2, c.mark("end"))...)
		}
		if got := readLines(c, lines...); !slices.Equal(kinds(got), []eventKind{eventSnapshotFailed}) || c.pane != "" {
			t.Errorf("%q: %v, pane %q", said, kinds(got), c.pane)
		}
	}
}

// A session that was renamed has no pane under its old name. To ask again would never end.
func TestControlLookWithoutAPane(t *testing.T) {
	c := &control{nonce: "n"}
	if got := readLines(c, answer(1, c.mark("look    "))...); len(got) != 0 {
		t.Errorf("%v", kinds(got))
	}
}

const headOfAShell = "%1 20 3 0 0 2 1 4294967295 4294967295 0 2 0 0 0 0 0 0 0 1 0 0 1 @1 80x24,0,0,0"

func headWith(change map[string]string) string {
	fields := strings.Split(headOfAShell, " ")
	for name, value := range change {
		fields[slices.Index(snapshotFields, name)] = value
	}
	return strings.Join(fields, " ")
}

func TestSnapshotOfEachMode(t *testing.T) {
	const start, place = "\x1bc\x1b)0one\r\ntwo\x1b[0m", "\x1b[2;3H"
	for _, step := range []struct {
		name   string
		change map[string]string
		want   string
	}{
		{"a shell", nil, start + place},
		{"cursor keys", map[string]string{"keypad_cursor_flag": "1"}, start + place + "\x1b[?1h"},
		{"keypad", map[string]string{"keypad_flag": "1"}, start + place + "\x1b="},
		{"mouse", map[string]string{"mouse_standard_flag": "1", "mouse_sgr_flag": "1"}, start + place + "\x1b[?1000h\x1b[?1006h"},
		{"mouse by drag", map[string]string{"mouse_button_flag": "1", "mouse_utf8_flag": "1"}, start + place + "\x1b[?1002h\x1b[?1005h"},
		{"all of the mouse", map[string]string{"mouse_all_flag": "1"}, start + place + "\x1b[?1003h"},
		{"no wrap", map[string]string{"wrap_flag": "0"}, start + place + "\x1b[?7l"},
		{"insert", map[string]string{"insert_flag": "1"}, start + place + "\x1b[4h"},
		{"a hidden cursor", map[string]string{"cursor_flag": "0"}, start + place + "\x1b[?25l"},
		{"a region", map[string]string{"scroll_region_upper": "1"}, start + "\x1b[2;3r" + place},
		{"origin", map[string]string{"origin_flag": "1", "scroll_region_upper": "1"}, start + "\x1b[2;3r\x1b[?6h\x1b[1;3H"},
		{"a wrap that waits", map[string]string{"cursor_x": "20"}, start + "\x1b[0m\x1b[1;1Hone\x1b[2;1Htwo\x1b[0m"},
		// What a version does not know stays as it usually is.
		{"an older tmux", map[string]string{"wrap_flag": "", "cursor_flag": "", "origin_flag": "", "insert_flag": ""}, start + place},
	} {
		state, err := parseHead(headWith(step.change))
		if err != nil {
			t.Fatal(err)
		}
		rows := [][]byte{[]byte("one"), []byte("two")}
		got := compose(state, &snapshotParts{screen: rows, body: rows, joined: rows}, nil)
		if string(got) != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}

func TestSnapshotOfTheAlternateScreen(t *testing.T) {
	rows := func(s ...string) [][]byte {
		var all [][]byte
		for _, row := range s {
			all = append(all, []byte(row))
		}
		return all
	}
	parts := &snapshotParts{
		body: rows("past"), joined: rows("past"), saved: rows("shell"), savedJoined: rows("shell"),
		screen: rows("full"), pending: rows("\\033[3"),
	}
	state, err := parseHead(headWith(map[string]string{"alternate_on": "1", "history_size": "1", "alternate_saved_x": "3", "alternate_saved_y": "0"}))
	if err != nil {
		t.Fatal(err)
	}
	want := "\x1bc\x1b)0past\r\nshell\x1b[1;4H\x1b[?1049h\x1b[H\x1b[2J\x1b[0m\x1b[1;1Hfull\x1b[0m\x1b[2;3H\x1b[3"
	if got := compose(state, parts, nil); string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
	// Without history, what capture-pane gives for it is the screen's first row.
	state.history, state.savedX = 0, 1<<32-1
	want = "\x1bc\x1b)0shell\x1b[?1049h\x1b[H\x1b[2J\x1b[0m\x1b[1;1Hfull\x1b[0m\x1b[2;3H\xe6\x1b[3"
	if got := compose(state, parts, []byte("a\xe6")); string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestParseHeadRefusesWhatIsNone(t *testing.T) {
	for _, head := range []string{"", "%1", headWith(map[string]string{"pane_id": "x"}), headWith(map[string]string{"pane_width": "0"})} {
		if _, err := parseHead(head); err == nil {
			t.Errorf("%q was taken", head)
		}
	}
}

func TestBackgroundBetweenRows(t *testing.T) {
	var b bytes.Buffer
	w := &lineWriter{b: &b}
	rows := [][]byte{[]byte("\x1b[41mred"), []byte("still"), []byte("\x1b[0m\x1b[38;5;41;48;2;1;2;3mdeep"), []byte("\x1b[49mnone"), []byte("\x1b[102mbright\x1b[0m"), []byte("\x1b[38;2;41;41;41mfg only"), []byte("end")}
	w.rows(rows, rows)
	want := "\x1b[41mred\x1b[49m\x1b[K\r\n\x1b[41mstill\x1b[49m\x1b[K\r\n\x1b[41m\x1b[0m\x1b[38;5;41;48;2;1;2;3mdeep\x1b[49m\x1b[K\r\n\x1b[48;2;1;2;3m\x1b[49mnone\x1b[49m\x1b[K\r\n\x1b[102mbright\x1b[0m\x1b[49m\x1b[K\r\n\x1b[38;2;41;41;41mfg only\r\nend"
	if b.String() != want {
		t.Errorf("%q\nwant %q", b.String(), want)
	}
}

// tmux fills rows with blanks that the program never wrote. They go from the history, where
// nothing shows on them.
func TestBlanksAtTheEndOfARow(t *testing.T) {
	for _, step := range []struct{ name, row, want string }{
		{"plain", "one    ", "one"},
		{"after a reset", "\x1b[7mmarked\x1b[0m    ", "\x1b[7mmarked\x1b[0m"},
		{"a colour of the text", "\x1b[31mred    ", "\x1b[31mred"},
		{"reversed", "\x1b[7mbar    ", "\x1b[7mbar    "},
		{"underlined", "\x1b[4mfield    ", "\x1b[4mfield    "},
		{"underlined and ended", "\x1b[4:3mfield\x1b[4:0m    ", "\x1b[4:3mfield\x1b[4:0m"},
		{"a background", "\x1b[41mred    ", "\x1b[41mred    "},
	} {
		var b bytes.Buffer
		w := &lineWriter{b: &b, past: 1}
		w.rows([][]byte{[]byte(step.row)}, [][]byte{[]byte(step.row)})
		if b.String() != step.want {
			t.Errorf("%s: %q, want %q", step.name, b.String(), step.want)
		}
	}
}

func TestWrappedRows(t *testing.T) {
	list := func(s ...string) [][]byte {
		var all [][]byte
		for _, row := range s {
			all = append(all, []byte(row))
		}
		return all
	}
	for _, step := range []struct {
		name         string
		rows, joined [][]byte
		goesOn       []bool
	}{
		{"none", list("ab", "cd"), list("ab", "cd"), []bool{false, false}},
		{"one line over two rows", list("abcd", "ef  ", "x"), list("abcdef", "x"), []bool{true, false, false}},
		{"colours between", list("\x1b[31mabcd", "\x1b[0mef"), list("abcdef"), []bool{true, false}},
		{"blanks at the end", list("ab  ", ""), list("ab", ""), []bool{false, false}},
		{"a wide character without room", list("abc ", "界d"), list("abc界d"), []bool{true, false}},
		{"a blank before a narrow one", list("abc ", "d"), list("abcd"), []bool{false, false}},
		{"nothing joined", list("a"), nil, []bool{false}},
	} {
		cut, goesOn := wrapped(step.rows, step.joined)
		if !slices.Equal(goesOn, step.goesOn) {
			t.Errorf("%s: %v, want %v", step.name, goesOn, step.goesOn)
		}
		if step.name == "a wide character without room" && string(cut[0]) != "abc" {
			t.Errorf("the column that was left empty is written: %q", cut[0])
		}
	}
}

func TestPartialRune(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "a": "", "é": "", "a\xc3": "\xc3", "\xe6\x97": "\xe6\x97", "\xf0\x9f\x98": "\xf0\x9f\x98",
		"\xf0\x9f\x98\x80": "", "\x80\x80\x80": "", "\xff": "", "日": "",
	} {
		if got := partialRune([]byte(in)); string(got) != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestAnswersOfTheTerminalAreDropped(t *testing.T) {
	for _, answer := range []string{
		"\x1b[?1;2c", "\x1b[>0;276;0c", "\x1b[0n", "\x1b[3n", "\x1b[?0u", "\x1b[12;40R", "\x1b[?12;40;1R", "\x1b[1;1R", "\x1b[1;40R",
		"\x1b[?2004;2$y", "\x1b[4;2$y", "\x1b[8;24;80t", "\x1b]10;rgb:ffff/ffff/ffff\x07", "\x1b]11;rgb:0000/0000/0000\x1b\\",
		"\x1bP>|xterm.js(6.0.0)\x1b\\", "\x1bP1$r0m\x1b\\", "\x1b[?1;2c\x1b[>0;276;0c",
	} {
		if !isAnswer([]byte(answer)) {
			t.Errorf("%q would reach the program", answer)
		}
	}
	for _, typed := range []string{
		"a", "\x1b", "\x1b]", "\x1bP", "\x1b[A", "\x1b[1;5C", "\x1b[1;2R", "\x1b[1;5R", "\x1b[15~", "\x1b[I", "\x1b[O",
		"\x1b[<0;10;5M", "\x1b[M abc", "\x1b[200~\x1b[0n\x1b[201~", "\x1b[0nx",
	} {
		if isAnswer([]byte(typed)) {
			t.Errorf("%q would be lost", typed)
		}
	}
}

func TestInputGoesInBatches(t *testing.T) {
	long := bytes.Repeat([]byte("x"), 2*inputBatch+3)
	lines := strings.Split(strings.TrimSuffix(inputCommands("%1", long), "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "if-shell ") {
		t.Fatalf("%d lines", len(lines))
	}
	total := 0
	for _, line := range lines[1:] {
		bytes := strings.Fields(strings.TrimPrefix(line, "send-keys -t %1 -H "))
		if len(bytes) > inputBatch || bytes[0] != "78" {
			t.Fatalf("%q", line)
		}
		total += len(bytes)
	}
	if total != len(long) {
		t.Fatal(total)
	}
	// Moving around and reports leave a scrolled pane as it is, and Escape only leaves it.
	if got := inputCommands("%1", []byte("\x1b[A")); got != "send-keys -t %1 -H 1b 5b 41\n" {
		t.Errorf("%q", got)
	}
	if got := inputCommands("%1", []byte("\x1b")); !strings.HasPrefix(got, "if-shell ") || !strings.Contains(got, "-H 1b'") {
		t.Errorf("%q", got)
	}
	if got := inputCommands("%1", []byte("\x00\xff\n")); !strings.HasSuffix(got, "-H 00 ff 0a\n") {
		t.Errorf("%q", got)
	}
}

func TestVersions(t *testing.T) {
	for version, want := range map[string]bool{
		"3.2": true, "3.2a": true, "3.5a": true, "3.8a": true, "tmux 3.4": true, "4.0": true, "next-3.9": true,
		"master": true, "openbsd-7.6": true, "3.1c": false, "3.0a": false, "tmux 2.9": false, "1.8": false,
	} {
		if streams(version) != want {
			t.Errorf("%q: %t", version, !want)
		}
	}
}

func TestQueue(t *testing.T) {
	asked := make(chan struct{}, 10)
	q := newFrameQueue(10, func() { asked <- struct{}{} })
	text := func(want string, snapshot bool) {
		t.Helper()
		if f, err := q.take(); err != nil || string(f.Data) != want || f.Snapshot != snapshot {
			t.Fatalf("%q %t %v, want %q", f.Data, f.Snapshot, err, want)
		}
	}
	q.output([]byte("abc"))
	q.output([]byte("def"))
	text("abcdef", false)

	// What is beyond the limit is thrown away, and a snapshot that waits stays. Taking again
	// asks for one snapshot.
	q.snapshot(Frame{Snapshot: true, Data: []byte("a large first snapshot")})
	q.output([]byte("0123456789"))
	q.output([]byte("too much"))
	q.output([]byte("x"))
	if q.waiting() != 0 {
		t.Fatal(q.waiting())
	}
	text("a large first snapshot", true)
	if len(asked) != 0 {
		t.Fatal("asked while there was something to take")
	}
	next := make(chan struct{})
	go func() {
		defer close(next)
		text("second", true)
	}()
	<-asked
	q.output([]byte("in the snapshot already"))
	q.snapshot(Frame{Snapshot: true, Data: []byte("second")})
	<-next
	if len(asked) != 0 {
		t.Fatal("asked twice")
	}

	// A snapshot takes the place of the output before it.
	q.output([]byte("old"))
	q.snapshot(Frame{Snapshot: true, Data: []byte("third")})
	text("third", true)
	q.output([]byte("held"))
	q.outdated()
	if q.waiting() != 0 {
		t.Fatal("kept what is outdated")
	}
	q.snapshot(Frame{Snapshot: true, Data: []byte("fourth")})
	text("fourth", true)

	q.output([]byte("last"))
	q.end()
	text("last", false)
	if _, err := q.take(); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	q.close(os.ErrClosed)
	q.output([]byte("x"))
	q.snapshot(Frame{})
	if _, err := q.take(); !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
}
