package supervisor

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// StopOutcome is what came of asking an agent to stop.
type StopOutcome string

const (
	// StopDone means its turn is over.
	StopDone StopOutcome = "stopped"
	// StopNotWorking means no turn ran, so no key was pressed.
	StopNotWorking StopOutcome = "not-working"
	// StopUnconfirmed means the key was pressed, but the turn was not seen to end.
	StopUnconfirmed StopOutcome = "unconfirmed"
	// StopRefused means that no key was pressed, for the given reason.
	StopRefused StopOutcome = "refused"
)

type StopResult struct {
	Outcome StopOutcome
	Reason  store.MessageRefusal // "" unless refused
	// Returned are the messages that waited for the agent, and the last one when it had not begun
	// that.
	Returned
	// Line is the shell line that waited, and that does not run now, whatever came of the rest.
	Line *WaitingLine
}

// How long to wait for the end of a stopped turn, and how often to look.
var (
	stopWait = 8 * time.Second
	stopPoll = 100 * time.Millisecond
	// lineBack is how long after the Escape a line in the message box is taken for the stopped one.
	// Claude puts that there at once. What comes later was typed by the user.
	lineBack = time.Second
	// deliveryWait is how long Stop waits for a message that is on its way to the agent.
	deliveryWait = 5 * time.Second
)

// How long to delete lines of the input box, and how many presses may do nothing before that
// is given up.
var clearWait = 20 * time.Second

const idlePresses = 5

// returnWait is how long an agent may take to put a message back.
const returnWait = time.Second

// StopAgent presses Escape once, and only while a turn runs and an empty input box is on screen:
// without a turn a second Escape rewinds the conversation or deletes a draft, and in a dialog,
// which can look like a box with text, one is an answer. A background command or agent goes on.
// What the agent has queued comes back first, since it could start on that. known is what the
// page sent. Unless kept says that what comes back can be stored, it stops only an agent that has
// nothing queued. A shell line that waits is dropped in any case.
func (s *Supervisor) StopAgent(ctx context.Context, id string, known []UserMessage, kept bool) (StopResult, error) {
	// Someone who hangs up must not leave it half done.
	ctx = context.WithoutCancel(ctx)
	// First: a line that waits for the agent would run as soon as that has stopped.
	line, err := s.dropLine(id, "")
	if err != nil {
		log.Printf("stop: session=%s: shell line: %v", id, err)
	}
	result, err := s.stopTurn(ctx, id, known, kept)
	if err != nil && line != nil { // its text is in this answer alone
		log.Printf("stop: session=%s: %v", id, err)
		result, err = stopRefused(store.RefusedUnchecked), nil
	}
	result.Line = line
	return result, err
}

