package supervisor

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Claude's message box takes up less than half of its window. Of a text that is higher it shows only the
// end, and nobody presses Enter on a text of which a part is missing. So the window is made higher until
// the text is sent: by GiveRoom when no terminal has it open, else by LendRows.

// boxRoom is the room that a message box gets for its text, if it needs any. It belongs to whoever holds
// the keys of the session.
type boxRoom struct {
	s    *Supervisor
	to   recipient
	loan *tmux.RowLoan
}

func (s *Supervisor) roomForBox(to recipient) *boxRoom { return &boxRoom{s: s, to: to} }

// whole is ready for a text of any height. When that finds no key to press because the box is cut off, it
// is asked once more after the box has got room: all that it checks can have changed meanwhile.
func (r *boxRoom) whole(ctx context.Context, ready func() string) func() string {
	return func() string {
		if key := ready(); key != "" {
			return key
		}
		if shown, err := r.s.input.View(ctx, r.to.pane); err != nil || !harness.BoxCut(shown) || !r.grow(ctx) {
			return ""
		}
		return ready()
	}
}

// grow makes the window higher and waits until the agent has drawn its screen anew. It is false when the
// window stays as it is, also while somebody types in its terminal.
func (r *boxRoom) grow(ctx context.Context) bool {
	id := r.to.row.ID
	if r.loan != nil { // a terminal has taken the rows away
		resized, err := r.loan.Keep()
		if err != nil {
			log.Printf("the room for a message to session %s cannot be kept: %v", id, err)
		}
		if resized {
			time.Sleep(roomDrawn)
		}
		return resized
	}
	if r.s.resize(ctx, id, r.to.pane) {
		r.s.awaitDrawn(id)
		return true
	}
	rows := func(int) int { return lentRows }
	loan, err := r.s.input.LendRows(ctx, r.to.pane, rows, rows)
	if err != nil && !errors.Is(err, tmux.ErrInUse) { // that one is over soon
		log.Printf("a message to session %s gets no room: %v", id, err)
	}
	if loan == nil {
		return false
	}
	r.loan = loan
	time.Sleep(roomDrawn)
	return true
}

// close gives the rows back.
func (r *boxRoom) close() {
	if r.loan == nil {
		return
	}
	if err := r.loan.GiveBack(); err != nil {
		log.Printf("tmux takes the rows of session %s back by itself: %v", r.to.row.ID, err)
	}
	r.loan = nil
}

// closeDrawn is close for whoever looks at the screen next: the agent draws it anew for the lower window.
func (r *boxRoom) closeDrawn() {
	if r.loan != nil {
		r.close()
		time.Sleep(roomDrawn)
	}
}
