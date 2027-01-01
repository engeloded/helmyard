package supervisor

import (
	"context"
	"log"
	"strings"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// boxRows is how high a window has to be for an empty message box to be in sight, whatever is above it.
const boxRows = 8

// pageHold tells what a page is that is neither the message box nor a dialog. No key may go to a
// plan, a request or a message box of which too little is in sight or known: Escape would say no.
func (s *Supervisor) pageHold(ctx context.Context, to recipient, page []string) Hold {
	wait, err := to.waitsFor()
	if err != nil {
		log.Printf("what session %s waits for: %v", to.row.ID, err)
		return HoldUnknown
	}
	if wait == harness.ClaudeWaitMenu {
		return HoldPage // the user opened it, so it is none of them
	}
	asks := wait == harness.ClaudeWaitRequest
	if asks {
		open, err := s.hasOpenPlan(ctx, to.row.ID)
		if err != nil {
			log.Printf("the plan of session %s: %v", to.row.ID, err)
		}
		if open {
			return HoldPlan
		}
	}
	switch {
	case len(page) < boxRows || len(page) < tmux.LowRows && boxCutBelow(page):
		return HoldLow
	case asks:
		return HoldRequest
	}
	return HoldPage
}

// waitsFor is what the agent says that it waits for.
func (to recipient) waitsFor() (harness.ClaudeWait, error) {
	for _, talk := range to.talks {
		p, err := talk.process()
		if err != nil {
			return harness.ClaudeWaitUnknown, err
		}
		if wait := p.Wait(); wait != harness.ClaudeWaitUnknown {
			return wait, nil
		}
	}
	return harness.ClaudeWaitUnknown, nil
}

func (s *Supervisor) hasOpenPlan(ctx context.Context, session string) (bool, error) {
	file, err := s.Conversation(ctx, session)
	if err != nil {
		return false, err
	}
	plan, err := chat.Proposed(file)
	if err != nil || plan.ID == "" {
		return false, err
	}
	answer, err := chat.AnswerTo(file, plan)
	return err == nil && answer == chat.PlanOpen, err
}

// boxCutBelow reports that a message box begins below the last rule, whose own lower one is missing.
func boxCutBelow(rows []string) bool {
	above := lastRule(rows, len(rows))
	return above >= 0 && above+1 < len(rows) && (harness.BoxMark.MatchString(rows[above+1]) || strings.HasPrefix(rows[above+1], harness.ShellMark))
}
