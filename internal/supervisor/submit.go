package supervisor

import (
	"context"
	"errors"
	"fmt"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// submit types the text and sends it, or queues it with an agent that works.
func (s *Supervisor) submit(ctx context.Context, to recipient, e errand) error {
	room := s.roomForBox(to)
	defer room.close()
	return s.submitIn(ctx, room, to, e)
}

func (s *Supervisor) submitIn(ctx context.Context, room *boxRoom, to recipient, e errand) error {
	held := "" // what the last look had against the key. It never holds the text.
	err := s.input.Submit(ctx, to.pane, e.photos, e.text, room.whole(ctx, func() string {
		held = ""
		if !s.unchanged(to, e) {
			held = "the agent asks something, or has begun something else"
			return ""
		}
		if ok, err := s.planWaits(to, e); err != nil || !ok {
			held = "the plan does not wait any more"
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
		switch {
		case err != nil:
			held = "the screen could not be read"
		case harness.BoxLabel(shown) != to.boxLabel:
			held = "another message box is shown"
		case !harness.ComposerHolds(shown, e.text, len(e.photos)):
			held = "the message box does not hold what was typed, and only that"
		case e.settingsMenu && !harness.ComposerListsCommand(shown, e.text):
			held = "the agent's list of commands does not have " + e.text + " highlighted beside the message box"
		default:
			return key
		}
		return ""
	}))
	if held != "" && errors.Is(err, tmux.ErrNotSubmitted) {
		return fmt.Errorf("%w: %s", err, held)
	}
	return err
}
