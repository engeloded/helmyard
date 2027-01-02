package supervisor

import (
	"context"
	"errors"
	"log"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// In a low window, such as that of a phone with its keyboard open, Claude leaves out choices of its plan
// and Codex the plan above them, and a window that somebody has open keeps the size of their terminal.
// A plan has to be there in Chat with all its choices all the same. So Chat borrows a few rows: once to
// read a plan, and once more to answer it. See tmux.BorrowRows.

// planFooter is the last that is in sight of Claude's plan.
var planFooter = regexp.MustCompile(`^\s*ctrl\+g to edit in `)

// borrowAgain is how long a plan that could not be read is left alone.
const borrowAgain = 10 * time.Second

// borrowTries is how often a plan is looked for in a row, as a busy host can draw too late.
const borrowTries = 3

// borrowWait is how long the agent has to draw the plan in it.
var borrowWait, borrowPoll = time.Second, 15 * time.Millisecond

// borrowedPlan is what was read of a plan in borrowed room. Without choices it could not be read.
type borrowedPlan struct {
	plan    string
	pane    int
	choices []PlanChoice
	at      time.Time
	tries   int // without choices
}

// fullPlan reports that the screen has the dialog about the plan with all of its choices.
func fullPlan(v harness.Screen, plan chat.Proposal) bool {
	p, ok := readPlanPage(v)
	return ok && !p.clipped && p.shows(plan.Text, plan.File)
}

// choicesWithRoom are the choices of the plan, whose dialog has no room on the screen that is shown,
// nil when they cannot be read. matches says that the screen has at least the plan.
func (s *Supervisor) choicesWithRoom(ctx context.Context, id string, to recipient, shown harness.Screen, file chat.File, plan chat.Proposal, matches bool) []PlanChoice {
	if !matches && (isAnswered(file, plan) || isAnotherPlan(shown, plan) || !asksPlan(to, shown) && !saysItAsks(to)) {
		return nil
	}
	tries := 0
	if last, ok := s.plansRead.Load(id); ok {
		if b := last.(borrowedPlan); b.plan == plan.ID && b.pane == to.pane.PID {
			if b.choices != nil {
				return b.choices
			}
			if time.Since(b.at) < borrowAgain {
				if tries = b.tries; tries >= borrowTries {
					return nil
				}
			}
		}
	}
	if shown.Roomy || shown.Scrolled || !matches && boxShown(shown) || matches && isAnswered(file, plan) {
		return nil
	}
	// First, since whoever stops the agent or writes to it would find it busy at each look.
	if can, err := s.input.CanBorrowRows(ctx, to.pane); err != nil || !can {
		return nil // the next look comes soon
	}
	release, ok := s.holdKeys(id)
	if !ok {
		return nil // the next look comes soon
	}
	defer release()
	full, giveBack, err := s.borrowRoom(ctx, id, to, shown, plan)
	if giveBack == nil {
		if err != nil && !errors.Is(err, tmux.ErrInUse) {
			log.Printf("the plan of session %s has no room: %v", id, err)
		}
		return nil // the next look comes soon
	}
	giveBack()
	if err != nil || ctx.Err() != nil {
		return nil // a look that was broken off says nothing about the plan
	}
	read := borrowedPlan{plan: plan.ID, pane: to.pane.PID, at: time.Now(), tries: tries + 1}
	if fullPlan(full, plan) {
		page, _ := readPlanPage(full)
		read.choices = page.offers()
	}
	s.plansRead.Store(id, read)
	return read.choices
}

// planOutOfSight reports that the agent asks about its plan in a window that is too low to show even
// that. The agent itself says that it asks something: without that nobody's window is touched.
func (s *Supervisor) planOutOfSight(ctx context.Context, id string, to recipient, shown harness.Screen) bool {
	if len(to.talks) == 0 || shown.Roomy || shown.Cramped || shown.Scrolled || boxShown(shown) {
		return false
	}
	if !saysItAsks(to) {
		return false
	}
	file, err := s.Conversation(ctx, id)
	if err != nil {
		return false
	}
	plan, err := chat.Proposed(file)
	return err == nil && plan.ID != "" && s.choicesWithRoom(ctx, id, to, shown, file, plan, false) != nil
}

// saysItAsks reports that Claude says of itself that it waits for the answer to a request.
func saysItAsks(to recipient) bool {
	hold, err := toldHold(nil, to.talks)
	return err == nil && hold == HoldRequest
}

// asksPlan reports that the agent's dialog about a plan is on the screen, however much of it.
func asksPlan(to recipient, shown harness.Screen) bool {
	rows, no := to.dialogIn(shown)
	return no == "" && slices.ContainsFunc(dialogPart(rows), planAsked.MatchString)
}

// isAnotherPlan reports that a screen that does not match the plan has another one: Claude's names its
// file, and Codex's has words that are not in the plan. The last few rows of the plan itself have none.
func isAnotherPlan(shown harness.Screen, plan chat.Proposal) bool {
	p, ok := readPlanPage(shown)
	return ok && (p.file != "" || p.codex && !p.wordsAreIn(plan.Text))
}

// isAnswered reports that the conversation has the user's answer to the plan. What is left of the dialog
// on the screen is none to give room to.
func isAnswered(file chat.File, plan chat.Proposal) bool {
	answer, err := chat.AnswerTo(file, plan)
	return err == nil && answer == chat.PlanAnswered
}

// borrowRoom has the agent draw all of the plan's dialog, for whoever holds the keys of the session,
// and returns the screen then. giveBack can be called again. It is nil when nothing was borrowed.
func (s *Supervisor) borrowRoom(ctx context.Context, id string, to recipient, shown harness.Screen, plan chat.Proposal) (harness.Screen, func(), error) {
	back, err := s.input.BorrowRows(ctx, to.pane)
	if err != nil || back == nil {
		return shown, nil, err
	}
	giveBack := sync.OnceFunc(func() {
		if err := back(); err != nil {
			log.Printf("tmux takes the rows of session %s back by itself: %v", id, err)
		}
	})
	returned := false
	defer func() { // after a panic nobody else would
		if !returned {
			giveBack()
		}
	}()
	before := ""
	deadline := time.Now().Add(borrowWait)
	// A busy host can stand still until the deadline, so the clock alone does not end it before a second look.
	for looks := 0; looks < 2 || time.Now().Before(deadline); looks++ {
		if looks > 0 {
			time.Sleep(borrowPoll)
		}
		v, err := s.input.View(ctx, to.pane)
		if err != nil {
			returned = true
			return shown, giveBack, err
		}
		// Twice the same, so that it is no half of a drawing.
		if v.Styled == before && fullPlan(v, plan) {
			returned = true
			return v, giveBack, nil
		}
		before = v.Styled
	}
	returned = true
	return shown, giveBack, nil
}
