package tmux

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// A snapshot is what sets a terminal to what a pane shows: a reset, the history, the screen,
// the alternate screen if it is on, the scroll region, the cursor and the modes that tmux
// tells. The lines are those capture-pane gives, unchanged; only what goes between and after
// them is the stream's own.

// snapshotFields are the formats of a snapshot's head, in the order parseHead reads them.
var snapshotFields = []string{
	"pane_id", "pane_width", "pane_height", "history_size", "alternate_on", "cursor_x", "cursor_y",
	"alternate_saved_x", "alternate_saved_y", "scroll_region_upper", "scroll_region_lower",
	"keypad_cursor_flag", "keypad_flag", "mouse_standard_flag", "mouse_button_flag", "mouse_all_flag",
	"mouse_sgr_flag", "mouse_utf8_flag", "wrap_flag", "insert_flag", "origin_flag", "cursor_flag",
	"window_id", "window_visible_layout",
}

type paneState struct {
	pane                                      string
	cols, rows, history                       int
	alternate                                 bool
	cursorX, cursorY, savedX, savedY          int
	upper, lower                              int
	cursorKeys, keypad                        bool
	mouseStandard, mouseButton, mouseAll      bool
	mouseSGR, mouseUTF8                       bool
	wrap, insert, origin, cursorShown, parsed bool
	window, layout                            string
}

// cutHead tells that tmux stopped in the middle of a head. From version 3.7 on it does so after 100 ms,
// which a computer that stands still for a moment is enough for. The next one is whole.
func cutHead(head string) bool {
	fields := strings.Split(head, " ")
	return len(fields) < len(snapshotFields) || fields[len(fields)-1] == ""
}

// parseHead reads the fields of a head. One that a version of tmux does not know is empty,
// and keeps its usual value.
func parseHead(head string) (paneState, error) {
	fields := strings.Split(head, " ")
	if len(fields) != len(snapshotFields) || !validPane.MatchString(fields[0]) {
		return paneState{}, fmt.Errorf("tmux: unexpected state of a pane: %q", head)
	}
	number := func(i int) int {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			return 0
		}
		return n
	}
	flag := func(i int) bool { return fields[i] == "1" }
	p := paneState{
		pane: fields[0], cols: number(1), rows: number(2), history: number(3), alternate: flag(4),
		cursorX: number(5), cursorY: number(6), savedX: number(7), savedY: number(8),
		upper: number(9), lower: number(10), cursorKeys: flag(11), keypad: flag(12),
		mouseStandard: flag(13), mouseButton: flag(14), mouseAll: flag(15), mouseSGR: flag(16),
		mouseUTF8: flag(17), wrap: fields[18] != "0", insert: flag(19), origin: flag(20),
		cursorShown: fields[21] != "0", parsed: true, window: fields[22], layout: fields[23],
	}
	if p.cols <= 0 || p.rows <= 0 {
		return paneState{}, fmt.Errorf("tmux: unexpected size of a pane: %q", head)
	}
	return p, nil
}

// compose makes the bytes of a snapshot. tail is what the pane wrote last before it, of which
// the beginning of a character that has not ended yet belongs to the output that follows.
func compose(p paneState, parts *snapshotParts, tail []byte) []byte {
	var b bytes.Buffer
	// A reset, and line drawing in G1, which is where capture-pane expects it for SO.
	b.WriteString("\x1bc\x1b)0")
	body, joined := parts.body, parts.joined
	if p.history == 0 && p.alternate {
		body, joined = nil, nil // capture-pane gives the first row where there is no history
	}
	w := &lineWriter{b: &b, past: len(body) - p.rows}
	if p.alternate {
		w.past = len(body) // the normal screen follows, and is not changed any more
	}
	w.rows(body, joined)
	if p.alternate {
		w.rows(parts.saved, parts.savedJoined)
		w.end()
		// Leaving the alternate screen brings the cursor back to where it was.
		if p.savedX >= 0 && p.savedX < p.cols && p.savedY >= 0 && p.savedY < p.rows {
			fmt.Fprintf(&b, "\x1b[%d;%dH", p.savedY+1, p.savedX+1)
		}
		b.WriteString("\x1b[?1049h\x1b[H\x1b[2J")
		rewrite(&b, parts.screen)
	}
	b.WriteString("\x1b[0m")
	if p.upper != 0 || p.lower != p.rows-1 {
		fmt.Fprintf(&b, "\x1b[%d;%dr", p.upper+1, p.lower+1)
	}
	switch {
	case p.origin:
		fmt.Fprintf(&b, "\x1b[?6h\x1b[%d;%dH", p.cursorY-p.upper+1, p.cursorX+1)
	case p.cursorX >= p.cols && p.cursorY < len(parts.screen):
		// The cursor waits past the last column for the next character to wrap, which no
		// movement can say. Writing its row again leaves it there.
		rewrite(&b, parts.screen[:p.cursorY+1])
		b.WriteString("\x1b[0m")
	default:
		fmt.Fprintf(&b, "\x1b[%d;%dH", p.cursorY+1, p.cursorX+1)
	}
	for _, mode := range []struct {
		on  bool
		set string
	}{
		{p.cursorKeys, "\x1b[?1h"}, {p.keypad, "\x1b="}, {p.mouseStandard, "\x1b[?1000h"},
		{p.mouseButton, "\x1b[?1002h"}, {p.mouseAll, "\x1b[?1003h"}, {p.mouseUTF8, "\x1b[?1005h"},
		{p.mouseSGR, "\x1b[?1006h"}, {!p.wrap, "\x1b[?7l"}, {p.insert, "\x1b[4h"}, {!p.cursorShown, "\x1b[?25l"},
	} {
		if mode.on {
			b.WriteString(mode.set)
		}
	}
	b.Write(partialRune(tail))
	b.Write(unescape(bytes.Join(parts.pending, []byte("\n"))))
	return b.Bytes()
}

