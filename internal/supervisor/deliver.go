package supervisor

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/guard"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

// How long a delivery waits for the recipient to start a turn on the message, and how
// often it looks.
var (
	turnStartWait = 15 * time.Second
	turnStartPoll = 200 * time.Millisecond
)

// menuSettle is how long the input box has to be gone before that is a menu. An agent that
// redraws its screen has none for a moment.
var menuSettle = 1500 * time.Millisecond

// unknownSettle is how long a command has to stay in the input box after Enter before the agent
// did not know it. A busy host can be slow to take the key.
var unknownSettle = 3 * time.Second

// typingBudget bounds the checks and the typing, during which the session cannot be killed
// or resumed.
var typingBudget = 12 * time.Second

// Questions tells whether the agent waits for the user in that conversation. It must fail
// when it has not yet read the transcript as written at that time.
type Questions func(conversationID string, written time.Time) (bool, error)

// Deliver types text into a session and sends it, but only while its main agent is idle: its turn
// finished, it asks no question and its input box is empty. What it runs in the background does
// not matter. It waits for nobody: a session that is being messaged, started or ended is busy.
// begin is called right before the first key; when it fails, nothing is typed. The error says why
// a check failed or why the outcome is unconfirmed.
func (s *Supervisor) Deliver(ctx context.Context, id, text string, begin func() error) (store.MessageOutcome, store.MessageRefusal, error) {
	// A caller that hangs up must not leave half a message in the input box.
	e := errand{text: harness.AsMessage(harness.PlainText(text)), over: turnFinished}
	if begin != nil {
		e.begin = func(recipient) error { return begin() }
	}
	d := s.deliver(context.WithoutCancel(ctx), id, e)
	return d.outcome, d.why, d.err
}

// input reads and types into an agent's pane. Tests put fakes in place of tmux.
type input interface {
	View(ctx context.Context, pane tmux.Pane) (harness.Screen, error)
	Press(ctx context.Context, pane tmux.Pane, key string) error
	Paste(ctx context.Context, pane tmux.Pane, text string) error
	Submit(ctx context.Context, pane tmux.Pane, photos []string, text string, ready func() string) error
	LeaveCopyMode(ctx context.Context, pane tmux.Pane) error
	GiveRoom(ctx context.Context, pane tmux.Pane) (bool, error)
	CanBorrowRows(ctx context.Context, pane tmux.Pane) (bool, error)
	BorrowRows(ctx context.Context, pane tmux.Pane) (giveBack func() error, err error)
	LendRows(ctx context.Context, pane tmux.Pane, needed, high func(cols int) int) (*tmux.RowLoan, error)
}

// errand is what to type into a session, and what has to hold for that.
type errand struct {
	photos []string // absolute paths
	text   string
	over   turnCheck
	// byUser is for what a person writes now. They see what goes on.
	byUser bool
	// atOnce sends the text into the turn that runs.
	atOnce bool
	// start is the plan that the text is about, "" for none: only that one, while it waits.
	start string
	// shell runs the text as a shell line. No other errand may.
	shell bool
	// begin, unless nil, has to succeed before the first key.
	begin func(recipient) error
	// wanted, unless nil, is asked right before the Enter of a shell line.
	wanted func() bool
}

// busy is why the session does not take the errand now. Chat knows only that it is busy.
func (e errand) busy(why store.MessageRefusal) store.MessageRefusal {
	if e.byUser {
		return store.RefusedBusy
	}
	return why
}

// delivery is what came of an errand.
type delivery struct {
	outcome store.MessageOutcome
	why     store.MessageRefusal // "" unless refused
	// menu says that a command waits on the screen for the user to choose something.
	menu bool
	// queued says that the agent keeps the message until it reads it.
	queued bool
	// err says why a check failed or why the outcome is not known. It never holds the text.
	err error
}

func refused(why store.MessageRefusal) delivery {
	return delivery{outcome: store.MessageRefused, why: why}
}

