// Package notifier tells the user when something waits for them: once for each wait, on the
// bell and later on every device channel.
package notifier

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	// settle is how long after the end of a turn it alerts: the user may be reading the
	// answer. A question and a dialog alert at once.
	settle = 2 * time.Minute
	// maxPrompt bounds the question text of an alert, in runes.
	maxPrompt = 300
	// maxEnding bounds the end of an agent's last message, in runes.
	maxEnding = 200
	// tick announces a wait that settles, or whose retry is due, when no snapshot arrives.
	tick = 10 * time.Second
)

// Wait is one thing that waits for the user. The dashboard lists exactly these.
type Wait struct {
	Key string `json:"key"`
	// Name is the session's label, or its folder.
	Name     string `json:"name"`
	LedgerID string `json:"ledger_id,omitempty"`
	// SessionID is the agent's conversation.
	SessionID string      `json:"session_id"`
	Cwd       string      `json:"cwd"`
	TicketKey string      `json:"ticket_key,omitempty"`
	GroupKey  string      `json:"group_key,omitempty"`
	Asks      marker.Kind `json:"asks"`
	Prompt    string      `json:"prompt,omitempty"`
	// PlanPreview is for the live roster, and is never copied to an Event.
	PlanPreview string    `json:"plan_preview,omitempty"`
	Message     string    `json:"message"`
	Since       time.Time `json:"since"`
	// Outside marks a session the app did not start.
	Outside bool `json:"outside"`
	// InTerminal marks a question that only the session's terminal can answer.
	InTerminal bool `json:"in_terminal,omitempty"`
	// TurnEnd is when the turn ended that a Message tells of.
	TurnEnd time.Time `json:"-"`
	// TurnKey stays the same when the agent rewrites its finished marker.
	TurnKey string `json:"turn_key,omitempty"`
}

// Event is one alert.
type Event struct {
	Key, Title, Name, Message, Prompt, Cwd string
	LedgerID, SessionID, TicketKey         string
	Asks                                   marker.Kind
	InTerminal                             bool
	// Server is the key of the SessionBay where it waits, "" for this one, and ServerName what the user
	// calls it.
	Server, ServerName string
	// Page is the path that the alert leads to, "" for its session's. About names what it tells of,
	// where that is no session. Neither says anything that was written.
	Page, About string
}

// Public is the event without anything the session or the user wrote, for channels that
// pass through others' servers.
func (e Event) Public() Event {
	if IsPull(e.Asks) {
		return Event{Key: e.Key, Title: publicPull(e.Asks), Message: what(e.Asks), Asks: e.Asks, Page: e.Page, About: e.About}
	}
	if e.Asks == NewDevice {
		message := what(e.Asks)
		if e.Key == addressKey {
			message = "See the remote access in the settings"
		}
		return Event{Key: e.Key, Title: e.Title, Message: message, Asks: e.Asks}
	}
	title := "A session needs you"
	switch e.Asks {
	case marker.Message:
		title = "A session has finished"
	case Limited:
		title = "A session is paused"
	}
	return Event{Key: e.Key, Title: title, Message: what(e.Asks), Asks: e.Asks,
		LedgerID: e.LedgerID, SessionID: e.SessionID, InTerminal: e.InTerminal, Server: e.Server}
}

// Transport delivers alerts. It must not block for long.
type Transport interface {
	Send(ctx context.Context, ev Event) error
}

// background is a Transport that may take long. Each alert is sent to it on the side, so that it
// holds up no other, and counts as delivered only when its Send has succeeded.
type background interface {
	Transport
	Background()
}

// devices is a Transport that reaches several devices, each retried on its own.
type devices interface {
	Destinations() []string
	SendTo(ctx context.Context, destination string, ev Event) error
}

// Config is what a Notifier needs.
type Config struct {
	Transports []Transport
	// StatePath stores what was announced, so a restart repeats nothing. Empty keeps it in
	// memory only.
	StatePath string
	Now       func() time.Time
	// Switches are the kinds of alert that the user wants; nil wants all.
	Switches *Switches
}

func what(kind marker.Kind) string {
	switch kind {
	case marker.Question:
		return "Question"
	case marker.Dialog:
		return "Waits for your answer"
	case marker.Plan:
		return "Plan to approve"
	case Limited:
		return "Stopped by a usage or rate limit"
	case PullFailed:
		return "Checks failed"
	case PullReady:
		return "Ready to merge"
	case PullReview:
		return "Review asked"
	case NewDevice:
		return "See which devices are logged in"
	}
	return "Finished its turn"
}

// Key tells one wait from every other. What an agent asks can turn out to be about a plan only after it was
// told, and stays one wait.
func Key(ask watcher.Ask) string {
	kind := ask.Asks
	if ask.Request {
		kind = marker.Dialog
	}
	return ask.Conversation + "|" + string(kind) + "|" + ask.ID
}

