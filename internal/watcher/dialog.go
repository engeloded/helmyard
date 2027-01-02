package watcher

import (
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

// permissionSettle gives Codex a moment to resolve a PermissionRequest. Its hook runs
// before Codex chooses whether to show a prompt or review the request automatically.
const permissionSettle = 3 * time.Second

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
	shown  harness.Held
	// boxSince is since when the message box is there in its place, zero while it is not.
	boxSince time.Time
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
		sight.shown = w.cfg.Screen(ask.SessionID, ask.Conversation)
		sight.seen = sight.seen || sight.shown == harness.HeldTaken
		switch {
		case sight.shown != harness.HeldMessageBox || !sight.seen && now.Before(marked.Add(dialogDrawn)):
			sight.boxSince = time.Time{}
		case sight.boxSince.IsZero():
			sight.boxSince = now
		}
		if !sight.boxSince.IsZero() {
			left := dialogRecheck - now.Sub(sight.boxSince)
			if sight.gone = left <= 0; !sight.gone {
				w.lookAgainIn(left)
			}
		}
	}
	w.seen[ask.Conversation] = sight
	return sight.gone
}

// permissionPending holds an unconfirmed Codex request while its hook settles. A readable
// message box without a previously seen dialog means there is still nothing to answer,
// even if the command has yet to finish. An unreadable screen falls back to the marker
// after the grace period so a real prompt out of sight can still reach the user.
func (w *Watcher) permissionPending(m marker.Marker, now time.Time) bool {
	sight := w.seen[m.Conversation]
	settling := now.Before(m.WrittenAt.Add(permissionSettle))
	if !sight.seen && settling {
		w.lookAgainIn(dialogRecheck) // the screen tells it, and nothing tells when that changes
	}
	return !sight.seen && (settling || sight.shown == harness.HeldMessageBox)
}