// deliver waits for nobody: a session that is being messaged, started or ended is busy.
func (s *Supervisor) deliver(ctx context.Context, id string, e errand) delivery {
	sent, ok := s.sending.tryAcquire(id)
	if !ok {
		return refused(store.RefusedBusy)
	}
	defer sent()
	typed, ok := s.holdRun(id)
	if !ok {
		return refused(store.RefusedBusy)
	}
	return s.deliverHeld(ctx, id, e, typed)
}

// deliverHeld is deliver for one who holds the keys. typed is called once nothing more is typed.
func (s *Supervisor) deliverHeld(ctx context.Context, id string, e errand, typed func()) delivery {
	to, refusal, err := s.typeAndRelease(ctx, id, e, typed)
	if refusal != "" {
		return delivery{outcome: store.MessageRefused, why: refusal, err: err}
	}
	if err != nil {
		return delivery{outcome: store.MessageUnconfirmed, err: err}
	}
	var d delivery
	if err := guard.Do("the look for what became of a message", func() error {
		if e.shell {
			d = s.awaitShellLine(ctx, to, e)
		} else {
			d = s.awaitReceipt(ctx, to, e)
		}
		return nil
	}); err != nil {
		return delivery{outcome: store.MessageUnconfirmed, err: err}
	}
	return d
}

func (s *Supervisor) typeAndRelease(ctx context.Context, id string, e errand, typed func()) (recipient, store.MessageRefusal, error) {
	defer typed() // also after a panic, or the session could not be stopped or resumed any more
	return s.typeMessage(ctx, id, e)
}

// awaitReceipt looks for the message in the agent's conversation. A command the user sent may
// start no turn there, but it leaves the input box: that is empty again, or a menu is in its
// place. One that the agent does not know stays there, or the agent says so.
func (s *Supervisor) awaitReceipt(ctx context.Context, to recipient, e errand) delivery {
	command := e.byUser && harness.IsCommand(e.text)
	boxSeen, sent, taken := time.Now(), time.Now(), false
	for deadline := time.Now().Add(turnStartWait); ; time.Sleep(turnStartPoll) {
		talks := s.withNewTalks(to)
		if received(talks, e.text, len(e.photos)) {
			return delivery{outcome: store.MessageDelivered}
		}
		if e.byUser && s.keeps(ctx, to, e) {
			return delivery{outcome: store.MessageDelivered, queued: true}
		}
		if command {
			shown, err := s.input.View(ctx, to.pane)
			switch box := harness.ReadComposer(shown); {
			case s.agentLeft(ctx, to): // as after /exit
				return delivery{outcome: store.MessageDelivered}
			case err == nil && harness.ComposerHolds(shown, e.text, 0) && time.Since(sent) >= unknownSettle:
				if s.clearBox(ctx, to) && !received(talks, e.text, 0) {
					return refused(store.RefusedCommand)
				}
				return delivery{outcome: store.MessageUnconfirmed}
			case err != nil || shown.Scrolled || box == harness.ComposerDraft || box == harness.ComposerElsewhere:
				boxSeen = time.Now()
			case box == harness.ComposerEmpty && unknownCommand(talks):
				return refused(store.RefusedCommand)
			case box == harness.ComposerEmpty && taken: // seen twice, since the agent writes that down later
				return delivery{outcome: store.MessageDelivered}
			case box == harness.ComposerEmpty:
				taken = true
			case time.Since(boxSeen) >= menuSettle:
				s.menus.open(to.row.ID, writtenSoFar(talks), s.said.above(to.row.ID), shown.Rows())
				return delivery{outcome: store.MessageDelivered, menu: true}
			}
		}
		if time.Now().After(deadline) {
			return delivery{outcome: store.MessageUnconfirmed}
		}
	}
}

