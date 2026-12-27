package watcher

import (
	"time"

	"github.com/engeloded/helmyard/internal/harness"
)

var (
	// dialogRecheck is how long a message box must stay in sight: between two dialogs it can
	// show for a moment.
	dialogRecheck = 250 * time.Millisecond
	// dialogDrawn is how long a dialog can take to show after its marker is written.
	dialogDrawn = 10 * time.Second
)

// dialogSight is what the screen has told about the last dialog of a conversation.
type dialogSight struct {
	marked time.Time
	seen   bool
	// gone stays: what takes the screen later is something else.
	gone bool
}

// dialogGone reports that the dialog of the wait has left the agent's screen. The answer to one
// can leave no trace in the conversation: that to a subagent's shows only in the subagent's own.
func (w *Watcher) dialogGone(ask Ask, marked, now time.Time) bool {
	if w.cfg.Screen == nil {
		return false
	}
	sight := w.dialogs[ask.Conversation]
	if !sight.marked.Equal(marked) {
		sight = dialogSight{marked: marked}
	}
	if !sight.gone {
		switch w.cfg.Screen(ask.SessionID, ask.Conversation) {
		case harness.HeldTaken:
			sight.seen = true
		case harness.HeldMessageBox:
			if sight.seen || !now.Before(marked.Add(dialogDrawn)) {
				time.Sleep(dialogRecheck)
				sight.gone = w.cfg.Screen(ask.SessionID, ask.Conversation) == harness.HeldMessageBox
			}
		}
	}
	w.seen[ask.Conversation] = sight
	return sight.gone
}
