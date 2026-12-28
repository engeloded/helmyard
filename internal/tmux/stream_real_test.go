package tmux

import (
	"strings"
	"testing"
)

// Each step is compared twice: by a page that follows the program's output, and by one that
// joins then and has only the snapshot.
func (r *streamRig) both(p *page, step string) {
	r.t.Helper()
	p.same(step)
	_, last := p.seen()
	late := r.open(StreamOptions{Cols: uint16(last.Cols), Rows: uint16(last.Rows), Yield: true})
	late.same(step + ", joined after it")
	if err := late.stream.Close(); err != nil {
		r.t.Fatal(err)
	}
}

func TestStreamShowsWhatTmuxShows(t *testing.T) {
	r := newStreamRig(t, 40, 10)
	p := r.view(40, 10)
	p.same("the start")
	var many strings.Builder
	for i := range 30 {
		many.WriteString("line " + strings.Repeat("x", i*7%90) + "\n")
	}
	for _, step := range []struct{ name, data string }{
		{"one line", "hello\n"},
		{"colours", "\x1b[1;31mred\x1b[0m \x1b[38;5;208morange\x1b[38;2;10;200;30m true\x1b[0m \x1b[3;4;7;9mmany\x1b[0m\n"},
		{"wraps", many.String()},
		{"wide and combined", "日本語 漢字 😀 e\u0301 a\u0308 👍 中" + strings.Repeat("界", 25) + "\n"},
		{"a wide character at the edge", strings.Repeat("a", 39) + "界tail\n"},
		// Not wrapped: where a wrap scrolls, tmux fills the new row with the default colour and
		// xterm.js with the current one, which is between the two and not the stream's doing.
		{"backgrounds that scroll", strings.Repeat("\x1b[44mblue\x1b[0m\n\x1b[42m"+strings.Repeat("g", 30)+"\x1b[0m\n", 8)},
		{"a background to the end of the row", "\x1b[43mfilled\x1b[K\n\x1b[0mplain\n\x1b[45m\n\n\x1b[0mafter\n"},
		// On the normal screen only from the top: tmux keeps what leaves any region in its
		// history, and xterm.js only what leaves at the top.
		{"a scroll region", "\x1b[1;7r\x1b[3;1H" + strings.Repeat("in the region\n", 9) + "last"},
		{"the region ends", "\x1b[r\x1b[10;1H\n"},
		{"origin mode", "\x1b[2;8r\x1b[?6h\x1b[2;3Horigin"},
		{"origin mode ends", "\x1b[?6l\x1b[r\x1b[10;1H\n"},
		{"insert mode", "abcdef\r\x1b[4h123"},
		{"insert mode ends", "\x1b[4l\n"},
		{"wrap off", "\x1b[?7l" + strings.Repeat("w", 50)},
		{"wrap on", "\x1b[?7h\n"},
		{"a background over a wrap", "\x1b[H\x1b[2J\x1b[46m" + strings.Repeat("c", 55) + "\x1b[0m\n\x1b[10;1H\n\n"},
		{"a cursor past the last column", strings.Repeat("p", 40)},
		{"the wrap that waited", "q\n"},
		{"modes", "\x1b[?1h\x1b=\x1b[?1002h\x1b[?1006h\x1b[?25l"},
		{"modes end", "\x1b[?1l\x1b>\x1b[?1002l\x1b[?1006l\x1b[?25h"},
		{"line drawing", "\x1b(0lqqk\x1b(B\n\x1b(0mqqj\x1b(B\n"},
		{"tabs", "a\tb\tc\n"},
		{"clear", "\x1b[H\x1b[2J"},
		{"after clear", "new\n"},
		{"an alternate screen", "\x1b[?1049h\x1b[H\x1b[2Jfull \x1b[32mscreen\x1b[0m\r\nprogram\x1b[5;5H"},
		{"a region in the middle of it", "\x1b[3;7r\x1b[3;1H" + strings.Repeat("middle\r\n", 9) + "\x1b[r\x1b[9;1Hbelow"},
		{"the alternate screen ends", "\x1b[?1049lback\n"},
	} {
		r.print(step.data)
		r.both(p, step.name)
	}
}

// A snapshot taken in the middle of an escape sequence goes on where it was, for a viewer that
// joins then too. tmux does not tell the beginning of a character, so that goes on only for a
// viewer that saw it.
func TestStreamSnapshotsInTheMiddleOfASequence(t *testing.T) {
	r := newStreamRig(t, 40, 10)
	watcher := r.view(40, 10)
	join := func() *page { return r.open(StreamOptions{Cols: 40, Rows: 10, Yield: true}) }

	f := r.rawPrint("\x1b[3")
	late := join()
	r.finish(f, "1mred\x1b[0m\n")
	late.same("the second half of an escape sequence")
	watcher.same("the second half of an escape sequence")

	for _, half := range [][2]string{{"\xe6\x97", "\xa5 sun\n"}, {"x\xf0\x9f", "\x98\x80y\n"}} {
		f := r.rawPrint(half[0])
		before, _ := watcher.seen()
		if err := watcher.stream.Refresh(); err != nil {
			t.Fatal(err)
		}
		r.wait("a snapshot", func() bool { now, _ := watcher.seen(); return now > before })
		r.finish(f, half[1])
		watcher.same("the second half of a character")
	}
}
