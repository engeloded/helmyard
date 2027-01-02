package supervisor

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// awaitReceipt looks for the message in the agent's conversation. A command the user sent may
// start no turn there, but it leaves the input box: that is empty again, or a menu is in its
// place. A command that stays in the box has an uncertain outcome unless the agent refused it.
func (s *Supervisor) awaitReceipt(ctx context.Context, to recipient, e errand, submitKeyPressed bool) delivery {
	command := submitKeyPressed && e.byUser && harness.IsCommand(e.text)
	boxSeen, taken := time.Now(), false
	for deadline := time.Now().Add(turnStartWait); ; time.Sleep(turnStartPoll) {
		talks := s.withNewTalks(to)
		// Where an equal message was on its way and our key was not pressed, a line is not ours to claim.
		if (submitKeyPressed || !to.twin) && received(talks, e.text, len(e.photos)) {
			return delivery{outcome: store.MessageDelivered}
		}
		if submitKeyPressed && e.byUser && s.keeps(ctx, to, e) {
			return delivery{outcome: store.MessageDelivered, queued: true}
		}
		if command {
			shown, err := s.input.View(ctx, to.pane)
			switch box := commandComposer(to.row.Harness, shown, err); {
			case unknownCommand(talks):
				return refused(store.RefusedCommand)
			case err == nil && harness.NewInputError(to.row.Harness, to.beforeInput, shown) != "":
				detail, _ := s.inputFailure(ctx, to)
				return delivery{outcome: store.MessageUnconfirmed, detail: detail}
			case s.agentLeft(ctx, to): // as after /exit
				return delivery{outcome: store.MessageDelivered}
			case box == harness.ComposerDraft || box == harness.ComposerElsewhere:
				boxSeen, taken = time.Now(), false
			// A repeated error can replace an older copy without changing the visible count.
			case box == harness.ComposerEmpty && harness.HasInputError(to.row.Harness, shown):
				return delivery{outcome: store.MessageUnconfirmed}
			case box == harness.ComposerEmpty && taken: // seen twice, since the agent writes that down later
				return delivery{outcome: store.MessageDelivered}
			case box == harness.ComposerEmpty:
				taken = true
			case time.Since(boxSeen) >= menuSettle:
				s.rememberMenu(to, writtenSoFar(talks), shown)
				return delivery{outcome: store.MessageDelivered, menu: true}
			}
		}
		if time.Now().After(deadline) {
			result := delivery{outcome: store.MessageUnconfirmed, saw: s.boxNow(ctx, to)}
			if e.byUser {
				result.detail, _ = s.inputFailure(ctx, to)
			}
			return result
		}
	}
}

// boxNow names what the message box holds, for the log of a message that was not seen to arrive.
func (s *Supervisor) boxNow(ctx context.Context, to recipient) string {
	shown, err := s.input.View(ctx, to.pane)
	if err != nil {
		return "unreadable"
	}
	return map[harness.ComposerState]string{
		harness.ComposerMissing: "missing", harness.ComposerDraft: "draft",
		harness.ComposerEmpty: "empty", harness.ComposerElsewhere: "elsewhere",
	}[harness.ReadComposer(shown)]
}

// commandComposer distinguishes a menu from a composer that cannot be read.
// A cut-off draft can look like a missing composer after the terminal gets smaller.
func commandComposer(kind store.Harness, shown harness.Screen, err error) harness.ComposerState {
	if err != nil || shown.Scrolled {
		return harness.ComposerElsewhere
	}
	box := harness.ReadComposer(shown)
	if kind == store.HarnessClaude && box == harness.ComposerMissing && harness.BoxCut(shown) {
		return harness.ComposerDraft
	}
	return box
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
		return slices.Clone(to.talks) // a caller may mark them
	}
	began := slices.DeleteFunc(now, func(c conversation) bool {
		return slices.ContainsFunc(to.talks, func(known conversation) bool { return known.path == c.path })
	})
	for i := range began {
		began[i].since = to.inputSince.Truncate(time.Millisecond) // as precise as transcripts are
	}
	return append(slices.Clone(to.talks), began...)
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