// keeps reports that the agent has the message in its queue, and no longer in its message box.
func (s *Supervisor) keeps(ctx context.Context, to recipient, e errand) bool {
	queued, err := s.queueOf(ctx, to)
	if err != nil || !slices.ContainsFunc(queued, func(q harness.Queued) bool {
		return sameMessage(q, UserMessage{Text: e.text, Photos: e.photos})
	}) {
		return false
	}
	shown, err := s.input.View(ctx, to.pane)
	return err == nil && !harness.ComposerHolds(shown, e.text, len(e.photos))
}

// withNewTalks adds the conversations that the agent began since it was found idle. The message
// can begin one, also while the one before /clear is still open.
func (s *Supervisor) withNewTalks(to recipient) []conversation {
	now, err := s.conversationsOf(to.row, to.pane.PID)
	if err != nil {
		return to.talks
	}
	return append(slices.Clone(to.talks), slices.DeleteFunc(now, func(c conversation) bool {
		return slices.ContainsFunc(to.talks, func(known conversation) bool { return known.path == c.path })
	})...)
}

// agentLeft reports that the agent ended since it was found idle.
func (s *Supervisor) agentLeft(ctx context.Context, to recipient) bool {
	row, terminal, err := s.terminalOf(ctx, to.row.ID)
	if errors.Is(err, ErrNoTerminal) || errors.Is(err, ErrStopping) {
		return true
	}
	if err != nil {
		return false
	}
	now, there, err := s.agentIn(row, terminal)
	return err == nil && (!there || now.again != to.agent.again)
}

// unknownCommand reports that the agent wrote that it does not know the command it was given.
func unknownCommand(talks []conversation) bool {
	return slices.ContainsFunc(talks, func(c conversation) bool {
		unknown, err := harness.UnknownCommand(c.path, c.size)
		return err == nil && unknown
	})
}

// typeMessage checks the session and types the text. The caller sees to it that nobody can kill or
// resume it meanwhile.
// Nothing was typed when it names a refusal; after any other error something may have been.
func (s *Supervisor) typeMessage(ctx context.Context, id string, e errand) (recipient, store.MessageRefusal, error) {
	typing, cancel := context.WithTimeout(ctx, typingBudget)
	defer cancel()
	var to recipient
	var refusal store.MessageRefusal
	err := guard.Do("the check before a message", func() (err error) {
		to, refusal, err = s.idleRecipient(typing, id, e)
		return err
	})
	if err != nil {
		return recipient{}, store.RefusedUnchecked, err
	}
	if refusal != "" {
		return recipient{}, refusal, nil
	}
	if e.begin != nil {
		if err := e.begin(to); err != nil {
			if e.shell {
				return recipient{}, store.RefusedUnchecked, err
			}
			return recipient{}, store.RefusedWithdrawn, err
		}
	}
	if e.shell {
		err := guard.Do("typing a shell line", func() (err error) {
			refusal, err = s.submitShellLine(ctx, typing, to, e)
			return err
		})
		return to, refusal, err
	}
	room := s.roomForBox(to)
	defer room.close() // after the look below, which needs it too
	if err = guard.Do("typing a message", func() error { return s.submitIn(typing, room, to, e) }); err != nil {
		// Somebody switched the box to shell mode meanwhile. No message may stay there, but a line
		// that the user types there is theirs.
		_ = guard.Do("clearing the box after a message", func() error {
			if shown, viewErr := s.input.View(ctx, to.pane); viewErr == nil && harness.RunsWith(shown, e.text) {
				s.clearBox(ctx, to)
			}
			return nil
		})
	}
	return to, "", err
}

// submit types the text and sends it, or queues it with an agent that works.
func (s *Supervisor) submit(ctx context.Context, to recipient, e errand) error {
	room := s.roomForBox(to)
	defer room.close()
	return s.submitIn(ctx, room, to, e)
}

