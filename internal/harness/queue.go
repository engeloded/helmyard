package harness

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// Queue is how an agent's program takes messages while it works. It keeps them itself: this
// only says how to ask it. It is zero for a program without one.
type Queue struct {
	// AddKey queues what is in the message box.
	AddKey string
	// SendNowKeys send all that is queued at once. Without them a message is taken back and sent
	// with Enter, which is not queued there.
	SendNowKeys []string
	// TakeBackKey puts what is queued into the message box, in place of what that holds: all of
	// it, or the last one.
	TakeBackKey  string
	TakesAllBack bool
	// TakenBack is the message that a line of the conversation says was taken back. Without such a
	// line the key brought something else, such as an earlier message. nil when there are none.
	TakenBack func(line []byte) (text string, ok bool)
	// StopReturns says that Escape puts what is queued into the message box. Else it is sent.
	StopReturns bool

	// One of them tells what is queued: a line of the conversation changes it, or the rows of
	// the screen show it.
	FromLine   func(queued []Queued, line []byte) []Queued
	FromScreen func(rows []string) []Queued
}

// Queued is a message that the agent has yet to read.
type Queued struct {
	Text string `json:"text"`
	// Whole says that Text is all of it, with its line breaks.
	Whole bool      `json:"-"`
	At    time.Time `json:"-"` // zero when it is not known
	// news is what no person wrote, such as the end of a background command.
	news bool
}

// Messages leaves out what no person wrote.
func Messages(queued []Queued) []Queued {
	return slices.DeleteFunc(slices.Clone(queued), func(q Queued) bool { return q.news })
}

// QueueOf is how the agent's program takes messages while it works.
func QueueOf(h store.Harness) Queue {
	switch h {
	case store.HarnessClaude:
		// What is queued goes into the running turn at its next step.
		return Queue{AddKey: "Enter", SendNowKeys: []string{"C-x", "C-s"}, TakeBackKey: "Up", TakesAllBack: true, FromLine: claudeQueue, TakenBack: claudeTakenBack}
	case store.HarnessCodex:
		// What is queued starts the next turn. Enter goes into the running one.
		return Queue{AddKey: "Tab", TakeBackKey: "S-Left", StopReturns: true, FromScreen: codexQueue}
	default:
		return Queue{}
	}
}

// claudeNews starts what Claude queues itself.
var claudeNews = []string{"<task-notification", "<agent-message", "<cross-session-message", "<teammate-message"}

// claudePasted is what Claude puts around a long paste.
var claudePasted = regexp.MustCompile(`<pasted_content\b[^>]*>\n?|\n?</pasted_content\b[^>]*>`)

// claudeQueueLine is a record of Claude's queue, or a message that was typed.
type claudeQueueLine struct {
	Type         string    `json:"type"`
	Operation    string    `json:"operation"`
	Content      string    `json:"content"`
	Timestamp    time.Time `json:"timestamp"`
	PromptSource string    `json:"promptSource"`
}

func (l claudeQueueLine) text() string { return claudePasted.ReplaceAllString(l.Content, "") }

func claudeTakenBack(line []byte) (string, bool) {
	var l claudeQueueLine
	ok := json.Unmarshal(line, &l) == nil && l.Type == "queue-operation" && l.Operation == "popAll"
	return l.text(), ok
}

// claudeQueue follows the records of Claude's queue. One that is typed while nothing runs says
// that the queue is empty: that of a process that ended is lost.
func claudeQueue(queued []Queued, line []byte) []Queued {
	var l claudeQueueLine
	if json.Unmarshal(line, &l) != nil {
		return queued
	}
	if l.Type == "user" && l.PromptSource == "typed" {
		return nil
	}
	if l.Type != "queue-operation" {
		return queued
	}
	text := l.text()
	at := -1
	switch l.Operation {
	case "enqueue":
		news := slices.ContainsFunc(claudeNews, func(start string) bool { return strings.HasPrefix(l.Content, start) })
		return append(slices.Clone(queued), Queued{Text: text, Whole: true, At: l.Timestamp, news: news})
	case "dequeue": // the first message of a person, before all news
		if at = slices.IndexFunc(queued, func(q Queued) bool { return !q.news }); at < 0 && len(queued) > 0 {
			at = 0
		}
	case "remove", "popAll":
		at = slices.IndexFunc(queued, func(q Queued) bool { return q.Text == text })
	}
	if at < 0 {
		return queued
	}
	return slices.Delete(slices.Clone(queued), at, at+1)
}

const (
	codexQueueTitle = "• Queued follow-up inputs"
	codexQueueItem  = "  ↳ "
	codexQueueMore  = "    "
	codexQueueKey   = "shift+"
	codexQueueEnd   = "edit last queued message"
	// codexQueueCut stands for the rest of a message that is too long to show.
	codexQueueCut = "…"
)

// codexQueue reads the list above the message box, which breaks a long message into rows. An empty
// row is part of a message: the list ends with a row that names the key.
func codexQueue(rows []string) []Queued {
	title := -1
	for i, row := range rows {
		if strings.TrimSpace(row) == codexQueueTitle {
			title = i
		}
	}
	if title < 0 {
		return nil
	}
	var queued []Queued
	empty := 0
	for _, row := range rows[title+1:] {
		row = strings.TrimRight(row, " ")
		if text, ok := strings.CutPrefix(row, codexQueueItem); ok {
			queued = append(queued, Queued{Text: text, Whole: !strings.HasSuffix(text, codexQueueCut)})
			empty = 0
			continue
		}
		if row == "" {
			empty++
			continue
		}
		text, ok := strings.CutPrefix(row, codexQueueMore)
		if !ok || len(queued) == 0 {
			break
		}
		if strings.HasPrefix(text, codexQueueKey) && strings.HasSuffix(text, codexQueueEnd) {
			break
		}
		last := &queued[len(queued)-1]
		between := " " // it may be the same line, broken to fit
		if empty > 0 {
			between = strings.Repeat("\n", empty+1)
		}
		last.Text, last.Whole = last.Text+between+text, false
		empty = 0
	}
	return queued
}
