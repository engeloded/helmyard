package harness

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// Rewind is how an agent's program goes back to an earlier message of the user. It forgets that
// one and all after it, and puts its text into the message box. The user goes there key by key,
// and the screen says each time where that is. It is zero for a program that cannot.
type Rewind struct {
	// Command opens it. Without one Escape does, twice: after the first the screen says Hint.
	Command string
	Hint    string
	// BackKey goes to the message before.
	BackKey string
	// ScrollKey brings one more row above into sight, and leaves the mark where it is.
	ScrollKey string
	// Marked reads which message it is at. ok is false when that is not on the screen. inverse
	// has the same rows, with all blank that is not drawn in inverse colors.
	Marked func(rows, inverse []string) (m Marked, ok bool)
	// Shows reports that a text on the screen is that message, as far as the program draws it.
	Shows func(shown, message string) bool
	// Choice reads the page that asks after Enter what to restore. nil when Enter goes back at once.
	Choice func(rows []string) (c RewindChoice, ok bool)
	// Titled reports that the title of the list or that page is there, also when nothing else of it
	// can be read. nil when the program has none.
	Titled func(rows []string) bool
}

// Marked is the message that going back stands at.
type Marked struct {
	// Text is what the screen has of it. An "…" at its end stands for the rest.
	Text string
	// Row is where it stands.
	Row int
	// Cut says that its start is out of sight, above the screen.
	Cut bool
	// Later is how many stand after it, the end of the conversation among them, or -1 when the
	// screen does not tell.
	Later int
}

// RewindChoice is the page that asks what to restore.
type RewindChoice struct {
	Text string // of the message, as with Marked
	Line string // that the cursor is on
	// Conversation says that this line restores the conversation and no files.
	Conversation bool
}

// RewindOf is how the agent's program goes back.
func RewindOf(h store.Harness) Rewind {
	switch h {
	case store.HarnessClaude:
		// It has a list, and then asks whether to restore files as well.
		return Rewind{Command: "/rewind", BackKey: "Up", Marked: claudeMarked, Shows: claudeShows, Choice: claudeRewindChoice, Titled: claudeRewindTitled}
	case store.HarnessCodex:
		// It marks the message in the conversation itself.
		return Rewind{Hint: "esc again to edit previous message", BackKey: "Left", ScrollKey: "Up", Marked: codexMarked, Shows: codexShows}
	default:
		return Rewind{}
	}
}

var (
	claudeAtMessage = regexp.MustCompile(`^  ❯ (.*)$`)
	claudeMore      = regexp.MustCompile(`^    ↓ (\d+) more$`)
	claudeRepeated  = regexp.MustCompile(`^  │ (.*)$`)
	// The arrow at the end of a row says that the page goes on.
	claudeChoiceRow = regexp.MustCompile(`^  ❯ \d\. (.*?)(?: +[↑↓])?$`)
)

const claudeConversationOnly = "Restore conversation"

// claudeRule is above what Claude shows in place of its message box: blocks on the alternate
// screen, and the line of a message box on the normal one.
var claudeRule = regexp.MustCompile(`^(?:▔{3}|─{20})`)

// belowClaudeRule are the rows of what Claude shows in place of its message box.
func belowClaudeRule(rows []string) []string {
	rows = AboveClosingRule(rows)
	for i := len(rows) - 1; i >= 0; i-- {
		if claudeRule.MatchString(rows[i]) {
			below := make([]string, 0, len(rows)-i)
			for _, row := range rows[i+1:] {
				below = append(below, strings.TrimRight(row, " "))
			}
			return below
		}
	}
	return nil
}

func claudeRewindTitled(rows []string) bool {
	for _, row := range belowClaudeRule(rows) {
		if row != "" {
			return row == "  Rewind"
		}
	}
	return false
}

func claudeMarked(rows, _ []string) (Marked, bool) {
	rows = belowClaudeRule(rows)
	at, end := -1, -1
	for i, row := range rows {
		if m := claudeAtMessage.FindStringSubmatch(row); m != nil && at < 0 {
			at = i
		}
		if strings.HasSuffix(row, "enter to continue · esc to cancel") {
			end = i
		}
	}
	if at < 0 || end < at {
		return Marked{}, false
	}
	marked := Marked{Text: claudeAtMessage.FindStringSubmatch(rows[at])[1], Row: at}
	// Each message has a note on its files below it, and then an empty row.
	for i := at + 1; i < end; i++ {
		if rows[i] == "" || rows[i-1] != "" {
			continue
		}
		if more := claudeMore.FindStringSubmatch(rows[i]); more != nil {
			n, err := strconv.Atoi(more[1])
			if err != nil {
				return Marked{}, false
			}
			marked.Later += n
			continue
		}
		marked.Later++
	}
	return marked, true
}

func claudeRewindChoice(rows []string) (RewindChoice, bool) {
	var c RewindChoice
	var message []string
	for _, row := range belowClaudeRule(rows) {
		if m := claudeRepeated.FindStringSubmatch(strings.TrimRight(row, " ↑↓")); m != nil {
			message = append(message, m[1])
		}
		if m := claudeChoiceRow.FindStringSubmatch(row); m != nil {
			c.Line = m[1]
		}
	}
	if len(message) < 2 || c.Line == "" {
		return RewindChoice{}, false
	}
	c.Text = strings.Join(message[:len(message)-1], "\n") // the last row says when that was
	c.Conversation = c.Line == claudeConversationOnly
	return c, true
}

// codexBrowsing begins the line below a transcript that is gone through: indented on the alternate
// screen, not on the normal one.
var codexBrowsing = regexp.MustCompile(`^(?:  Browsing|Browsing transcript )`)

func isCodexBrowsing(row string) bool {
	return codexBrowsing.MatchString(row) && strings.Contains(row, "↵ rewind")
}

func codexMarked(rows, inverse []string) (Marked, bool) {
	// The line of the keys is the last one: what a message says above it is none.
	keys := len(rows) - 1
	for keys >= 0 && strings.TrimSpace(rows[keys]) == "" {
		keys--
	}
	if keys < 0 || !isCodexBrowsing(rows[keys]) {
		return Marked{}, false
	}
	marked, last := Marked{Row: -1, Later: -1}, 0
	var text []string
	for i, row := range inverse {
		if row = strings.TrimSpace(row); row == "" {
			continue
		}
		if marked.Row < 0 {
			marked.Row, marked.Cut = i, !strings.HasPrefix(rows[i], "› ")
		}
		text, last = append(text, row), i
	}
	if len(text) == 0 {
		return Marked{}, false
	}
	marked.Text = strings.Join(text, "\n")
	// One that is higher than the screen shows its beginning.
	for _, row := range rows[last+1:] {
		// The message box is below it on the alternate screen, the keys at once on the normal one.
		if strings.HasPrefix(row, "───") || isCodexBrowsing(row) {
			marked.Text += "…"
		}
		if strings.TrimSpace(row) != "" {
			break
		}
	}
	return marked, true
}
