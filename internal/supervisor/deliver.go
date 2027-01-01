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
	// settingsMenu requires the CLI's completion before Enter, which could otherwise
	// send an ordinary message.
	settingsMenu bool
	// start is the plan that the text is about, "" for none: only that one, while it waits.
	start string
	// shell runs the text as a shell line. No other errand may.
	shell bool
	// begin, unless nil, has to succeed before the first key.
	begin func(recipient) error
	// messageID is that of the user's message, "" for anything else.
	messageID string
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
	// detail is text shown by the agent during composition, for Chat only.
	detail string
	// menu says that a command waits on the screen for the user to choose something.
	menu bool
	// queued says that the agent keeps the message until it reads it.
	queued bool
	// to is the recipient of one that may have been typed, and saw what its message box held when
	// no receipt came.
	to  recipient
	saw string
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
func (s *Supervisor) deliverHeld(ctx context.Context, id string, e errand, typed func()) (d delivery) {
	// Before the session is free again, so that whatever is typed next knows of this one.
	defer func() {
		if d.outcome == store.MessageUnconfirmed && e.messageID != "" {
			s.doubt(id, e, d)
		}
	}()
	room := &boxRoom{s: s}
	defer room.close()
	to, refusal, detail, err := s.typeAndRelease(ctx, id, room, e, typed)
	if !e.shell && !(e.byUser && harness.IsCommand(e.text)) {
		room.close() // only command receipts recheck the text in the box
	}
	if refusal != "" {
		return delivery{outcome: store.MessageRefused, why: refusal, detail: detail, err: err}
	}
	// After a failure a person's message may still be sent: the key can have gone through, or
	// they press it in the terminal. Then only a real receipt counts, since an empty composer
	// alone cannot establish that a command ran.
	receiptOnly := err != nil && e.byUser && !e.shell
	if err != nil && !receiptOnly {
		return delivery{outcome: store.MessageUnconfirmed, err: err}
	}
	if err := guard.Do("the look for what became of a message", func() error {
		if e.shell {
			d = s.awaitShellLine(ctx, to)
		} else {
			d = s.awaitReceipt(ctx, to, e, !receiptOnly)
		}
		return nil
	}); err != nil {
		return delivery{outcome: store.MessageUnconfirmed, to: to, err: err}
	}
	if d.outcome == store.MessageUnconfirmed {
		d.to, d.err = to, err
	}
	return d
}

func (s *Supervisor) typeAndRelease(ctx context.Context, id string, room *boxRoom, e errand, typed func()) (recipient, store.MessageRefusal, string, error) {
	defer typed() // also after a panic, or the session could not be stopped or resumed any more
	to, refusal, err := s.typeMessage(ctx, id, room, e)
	if !errors.Is(err, tmux.ErrNotSubmitted) || !e.byUser || e.shell {
		return to, refusal, "", err
	}
	detail, settled := s.inputFailure(ctx, to)
	if !settled {
		// Something other than this attempt could have sent the draft. Look for its receipt.
		return to, "", "", err
	}
	return to, store.RefusedNotSubmitted, detail, nil
}

// inputFailure reads a diagnostic only when no other input or conversation change is evident.
// ok also means the composer can still be identified, so an unpressed send key is conclusive.
func (s *Supervisor) inputFailure(ctx context.Context, to recipient) (detail string, ok bool) {
	look, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	talks, err := s.conversationsOf(to.row, to.pane.PID)
	if err != nil || grew(to.talks) || !slices.EqualFunc(to.talks, talks, func(a, b conversation) bool { return a.path == b.path }) {
		return "", false
	}
	shown, err := s.input.View(look, to.pane)
	if err != nil || harness.BoxLabel(shown) != to.boxLabel || s.terminalUsedSince(look, to) {
		return "", false
	}
	if box := harness.ReadComposer(shown); box != harness.ComposerEmpty && box != harness.ComposerDraft {
		return "", false
	}
	if idle, err := turnsOver(to.talks); err == nil && idle {
		detail = harness.NewInputError(to.row.Harness, to.beforeInput, shown)
	}
	return detail, true
}

// typeMessage checks the session and types the text. The caller sees to it that nobody can kill or
// resume it meanwhile.
// Nothing was typed when it names a refusal; after any other error something may have been.
func (s *Supervisor) typeMessage(ctx context.Context, id string, room *boxRoom, e errand) (recipient, store.MessageRefusal, error) {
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
	to.twin = s.endDoubt(ctx, to, e)
	room.to = to
	if e.shell {
		err := guard.Do("typing a shell line", func() (err error) {
			refusal, err = s.submitShellLine(ctx, typing, room, to, e)
			return err
		})
		return to, refusal, err
	}
	err = guard.Do("typing a message", func() error { return s.submitIn(typing, room, to, e) })
	if err != nil && !e.byUser {
		// Preserve the inter-session delivery behavior. Chat instead leaves the terminal
		// alone after a failed send, since its composer can contain newer input.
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
		if !e.atOnce && to.queue.AddKey != "" {
			if over, err := turnsOver(to.talks); err == nil && !over {
				key = to.queue.AddKey
			}
		}
		// The look at the screen comes last: the key follows it at once.
		shown, err := s.input.View(ctx, to.pane)
		if err != nil || harness.BoxLabel(shown) != to.boxLabel || !harness.ComposerHolds(shown, e.text, len(e.photos)) {
			return ""
		}
		if e.settingsMenu && !harness.ComposerListsCommand(shown, e.text) {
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
	boxLabel    string
	beforeInput harness.Screen
	inputSince  time.Time
	// twin says that an equal message was still on its way when this one was typed, so a line with
	// these words can be either one.
	twin bool
	// above is what a menu that Chat opened has above it, see openedMenus.
	above string
	// screenChoice uses the complete, structurally recognized dialog, including its opening rule.
	screenChoice bool
	// resumeStarted is set only when this run explicitly resumed its only transcript.
	resumeStarted time.Time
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
		to.boxLabel, to.beforeInput, to.inputSince = harness.BoxLabel(shown), shown, time.Now()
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