func (s *Supervisor) submitIn(ctx context.Context, room *boxRoom, to recipient, e errand) error {
	return s.input.Submit(ctx, to.pane, e.photos, e.text, room.whole(ctx, func() string {
		if !s.unchanged(to, e) {
			return ""
		}
		if ok, err := s.planWaits(to, e); err != nil || !ok {
			return ""
		}
		key := "Enter"
		if over, err := turnsOver(to.talks); err == nil && !over && !e.atOnce && to.queue.AddKey != "" {
			key = to.queue.AddKey
		}
		// The look at the screen comes last: the key follows it at once.
		shown, err := s.input.View(ctx, to.pane)
		if err != nil || harness.BoxLabel(shown) != to.boxLabel || !harness.ComposerHolds(shown, e.text, len(e.photos)) {
			return ""
		}
		return key
	}))
}

// unchanged reports that the agent is where it was found, asks nothing and, unless it is the
// user who writes, started no turn there. Reading a long transcript takes a while, so the rest
// is looked up after it.
func (s *Supervisor) unchanged(to recipient, e errand) bool {
	if (!e.byUser || e.start != "") && moved(to.talks, e.over) {
		return false
	}
	if waits, err := s.asksAnything(to.talks, e.byUser); err != nil || waits {
		return false
	}
	now, err := s.conversationsOf(to.row, to.pane.PID)
	return err == nil && to.agent.inFront() && slices.EqualFunc(now, to.talks, func(a, b conversation) bool { return a.path == b.path })
}

// planWaits reports that the plan to begin with, if that is the errand, is still the one beside the
// conversation, and that the agent waits for it.
func (s *Supervisor) planWaits(to recipient, e errand) (bool, error) {
	if e.start == "" {
		return true, nil
	}
	if len(to.talks) == 0 {
		return false, nil
	}
	talk, err := lastWritten(to.talks)
	if err != nil {
		return false, err
	}
	plan, err := s.sideFiles.Read(chat.File{ID: talk.id, Path: talk.path, Format: harness.FormatOf(to.row.Harness)})
	return plan.Waiting && plan.Version == e.start, err
}

// recipient is a session: the pane to type into, and what its agent may be in.
type recipient struct {
	row   store.Session
	runID string
	// pane is agent.Pane.
	pane  tmux.Pane
	agent agentPane
	talks []conversation
	queue harness.Queue
	// boxLabel is what the rule above its input box said when that was found empty.
	boxLabel string
	// above is what a menu that Chat opened has above it, see openedMenus.
	above string
}

// recipientOf finds the pane of a live session's agent. It names why there is none to type
// into, "" when there is one.
func (s *Supervisor) recipientOf(ctx context.Context, id string) (recipient, store.MessageRefusal, error) {
	row, terminal, err := s.terminalOf(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return recipient{}, store.RefusedNotFound, nil
	case errors.Is(err, ErrNoTerminal), errors.Is(err, ErrStopping):
		return recipient{}, store.RefusedDead, nil
	case err != nil:
		return recipient{}, "", err
	case row.State == store.StatePending:
		return recipient{}, store.RefusedBusy, nil
	}
	agent, there, err := s.agentIn(row, terminal)
	if err != nil {
		return recipient{}, "", err
	}
	if !there {
		return recipient{}, store.RefusedDead, nil
	}
	talks, err := s.conversationsOf(row, agent.PID)
	return recipient{
		row: row, runID: terminal.RunID, pane: agent.Pane, agent: agent, talks: talks, queue: harness.QueueOf(row.Harness),
		above: s.menus.above(id, writtenSoFar(talks)),
	}, "", err
}

