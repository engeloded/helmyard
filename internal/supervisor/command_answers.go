package supervisor

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

// commandAnswers keeps, for each session, what stood above the message box when Chat typed its
// last command. What is there beyond that is the answer, as long as nothing else can have written
// it: a turn, or something that was sent in Terminal. When that cannot be told, there is none.
type commandAnswers struct {
	mu    sync.Mutex
	typed map[string]*typedCommand
}

type typedCommand struct {
	name string
	rows []string
	// written is how far the conversation was. Its agent writes no answer of a command there, so
	// when it goes on, something else happened.
	written string
	// said is the answer so far. It is all of it once it stayed the same for a while: what comes
	// after that is something else.
	said            *Said
	run             string
	changed, looked time.Time
	// loading is the row that says that the rest is still to come. isLoading says that it was there
	// at the last look, and hasLoaded that it was there at all.
	loading              *regexp.Regexp
	isLoading, hasLoaded bool
}

const (
	// answerSettles is how long an answer stays the same until it is taken for the whole.
	answerSettles = 5 * time.Second
	// answerUnseen is how long nobody may look until then. Anything can have come in between. While
	// the agent says that it is loading, nobody has to look: a slow answer can take minutes.
	answerUnseen = 20 * time.Second
)

// Said is what a command wrote on the screen.
type Said struct {
	Command string `json:"command"`
	Text    string `json:"text"`
	// Run tells this run of the command from any other.
	Run string `json:"run"`
	// Cut says that its start is no longer on the screen.
	Cut bool `json:"cut,omitempty"`
}

func (a *commandAnswers) begin(session, command, written string, shown harness.Screen, now time.Time, loading *regexp.Regexp) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.typed == nil {
		a.typed = map[string]*typedCommand{}
	}
	a.typed[session] = &typedCommand{name: harness.CommandName(command), rows: aboveBox(shown), written: written,
		run: strconv.FormatInt(now.UnixNano(), 36), changed: now, looked: now, loading: loading}
}

// above is the end of the conversation when the command was typed, as far as it is indented.
func (a *commandAnswers) above(session string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.typed[session]; c != nil {
		return harness.Bare(strings.Join(dialogPart(c.rows), "\n"))
	}
	return ""
}

// forget is for anything else that is sent.
func (a *commandAnswers) forget(session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.typed, session)
}

// since is what the command has written up to now, nil for nothing.
func (a *commandAnswers) since(session, written string, shown harness.Screen, now time.Time) *Said {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.typed[session]
	if c == nil {
		return nil
	}
	settled := c.said != nil && c.looked.Sub(c.changed) >= answerSettles
	if written != c.written || !settled && !c.isLoading && now.Sub(c.looked) > answerUnseen {
		delete(a.typed, session)
		return nil
	}
	if shown.Scrolled || elsewhere(shown) != "" || !boxShown(shown) {
		return nil
	}
	if settled {
		return c.said
	}
	c.looked = now
	rows, isCut := added(c.rows, aboveBox(shown))
	at := c.loadingRow(rows)
	if c.isLoading = at >= 0; c.isLoading {
		// Its sign blinks, or stands still for as long as it takes: either way the answer comes later.
		rows[at] = "•" + strings.TrimLeft(rows[at], "•◦")
		c.hasLoaded, c.changed = true, now
	} else if c.hasLoaded && !isCut { // without the earlier rows it could be that of an older answer
		rows = c.fromOwnName(rows)
	}
	if slices.ContainsFunc(rows[min(1, len(rows)):], sentRow.MatchString) || slices.ContainsFunc(rows, turnRow.MatchString) {
		delete(a.typed, session)
		return nil
	}
	if len(rows) == 0 && c.said != nil && c.loadingRow(strings.Split(c.said.Text, "\n")) >= 0 {
		c.said = nil // the line has gone before the answer is there
	}
	if text := strings.Join(rows, "\n"); text != "" && (c.said == nil || text != c.said.Text) {
		c.said, c.changed = &Said{Command: c.name, Text: text, Run: c.run, Cut: isCut}, now
	}
	return c.said
}

// loadingRow finds the row that says that the rest is still to come, -1 for none.
func (c *typedCommand) loadingRow(rows []string) int {
	if c.loading == nil {
		return -1
	}
	return slices.IndexFunc(rows, c.loading.MatchString)
}

// fromOwnName leaves out what was printed while the command was loading. Its answer comes below that,
// and begins with the command. The last one counts: the same can have been typed in Terminal too.
func (c *typedCommand) fromOwnName(rows []string) []string {
	last := 0
	for i, row := range rows {
		if !sentRow.MatchString(row) {
			continue
		}
		if harness.CommandName(row) != c.name {
			return rows // what follows can be the answer of that one
		}
		last = i
	}
	return rows[last:]
}

// sentRow is a message or a command that was sent, as the agent repeats it in the conversation.
var sentRow = regexp.MustCompile(`^(?:› \S|/[a-z][\w-]*(?:\s|$))`)

// turnRow stands there while the agent works.
var turnRow = regexp.MustCompile(`^[•◦] Working \(\d`)

// writtenSoFar names the conversation that the agent is in, and how long it is.
func writtenSoFar(talks []conversation) string {
	last, err := lastWritten(talks)
	if err != nil || last.path == "" {
		return ""
	}
	info, err := os.Stat(last.path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %d", last.path, info.Size())
}

// pinnedRow is the last message of the user, which Codex keeps in the first row once the
// conversation goes on above the screen.
const pinnedRow = "› "

// aboveBox returns the rows of the conversation on the screen, never nil. The first is left out
// when it can be there for any part of the conversation.
func aboveBox(shown harness.Screen) []string {
	rows := shown.Rows()
	rows = trimBlank(rows[:max(0, lastRule(rows, max(0, lastRule(rows, len(rows)))))])
	if len(rows) > 0 && strings.HasPrefix(rows[0], pinnedRow) {
		return trimBlank(rows[1:])
	}
	return trimBlank(withoutOpening(rows))
}

// withoutOpening leaves out what Codex has at the top of a new conversation: its title, and tips
// and a picture that go with the first command. What a command writes begins at the edge.
func withoutOpening(rows []string) []string {
	below := belowTop(rows)
	if len(below) == len(rows) {
		return rows
	}
	at := slices.IndexFunc(below, func(row string) bool { return edgeRow.MatchString(row) || strings.HasPrefix(row, pinnedRow) })
	if at < 0 {
		return nil
	}
	return below[at:]
}

func trimBlank(rows []string) []string {
	blank := func(row string) bool { return harness.Bare(row) == "" }
	for len(rows) > 0 && blank(rows[len(rows)-1]) {
		rows = rows[:len(rows)-1]
	}
	for len(rows) > 0 && blank(rows[0]) {
		rows = rows[1:]
	}
	return append([]string{}, rows...)
}

// added returns the rows that came below the earlier ones, the first of which can have left the
// screen meanwhile. Of a long answer the earlier rows are all gone, and its own first ones can be.
func added(before, now []string) (rows []string, isCut bool) {
	for gone := range before {
		if left := before[gone:]; len(left) <= len(now) && slices.Equal(left, now[:len(left)]) {
			return trimBlank(now[len(left):]), false
		}
	}
	return now, len(before) > 0
}