func (s *Supervisor) stopTurn(ctx context.Context, id string, known []UserMessage, kept bool) (StopResult, error) {
	sent, ok := s.awaitDelivery(ctx, id)
	if !ok {
		return stopRefused(store.RefusedBusy), nil
	}
	to, release, refusal, err := s.takeKeysAfter(ctx, id, sent)
	if err != nil || refusal != "" {
		return stopRefused(refusal), err
	}
	defer release()
	if no, err := s.cannotStop(ctx, to, false); err != nil || no.Outcome != "" {
		return no, err
	}
	if !kept {
		if queued, err := s.queueOf(ctx, to); err != nil || len(queued) > 0 {
			return stopRefused(store.RefusedUnkept), err
		}
	}
	back, err := s.stopQueued(ctx, to, known)
	if err != nil {
		return StopResult{}, err
	}
	// That takes a while, in which a dialog can open or the turn can end. What came back is
	// nowhere else, so it is returned in any case.
	no, err := s.cannotStop(ctx, to, back.Left)
	if err != nil {
		log.Printf("stop: session=%s: %v", id, err)
		no = StopResult{Outcome: StopUnconfirmed}
	}
	if no.Outcome != "" {
		// Codex gives back itself what cannot be read whole, but only with the Escape.
		back.Left = back.Left && !to.queue.StopReturns
		no.Returned = back
		return no, nil
	}
	over, err := turnsOver(to.talks)
	ran := err == nil && over && shellRules(to).ComesBack && !back.Left
	var line string
	if ran {
		if shown, err := s.input.View(ctx, to.pane); err == nil {
			line = harness.RunningLine(shown)
		}
	}
	if err := s.input.Press(ctx, to.pane, "Escape"); err != nil {
		log.Printf("stop: session=%s: %v", id, err)
		return StopResult{Outcome: StopUnconfirmed, Returned: back}, nil
	}
	cameBack, escaped := false, time.Now()
	for deadline := escaped.Add(stopWait); ; time.Sleep(stopPoll) {
		// The box was empty before the Escape, so this is the line that it stopped. With a subagent
		// the agent stays busy, and shell mode hides what else would tell.
		mayComeBack := ran && time.Since(escaped) < lineBack
		if cameBack = mayComeBack && s.lineCameBack(ctx, to, line); cameBack {
			break
		}
		busy, err := s.works(ctx, to)
		if err == nil && !busy && !mayComeBack {
			break
		}
		if time.Now().After(deadline) {
			if ran {
				shown, err := s.input.View(ctx, to.pane)
				back.Left = err == nil && harness.ReadComposer(shown) == harness.ComposerDraft
			}
			return StopResult{Outcome: StopUnconfirmed, Returned: back}, nil
		}
	}
	returned, left := s.takeBack(ctx, to)
	if returned != "" {
		back.Messages = append([]UserMessage{{Text: returned}}, back.Messages...)
	}
	back.Left = back.Left || left
	if cameBack {
		back.Left = !s.clearBox(ctx, to)
	} else if ran {
		shown, err := s.input.View(ctx, to.pane)
		back.Left = back.Left || err != nil || harness.ReadComposer(shown) != harness.ComposerEmpty
	}
	return StopResult{Outcome: StopDone, Returned: back}, nil
}

// cannotStop tells what is in the way of the Escape, with no outcome when nothing is. left says
// that what was queued can be in the message box by now.
func (s *Supervisor) cannotStop(ctx context.Context, to recipient, left bool) (StopResult, error) {
	if waits, err := s.asksAnything(to.talks, true); err != nil {
		return StopResult{}, err
	} else if waits {
		return stopRefused(store.RefusedQuestion), nil
	}
	busy, err := s.works(ctx, to)
	if err != nil {
		return StopResult{}, err
	}
	// Last, since the key follows it at once: in a dialog it would be an answer.
	shown, err := s.viewPrompt(ctx, to, true)
	if err != nil {
		return StopResult{}, err
	}
	switch box := harness.ReadComposer(shown); {
	case box == harness.ComposerElsewhere:
		return stopRefused(elsewhere(shown)), nil
	case box == harness.ComposerMissing:
		return stopRefused(store.RefusedBusy), nil
	case box == harness.ComposerDraft && !left:
		return stopRefused(store.RefusedDraft), nil
	case !busy:
		return StopResult{Outcome: StopNotWorking}, nil
	}
	return StopResult{}, nil
}

// takeKeys finds the session's agent for keys that a person presses. Until release nobody else
// types into the session, or ends or resumes it: a second request finds the work of the first
// one done, or is refused.
func (s *Supervisor) takeKeys(ctx context.Context, id string) (to recipient, release func(), refusal store.MessageRefusal, err error) {
	sent, ok := s.sending.tryAcquire(id)
	if !ok {
		return recipient{}, nil, store.RefusedBusy, nil
	}
	return s.takeKeysAfter(ctx, id, sent)
}

// awaitDelivery is for Stop: a message can still be on its way to the agent, which reads it already.
// It gets the session's place among the senders once that is done, and gives up after a while.
func (s *Supervisor) awaitDelivery(ctx context.Context, id string) (sent func(), ok bool) {
	ctx, cancel := context.WithTimeout(ctx, deliveryWait)
	defer cancel()
	sent, err := s.sending.acquire(ctx, id)
	return sent, err == nil
}

// takeKeysAfter is takeKeys for whoever has the session's place among the senders, which release
// gives back.
func (s *Supervisor) takeKeysAfter(ctx context.Context, id string, sent func()) (to recipient, release func(), refusal store.MessageRefusal, err error) {
	free, ok := s.holdRunAfter(id, sent)
	if !ok {
		return recipient{}, nil, store.RefusedBusy, nil
	}
	taken := false
	defer func() { // also after a panic
		if !taken {
			free()
		}
	}()
	if to, refusal, err = s.recipientOf(ctx, id); err != nil || refusal != "" {
		return recipient{}, nil, refusal, err
	}
	taken = true
	return to, free, "", nil
}

