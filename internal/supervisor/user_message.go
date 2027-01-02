package supervisor

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// UserMessage is what a person wrote in the Chat of SessionBay.
type UserMessage struct {
	Text   string
	Photos []string // absolute paths
	// AtOnce goes into the turn that runs, not into the queue.
	AtOnce bool
	// Start is the version of the plan beside the conversation that the agent is to begin with. The
	// message is then no other than that.
	Start string
	// Sure says that the person has confirmed a command that asks for it.
	Sure bool
	// Shell runs the text as a shell line, as the agent's own message box does with one that begins
	// with "!". Only the request for what a person wrote in Chat's message box may set it: any other
	// text stays a message, whatever it begins with.
	Shell bool
}

// Sent is what became of it.
type Sent struct {
	store.SessionMessage
	// Detail is the agent’s error from this send, only in its live response.
	Detail string
	// OpenedMenu says that a command waits in the terminal for the user to choose something.
	OpenedMenu bool
	// Queued says that the agent works, and keeps the message until it reads it.
	Queued bool
}

// A session can be busy for a moment, as when its agent draws the screen anew. Nothing is typed
// meanwhile, so it is safe to look again.
var (
	busyWait = 5 * time.Second
	busyPoll = 500 * time.Millisecond
)

// commandRefusal keeps back a command that is not for Chat, or that the user has to confirm.
func commandRefusal(kind store.Harness, message UserMessage) store.MessageRefusal {
	if message.Shell {
		if harness.RulesOf(kind).Shell == nil || !isShellLine(message) {
			return store.RefusedNotFound
		}
		return ""
	}
	switch rule := harness.RulesOf(kind).Of(message.Text); {
	case rule == harness.RuleTerminal:
		return store.RefusedTerminal
	case rule == harness.RuleModel:
		return store.RefusedModel
	case rule == harness.RuleDefault && !message.Sure:
		return store.RefusedDefault
	case rule == harness.RuleAsk && !message.Sure:
		return store.RefusedUnsure
	}
	return ""
}

// beforeMessage is commandRefusal for a session. Before a command that may go it notes what is on
// the screen, when that is where its answer will be.
func (s *Supervisor) beforeMessage(ctx context.Context, id string, message UserMessage) store.MessageRefusal {
	s.said.forget(id)
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return "" // sending says why, since it needs the row too
	}
	if refusal := commandRefusal(row.Harness, message); refusal != "" {
		return refusal
	}
	if !harness.IsCommand(message.Text) {
		return ""
	}
	rules := harness.RulesOf(row.Harness)
	opensServers := rules.Servers.Page != nil && harness.CommandName(message.Text) == rules.Servers.Command
	if !rules.OnScreen && !opensServers {
		return ""
	}
	to, refusal, err := s.recipientOf(ctx, id)
	if err != nil && !errors.Is(err, errNoConversation) || refusal != "" {
		return ""
	}
	if opensServers {
		s.inServers.Store(id, serversOpen{pid: to.pane.PID, until: time.Now().Add(serversOpening)})
	}
	if !rules.OnScreen {
		return ""
	}
	if shown, err := s.input.View(ctx, to.pane); err == nil && boxShown(shown) {
		s.said.begin(id, message.Text, writtenSoFar(to.talks), shown, time.Now(), rules.Loading)
	}
	return ""
}

// typed is the text as it goes into the input box. An agent runs a text that starts with "!" in
// a shell, takes a path at the start for a command, and can have a list of suggestions open for
// a name at the end, where Enter only picks one. A space prevents each.
func (m UserMessage) typed() string {
	if m.Text == "" {
		return ""
	}
	if !m.Shell {
		m.Text = harness.AsMessage(m.Text)
	}
	if strings.HasPrefix(m.Text, "/") && !harness.IsCommand(m.Text) {
		return " " + m.Text + " "
	}
	return m.Text + " "
}

