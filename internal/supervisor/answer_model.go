package supervisor

import (
	"context"
	"log"
	"slices"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// askedChoice is a choice that the agent asks about, with its question still on the screen.
type askedChoice struct {
	menu     modelMenu
	question harness.ModelQuestion
	// taken is the effort that the menu had for it, "" when it did not tell.
	taken string
}

// AskedModel is a question of the agent about a choice, as Chat shows it.
type AskedModel struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	harness.ModelQuestion
}

// isOnScreen reports that the rows have the very question that was asked.
func (a *askedChoice) isOnScreen(rows []string) bool {
	question := a.menu.models.Asked(rows)
	return question != nil && question.Title == a.question.Title && slices.Equal(question.Text, a.question.Text)
}

// askedOnScreen is the choice that the agent asks about, nil when its screen does not have that.
func (s *Supervisor) askedOnScreen(id string, to recipient, shown harness.Screen) *AskedModel {
	kept, ok := s.asked.Load(id)
	if !ok {
		return nil
	}
	asked := kept.(*askedChoice)
	switch {
	case to.runID != asked.menu.to.runID || boxShown(shown):
		// It was answered in Terminal, or the agent that asked has ended.
		s.asked.CompareAndDelete(id, kept)
	case elsewhere(shown) == "" && asked.isOnScreen(shown.Rows()):
		want := asked.menu.want
		return &AskedModel{Model: want.Model.ID, Effort: want.Effort, ModelQuestion: asked.question}
	}
	return nil
}

// AnswerModelQuestion answers what the agent asked about the choice of this model and effort, as
// the user did: yes makes the choice, no leaves the menu. It presses nothing unless that very
// question is on the screen, since someone can have answered it in Terminal meanwhile.
func (s *Supervisor) AnswerModelQuestion(ctx context.Context, id, modelID, effort string, yes bool) (ModelResult, error) {
	// Someone who hangs up must not leave it halfway.
	ctx = context.WithoutCancel(ctx)
	release, ok := s.holdKeys(id)
	if !ok {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}, nil
	}
	defer release()
	gone := ModelResult{Outcome: ModelGone}
	unchecked := ModelResult{Outcome: ModelRefused, Reason: store.RefusedUnchecked}
	kept, ok := s.asked.Load(id)
	if !ok {
		return gone, nil
	}
	asked := kept.(*askedChoice)
	menu := asked.menu
	if menu.want.Model.ID != modelID || menu.want.Effort != effort {
		return gone, nil
	}
	to, refusal, err := s.recipientOf(ctx, id)
	if err != nil || refusal != "" {
		log.Printf("choose model: session=%s: the answer was not given: %s %v", id, refusal, err)
		return unchecked, nil
	}
	if to.runID != menu.to.runID {
		s.asked.Delete(id)
		return gone, nil
	}
	s.choosing.Store(id, true)
	s.said.forget(id)
	defer s.choosing.Delete(id)
	// Someone can have scrolled up in Terminal, where keys do not reach the agent.
	if _, err := s.viewPrompt(ctx, menu.to, true); err != nil {
		return unchecked, nil
	}
	// A screen that is half drawn proves neither that the question is there nor that it is gone.
	at, ok := menu.settled(ctx, "-")
	switch {
	case !ok:
		return unchecked, nil
	case at.place != placeMenu || !asked.isOnScreen(at.rows):
		s.asked.Delete(id)
		return gone, nil
	}
	if !yes {
		if _, closed := menu.close(ctx); !closed {
			return ModelResult{Outcome: ModelOpen}, nil
		}
		s.asked.Delete(id)
		return ModelResult{Outcome: ModelKept}, nil
	}
	menu.want.Confirmed = true
	key, _ := menu.models.NextKey(at.rows, menu.want)
	if key == "" {
		return unchecked, nil
	}
	s.asked.Delete(id)
	if err := s.input.Press(ctx, menu.to.pane, key); err != nil {
		log.Printf("choose model: session=%s: %v", id, err)
		return ModelResult{Outcome: ModelOpen}, nil
	}
	outcome, _, _ := menu.walkFrom(ctx, at.part, true)
	return s.choiceMade(ctx, menu.to.row, menu.want, outcome, asked.taken), nil
}