// holdKeys keeps everybody else from typing into the session, and from ending it, until release.
func (s *Supervisor) holdKeys(id string) (release func(), ok bool) {
	sent, ok := s.sending.tryAcquire(id)
	if !ok {
		return nil, false
	}
	return s.holdRunAfter(id, sent)
}

func (s *Supervisor) holdRunAfter(id string, sent func()) (release func(), ok bool) {
	run, ok := s.holdRun(id)
	if !ok {
		sent()
		return nil, false
	}
	return func() { run(); sent() }, true
}

// runWait is how long to wait for a session that Reconcile looks at, which takes a moment.
var runWait = time.Second

// holdRun is for whoever types into a session. It gives up on one that is being started or stopped.
func (s *Supervisor) holdRun(id string) (release func(), ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), runWait)
	defer cancel()
	release, err := s.runs.acquire(ctx, id)
	return release, err == nil
}

func stopRefused(why store.MessageRefusal) StopResult {
	return StopResult{Outcome: StopRefused, Reason: why}
}

// turnsOver reports that the agent works in none of its conversations.
func turnsOver(talks []conversation) (bool, error) {
	_, over, err := allEnded(talks, turnOver)
	return over || len(talks) == 0, err
}

// takeBack empties the input box when it holds the last message again, and returns that. An
// agent stopped before its first word puts it there, where it would stand in the way of the
// next one. It returns "" when nothing came back, or when it is not sure of that. A message of
// another session stays there and is not returned as the user's. left reports that text is still
// in the box.
func (s *Supervisor) takeBack(ctx context.Context, to recipient) (returned string, left bool) {
	last := lastUnread(to.talks)
	if last == "" {
		return "", false
	}
	for deadline := time.Now().Add(returnWait); ; time.Sleep(stopPoll) {
		shown, err := s.input.View(ctx, to.pane)
		if err == nil && harness.GivenBack(shown, last, 0) {
			break
		}
		if err != nil || time.Now().After(deadline) {
			return "", false
		}
	}
	if isLetter(last) {
		return "", true
	}
	return last, !s.clearBox(ctx, to)
}

// clearBox deletes the text in the input box, on both sides of the cursor, and leaves its shell
// mode. It reports that the box is empty and takes a message.
func (s *Supervisor) clearBox(ctx context.Context, to recipient) bool {
	var before harness.Screen
	for deadline, idle := time.Now().Add(clearWait), 0; idle < idlePresses && time.Now().Before(deadline); {
		for _, key := range []string{"C-u", "C-k"} {
			if err := s.input.Press(ctx, to.pane, key); err != nil {
				log.Printf("clear input box: session=%s: %v", to.row.ID, err)
				return false
			}
		}
		time.Sleep(stopPoll)
		shown, err := s.input.View(ctx, to.pane)
		if err == nil && harness.ReadComposer(shown) == harness.ComposerEmpty {
			return true
		}
		if text, _ := harness.BoxText(shown); err == nil && harness.InShellMode(shown) && harness.Bare(text) == "" {
			if err := s.input.Press(ctx, to.pane, "BSpace"); err != nil { // leaves shell mode
				log.Printf("clear input box: session=%s: %v", to.row.ID, err)
				return false
			}
		}
		if err != nil || shown == before {
			idle++
		} else {
			before, idle = shown, 0
		}
	}
	return false
}

// lastUnread is the last message to the agent when nothing followed it, not even a note that it
// was interrupted. One with photos is left out: its text alone is not the message.
func lastUnread(talks []conversation) string {
	if len(talks) != 1 {
		return ""
	}
	if _, over, err := harness.TurnOver(talks[0].path); err != nil || over {
		return ""
	}
	input, err := harness.InputAfter(talks[0].path, 0)
	if err != nil || len(input) == 0 {
		return ""
	}
	last := strings.TrimSpace(input[len(input)-1].Text)
	if startsWithPhoto(last) {
		return ""
	}
	return last
}

func startsWithPhoto(text string) bool {
	_, ok := harness.WithoutPhotos(harness.Bare(text), 1)
	return ok
}
