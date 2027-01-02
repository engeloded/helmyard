package tmux

import (
	"bytes"
	"strconv"
	"strings"
)

// What a control client says is a stream of lines: the answers of its commands, each between
// %begin and %end or %error, and notices, the pane's output among them. tmux puts both into one
// queue, so output before a command's answer happened before the command, and output after it
// did not. This file reads those lines. It does nothing by itself.

// streamMark starts the lines by which the stream knows its own answers among all others. The
// nonce after it keeps a program from forging one on its screen.
const streamMark = "sessionbay-stream-"

type eventKind int

const (
	eventOutput         eventKind = iota // bytes of the shown pane
	eventSnapshot                        // a whole snapshot was answered
	eventSnapshotFailed                  // a command of a snapshot failed
	eventPause                           // tmux holds a pane's output back
	eventChanged                         // the window or its panes may have changed
	eventLook                            // the answer to a look at the shown pane
	eventReady                           // the answer to the first question
	eventEnd                             // the client has no session any more
	eventConfirm                         // the answer to Confirm
)

type event struct {
	kind eventKind
	data []byte
	pane string
	cols int
	rows int
	// alternate is what a look says of the alternate screen.
	alternate bool
	parts     *snapshotParts
	// lost says of a confirmation that input did not reach its pane.
	lost bool
	// window and layout are what a change of the layout says.
	window, layout string
}

// snapshotParts are the answers of the commands of one snapshot.
type snapshotParts struct {
	head    string
	all     bool     // all of the history was asked for
	pending [][]byte // the beginning of an escape sequence that tmux has not finished
	screen  [][]byte // the visible rows as they stand
	body    [][]byte // the history and the screen; on the alternate screen the history alone
	saved   [][]byte // the normal screen behind the alternate one
	// joined and savedJoined are body and saved as plain lines, wrapped rows joined.
	joined, savedJoined [][]byte
}

type control struct {
	nonce string

	// The open block, if any.
	inBlock bool
	guard   string // the time and number that %end must repeat
	ours    bool   // it answers a command of this client, not of a key binding
	lines   [][]byte

	// The snapshot being answered, and the part that the next block belongs to.
	parts *snapshotParts
	part  *[][]byte

	// input is set between the marks around input, and lost once a command of it failed.
	input, lost bool

	pane    string // the pane whose output is passed on, "" before the first snapshot
	session string // the id of the session the client attached to
}

func (c *control) mark(word string) string { return streamMark + c.nonce + " " + word }

// line reads one line, without its newline, and tells what it means, if anything.
func (c *control) line(l []byte) (event, bool) {
	if c.inBlock {
		word, rest, _ := bytes.Cut(l, []byte(" "))
		if (string(word) == "%end" || string(word) == "%error") && guardOf(rest) == c.guard {
			c.inBlock = false
			return c.block(string(word) == "%error")
		}
		c.lines = append(c.lines, bytes.Clone(l))
		return event{}, false
	}
	if len(l) == 0 || l[0] != '%' {
		return event{}, false
	}
	word, rest, _ := bytes.Cut(l, []byte(" "))
	switch string(word) {
	case "%begin":
		// The flags are 1 for what this client asked. Keys sent to a pane in copy mode run
		// bindings there, which answer too.
		c.inBlock, c.guard, c.ours, c.lines = true, guardOf(rest), bytes.HasSuffix(rest, []byte(" 1")), nil
	case "%output":
		pane, data, _ := bytes.Cut(rest, []byte(" "))
		return c.output(pane, data)
	case "%extended-output":
		pane, after, _ := bytes.Cut(rest, []byte(" "))
		// The age of the data, and possibly more, comes before the colon.
		_, data, found := bytes.Cut(after, []byte(" : "))
		if !found {
			return event{}, false
		}
		return c.output(pane, data)
	case "%pause":
		return event{kind: eventPause, pane: string(rest)}, true
	case "%layout-change":
		// The window, its layout, and from the layout the one that shows while a pane is zoomed.
		fields := strings.Fields(string(rest))
		if len(fields) >= 3 {
			return event{kind: eventChanged, window: fields[0], layout: fields[2]}, true
		}
		return event{kind: eventChanged}, true
	case "%window-pane-changed", "%session-window-changed", "%window-close", "%unlinked-window-close":
		return event{kind: eventChanged}, true
	case "%session-changed":
		id, _, _ := bytes.Cut(rest, []byte(" "))
		if c.session != "" && c.session != string(id) {
			return event{kind: eventEnd}, true // moved on because its own session ended
		}
		c.session = string(id)
	case "%exit":
		return event{kind: eventEnd}, true
	}
	return event{}, false
}