// rewrite writes rows at their places, from the top. Each row's colours follow from those of
// the rows before it.
func rewrite(b *bytes.Buffer, rows [][]byte) {
	b.WriteString("\x1b[0m")
	for i, row := range rows {
		fmt.Fprintf(b, "\x1b[%d;1H", i+1)
		b.Write(row)
	}
}

// lineWriter writes lines one after the other, scrolling as the terminal does. A terminal
// fills the row that scrolls in with the background of the moment, so that is put aside for
// the step to the next row, and what a row has left of it is erased.
type lineWriter struct {
	b       *bytes.Buffer
	bg      string // the parameters of the background that is in force, "" for the default
	written bool
	open    bool // the row written last goes on in the next
	painted bool // the line written last had a background
	lines   int  // the attributes in force that show on a blank, a bit for each
	past    int  // how many of the rows to come are history, which nothing edits any more
}

// onBlank are the SGR parameters that show on a blank cell too, and those that end them.
var onBlank = map[int]struct {
	bit int
	on  bool
}{
	4: {1, true}, 21: {1, true}, 24: {1, false}, 7: {2, true}, 27: {2, false},
	9: {4, true}, 29: {4, false}, 53: {8, true}, 55: {8, false},
}

// rows writes rows, of which those that wrapped run on into the next by themselves.
func (w *lineWriter) rows(rows, joined [][]byte) {
	rows, goesOn := wrapped(rows, joined)
	for i, row := range rows {
		if w.written && !w.open {
			w.end()
			w.b.WriteString("\r\n")
			if w.bg != "" {
				w.b.WriteString("\x1b[" + w.bg + "m")
			}
			w.painted = false
		}
		w.written, w.open = true, goesOn[i]
		w.painted = w.painted || w.bg != ""
		w.follow(row)
		// tmux fills a row with blanks up to what it has room for, which the program never
		// wrote. Where nothing shows on them, a search and a line's end are not to see them.
		isPast := w.past > 0
		w.past--
		if isPast && !goesOn[i] && w.bg == "" && w.lines == 0 {
			// A row of blanks alone stays: what a terminal erases, it keeps in its history
			// only down to the last row that has something.
			if cut := bytes.TrimRight(row, " "); len(cut) > 0 {
				row = cut
			}
		}
		w.b.Write(row)
	}
}

// end closes the row written last.
func (w *lineWriter) end() {
	if w.painted {
		w.b.WriteString("\x1b[49m\x1b[K")
		w.painted = false
	}
}

// follow keeps track of the background through the colours in a line of capture-pane.
func (w *lineWriter) follow(line []byte) {
	for {
		start := bytes.Index(line, []byte("\x1b["))
		if start < 0 {
			return
		}
		line = line[start+2:]
		end := 0
		for end < len(line) && (line[end] >= '0' && line[end] <= '9' || line[end] == ';' || line[end] == ':') {
			end++
		}
		if end >= len(line) || line[end] != 'm' {
			continue
		}
		w.apply(strings.Split(string(line[:end]), ";"))
		line = line[end:]
	}
}

func (w *lineWriter) apply(params []string) {
	for i := 0; i < len(params); i++ {
		n, _ := strconv.Atoi(params[i])
		// "4:0" ends an underline; other "4:n" begin one.
		if m, ok := onBlank[n]; ok || strings.HasPrefix(params[i], "4:") {
			if !ok {
				m.bit, m.on = 1, params[i] != "4:0"
			}
			if m.on {
				w.lines |= m.bit
			} else {
				w.lines &^= m.bit
			}
			continue
		}
		switch {
		case params[i] == "" || params[i] == "0":
			w.bg, w.lines = "", 0
		case n == 49:
			w.bg = ""
		case n >= 40 && n <= 47 || n >= 100 && n <= 107:
			w.bg, w.painted = params[i], true
		case n == 38 || n == 48 || n == 58:
			size := 0
			if i+1 < len(params) {
				switch params[i+1] {
				case "5":
					size = 2
				case "2":
					size = 4
				}
			}
			size = min(size, len(params)-i-1)
			if n == 48 {
				w.bg, w.painted = strings.Join(params[i:i+size+1], ";"), true
			}
			i += size
		}
	}
}

// partialRune is the beginning of a UTF-8 character at the end of p that lacks its rest.
func partialRune(p []byte) []byte {
	for n := 1; n <= 3 && n <= len(p); n++ {
		c := p[len(p)-n]
		if c&0xc0 == 0x80 {
			continue // a following byte
		}
		size := 0
		switch {
		case c&0xe0 == 0xc0 && c >= 0xc2:
			size = 2
		case c&0xf0 == 0xe0:
			size = 3
		case c&0xf8 == 0xf0 && c <= 0xf4:
			size = 4
		}
		if n < size {
			return p[len(p)-n:]
		}
		return nil
	}
	return nil
}