// TurnKey identifies a completed turn independently of its marker.
func TurnKey(ask watcher.Ask) string {
	return ask.Conversation + "|" + ask.TurnEnd.UTC().Format(time.RFC3339Nano)
}

// UnreadKey is the TurnKey of a conversation that the user marked unread, and what the page names to mark
// it. It is one for each conversation, so that a page that stays open on it keeps the mark.
func UnreadKey(conversation string) string { return conversation + "|unread" }

// describe makes the wait and the alert of one ask.
func describe(ask watcher.Ask, rows map[string]store.Session) (Wait, Event) {
	row, known := rows[ask.SessionID]
	w := Wait{
		Key: Key(ask), SessionID: ask.Conversation, Cwd: ask.Cwd,
		Asks: ask.Asks, Prompt: ask.Prompt, PlanPreview: ask.PlanPreview, Message: what(ask.Asks), Since: ask.Since, Outside: ask.SessionID == "", InTerminal: ask.InTerminal, TurnEnd: ask.TurnEnd,
		Name: "session in " + filepath.Base(ask.Cwd),
	}
	if known {
		row.Cwd = cmp.Or(row.Cwd, ask.Cwd) // a copy, for the name
		w.LedgerID, w.Name, w.TicketKey = row.ID, overview.Name(row), row.TicketKey
	}
	if ask.Asks == marker.Message {
		w.TurnKey = TurnKey(ask)
		if ask.ReadAgain {
			w.TurnKey, w.Message = UnreadKey(ask.Conversation), "Marked unread"
		}
		if w.Prompt = ending(ask.Prompt); w.Prompt != "" {
			w.Message = "Finished"
		}
	}
	if text := []rune(strings.Join(strings.Fields(w.Prompt), " ")); len(text) > maxPrompt {
		w.Message += ": " + string(text[:maxPrompt]) + "…"
	} else if len(text) > 0 {
		w.Message += ": " + string(text)
	}
	title := w.Name + " needs you"
	if ask.Asks == marker.Message {
		title = w.Name + " has finished"
	}
	return w, Event{
		Key: w.Key, Title: title, Name: w.Name, Message: w.Message, Prompt: w.Prompt, Cwd: w.Cwd,
		LedgerID: w.LedgerID, SessionID: w.SessionID, TicketKey: w.TicketKey, Asks: w.Asks, InTerminal: w.InTerminal,
	}
}

var markdownMarks = strings.NewReplacer("**", "", "`", "")

// ending is the end of a message in one line: what an agent asks for stands there.
func ending(text string) string {
	words := strings.Fields(markdownMarks.Replace(text))
	size, from := 0, len(words)
	for from > 0 && size+len([]rune(words[from-1])) < maxEnding {
		from--
		size += len([]rune(words[from])) + 1
	}
	end := strings.Join(words[from:], " ")
	if from > 0 && end != "" {
		return "…" + end
	}
	return end
}

// helper reports a session whose live parent looks after it. ended holds the sessions
// whose agent has ended: they look after nothing.
func helper(id string, rows map[string]store.Session, ended map[string]bool) bool {
	parent, ok := rows[rows[id].ParentSessionID]
	return ok && parent.State != store.StateDead && !ended[parent.ID]
}

// Observe records what the snapshot holds open and returns it. sessions are those of the
// app that have not ended. It never waits for a send.
func (n *Notifier) Observe(snap watcher.Snapshot, sessions []store.Session) []Wait {
	rows := make(map[string]store.Session, len(sessions))
	for _, row := range sessions {
		rows[row.ID] = row
	}
	waits := make([]Wait, 0, len(snap.Asks))
	var open []item
	for _, ask := range snap.Asks {
		w, ev := describe(ask, rows)
		waits = append(waits, w)
		one := item{event: ev, alerts: true}
		if ask.Asks == marker.Message {
			one.settle, one.alerts = settle, !ask.ReadAgain && !helper(ask.SessionID, rows, snap.Ended)
		}
		open = append(open, one)
	}
	for id, limit := range snap.Paused {
		open = append(open, paused(rows[id], limit, snap, rows))
	}
	slices.SortStableFunc(waits, func(a, b Wait) int { return a.Since.Compare(b.Since) })
	n.observe(open, waits, snap.Paused)
	select {
	case n.wake <- struct{}{}:
	default:
	}
	return slices.Clone(waits)
}

// Waits is what waits for the user, as of the last snapshot.
func (n *Notifier) Waits() []Wait {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.waits)
}

// Run sends the alerts until ctx is done.
func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	defer n.sending.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.wake:
		case <-ticker.C:
		}
		for ctx.Err() == nil && n.deliver(ctx) {
		}
	}
}