// guardOf is the time and the command number of a %begin, %end or %error.
func guardOf(rest []byte) string {
	fields := bytes.Fields(rest)
	if len(fields) < 2 {
		return ""
	}
	return string(fields[0]) + " " + string(fields[1])
}

func (c *control) output(pane, data []byte) (event, bool) {
	if c.pane == "" || string(pane) != c.pane {
		return event{}, false
	}
	return event{kind: eventOutput, data: unescape(data)}, true
}

// block takes the answer of one command.
func (c *control) block(failed bool) (event, bool) {
	lines := c.lines
	c.lines = nil
	if failed {
		if !c.ours {
			return event{}, false
		}
		if c.input {
			c.lost = true
			return event{}, false
		}
		if c.parts == nil {
			return event{}, false
		}
		c.parts, c.part = nil, nil
		return event{kind: eventSnapshotFailed}, true
	}
	if len(lines) == 1 {
		if said, ok := strings.CutPrefix(string(lines[0]), c.mark("")); ok {
			return c.marked(said)
		}
	}
	if c.part != nil {
		*c.part = append(*c.part, lines...)
	}
	return event{}, false
}

func (c *control) marked(said string) (event, bool) {
	word, rest, _ := strings.Cut(said, " ")
	switch word {
	case "input":
		c.input = true
	case "sent":
		c.input = false
	case "confirm":
		lost := c.lost
		c.lost = false
		return event{kind: eventConfirm, lost: lost}, true
	case "ready":
		// The session it attached to, so that a move to another is noticed.
		if rest != "" {
			c.session = rest
		}
		return event{kind: eventReady}, true
	case "head":
		from, head, _ := strings.Cut(rest, " ")
		c.parts = &snapshotParts{head: head, all: from == "all"}
		c.part = &c.parts.pending
	case "look":
		fields := strings.Fields(rest)
		if len(fields) == 4 {
			cols, _ := strconv.Atoi(fields[1])
			rows, _ := strconv.Atoi(fields[2])
			return event{kind: eventLook, pane: fields[0], cols: cols, rows: rows, alternate: fields[3] == "1"}, true
		}
		if rest == strings.Repeat(" ", 3) {
			return event{}, false // whole, but without a pane: the session has another name now
		}
		return event{kind: eventSnapshotFailed}, true // cut, as a head can be
	}
	if c.parts == nil {
		return event{}, false
	}
	switch word {
	case "screen":
		c.part = &c.parts.screen
	case "body":
		c.part = &c.parts.body
	case "joined":
		c.part = &c.parts.joined
	case "saved":
		c.part = &c.parts.saved
	case "savedjoined":
		c.part = &c.parts.savedJoined
	case "end":
		parts := c.parts
		c.parts, c.part = nil, nil
		if cutHead(parts.head) {
			return event{kind: eventSnapshotFailed}, true
		}
		// From here on the pane's output is what the snapshot does not have.
		c.pane, _, _ = strings.Cut(parts.head, " ")
		return event{kind: eventSnapshot, parts: parts}, true
	}
	return event{}, false
}

// unescape gives back the bytes of a pane: tmux writes control characters and the backslash
// as a backslash and three octal digits, and all else as it is, valid UTF-8 or not.
func unescape(s []byte) []byte {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && octal(s[i+1]) && s[i+1] < '4' && octal(s[i+2]) && octal(s[i+3]) {
			b = append(b, (s[i+1]-'0')<<6|(s[i+2]-'0')<<3|(s[i+3]-'0'))
			i += 3
			continue
		}
		b = append(b, s[i])
	}
	return b
}

func octal(c byte) bool { return c >= '0' && c <= '7' }