// SendFromChat types what the user wrote in Chat into the session and sends it, under the rules
// of Deliver but for what errand.byUser allows: an agent that works queues it. The page makes the
// id, which is on record before the first key: a message is typed at most once, however often the
// request is repeated.
func (s *Supervisor) SendFromChat(ctx context.Context, sessionID, messageID string, message UserMessage) (Sent, error) {
	known, err := s.SentFromChat(sessionID, messageID)
	if !errors.Is(err, store.ErrNotFound) {
		return Sent{SessionMessage: known}, err
	}
	return s.sendAsUser(ctx, sessionID, messageID, message, s.deliver)
}

// sendAsUser is SendFromChat for a message that is not on record yet.
func (s *Supervisor) sendAsUser(ctx context.Context, sessionID, messageID string, message UserMessage, deliver func(context.Context, string, errand) delivery) (Sent, error) {
	ctx = context.WithoutCancel(ctx)
	m, err := s.cfg.Store.RecordMessage(store.SessionMessage{ID: messageID, SessionID: sessionID, Outcome: store.MessageUnconfirmed})
	if errors.Is(err, store.ErrMessageKnown) { // the same request twice at once: the other one types
		known, err := s.SentFromChat(sessionID, messageID)
		return Sent{SessionMessage: known}, err
	}
	if err != nil {
		return Sent{}, err
	}
	s.keepForUser(sessionID)
	if refusal := s.beforeMessage(ctx, sessionID, message); refusal != "" {
		return Sent{SessionMessage: s.settleMessage(m, refused(refusal))}, nil
	}
	e := errand{messageID: messageID, photos: message.Photos, text: message.typed(), over: atAnyTime, byUser: true, atOnce: message.AtOnce, shell: message.Shell}
	if message.Start != "" {
		// Queued behind a turn it could start another plan.
		e.text, e.photos, e.start, e.over = UserMessage{Text: chat.StartPlan}.typed(), nil, message.Start, turnOver
	}
	patiently := func(e errand) delivery {
		d := deliver(ctx, sessionID, e)
		for deadline := time.Now().Add(busyWait); mayPass(d.why) && (e.wanted == nil || e.wanted()) && time.Now().Before(deadline); {
			time.Sleep(busyPoll)
			d = deliver(ctx, sessionID, e)
		}
		return d
	}
	if message.Shell {
		m, err = s.sendShellLine(ctx, m, message.Text, e, patiently)
		return Sent{SessionMessage: m}, err
	}
	d := patiently(e)
	if d.err != nil && d.outcome != store.MessageUnconfirmed { // that one is logged already
		log.Printf("message %s to session %s: %s: %v", messageID, sessionID, d.outcome, d.err)
	}
	return Sent{SessionMessage: s.settleMessage(m, d), OpenedMenu: d.menu, Queued: d.queued, Detail: d.detail}, nil
}

// SentFromChat is the record of a message to the session, or store.ErrNotFound. A shell line that
// waits is store.MessageWaiting.
func (s *Supervisor) SentFromChat(sessionID, messageID string) (store.SessionMessage, error) {
	waits := s.lineWaits(sessionID, messageID) // first, or what is read here could be older
	m, err := s.cfg.Store.SessionMessage(messageID)
	if err == nil && m.SessionID != sessionID {
		return store.SessionMessage{}, store.ErrNotFound
	}
	if err == nil && m.Outcome == store.MessageUnconfirmed {
		m, err = s.lookLate(m)
	}
	if err == nil && waits {
		m.Outcome, m.Reason = store.MessageWaiting, ""
	}
	return m, err
}

// settleMessage records what became of a message that is on record as unconfirmed.
func (s *Supervisor) settleMessage(m store.SessionMessage, d delivery) store.SessionMessage {
	if d.outcome == store.MessageUnconfirmed {
		return m
	}
	if err := s.cfg.Store.SettleMessage(m.ID, d.outcome, d.why); err != nil {
		// The answer stays what the ledger says.
		log.Printf("message %s to session %s: %s, but not recorded: %v", m.ID, m.SessionID, d.outcome, err)
		return m
	}
	m.Outcome, m.Reason = d.outcome, d.why
	return m
}

func mayPass(why store.MessageRefusal) bool {
	return why == store.RefusedBusy || why == store.RefusedUnchecked
}