// idleRecipient names why the session cannot take a message now, "" when it can.
func (s *Supervisor) idleRecipient(ctx context.Context, id string, e errand) (recipient, store.MessageRefusal, error) {
	to, refusal, err := s.recipientOf(ctx, id)
	if err != nil || refusal != "" {
		return recipient{}, refusal, err
	}
	// One that the user started can have been given work, which only its conversation tells.
	if to.agent.byHand() && len(to.talks) == 0 && !e.byUser {
		return recipient{}, store.RefusedTurn, nil
	}
	if waits, err := s.asksAnything(to.talks, e.byUser); err != nil {
		return recipient{}, "", err
	} else if waits {
		return recipient{}, store.RefusedQuestion, nil
	}
	// Without a turn yet, the empty input box says that the agent is idle. The prompt that a
	// session starts with can still be on its way: whoever sends has to know that.
	if len(to.talks) > 0 {
		talks, ended, err := allEnded(to.talks, e.over)
		if err != nil {
			return recipient{}, "", err
		}
		if !ended {
			why := store.RefusedTurn
			if _, over, err := allEnded(to.talks, turnOver); err == nil && over {
				why = store.RefusedStopped
			}
			return recipient{}, e.busy(why), nil
		}
		to.talks = talks
	}
	if e.shell {
		if busy, err := s.hasWork(ctx, to); err != nil {
			return recipient{}, "", err
		} else if busy {
			return recipient{}, store.RefusedShellBusy, nil
		}
	}
	refusal, err = s.checkIdle(ctx, &to, e)
	return to, refusal, err
}

func (s *Supervisor) checkIdle(ctx context.Context, to *recipient, e errand) (store.MessageRefusal, error) {
	// Again, now that it is known when each was written: it may just have asked something.
	if waits, err := s.asksAnything(to.talks, e.byUser); err != nil {
		return "", err
	} else if waits {
		return store.RefusedQuestion, nil
	}
	if !s.unchanged(*to, e) {
		return e.busy(store.RefusedTurn), nil
	}
	if ok, err := s.planWaits(*to, e); err != nil {
		return "", err
	} else if !ok {
		return store.RefusedChanged, nil
	}
	// Last, since a person can start typing at any time.
	shown, err := s.viewPrompt(ctx, *to, e.byUser)
	if err != nil {
		return "", err
	}
	switch harness.ReadComposer(shown) {
	case harness.ComposerEmpty:
		to.boxLabel = harness.BoxLabel(shown)
		return "", nil
	case harness.ComposerElsewhere:
		return elsewhere(shown), nil
	case harness.ComposerDraft:
		if harness.InShellMode(shown) {
			return store.RefusedShellMode, nil
		}
		return store.RefusedDraft, nil
	default:
		return e.busy(store.RefusedScreen), nil
	}
}

// elsewhere names who gets the keys in place of the main agent, "" for nobody.
func elsewhere(v harness.Screen) store.MessageRefusal {
	switch {
	case v.Side == harness.SideFocused:
		return store.RefusedSidePane
	case harness.SubagentShown(v):
		return store.RefusedSubagent
	}
	return ""
}

// viewPrompt is what the pane shows. When a person wants to write, one that was scrolled up goes
// back to its prompt first, as with a key they press.
func (s *Supervisor) viewPrompt(ctx context.Context, to recipient, byUser bool) (harness.Screen, error) {
	shown, err := s.input.View(ctx, to.pane)
	if err != nil || !byUser || !shown.Scrolled {
		return shown, err
	}
	if err := s.input.LeaveCopyMode(ctx, to.pane); err != nil {
		return harness.Screen{}, err
	}
	return s.input.View(ctx, to.pane)
}

// asksAnything reports that the agent asked the user something in any of the conversations. A
// person who writes sees the screen, so the watcher need not have read what was written last: an
// agent that works writes all the time, and a dialog leaves no input box.
func (s *Supervisor) asksAnything(talks []conversation, byUser bool) (bool, error) {
	for _, c := range talks {
		written := c.written
		if byUser {
			written = time.Time{}
		}
		if waits, err := s.cfg.Questions(c.id, written); err != nil || waits {
			return waits, err
		}
	}
	return false, nil
}
