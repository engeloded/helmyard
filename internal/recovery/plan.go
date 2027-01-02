package recovery

import (
	"cmp"
	"log"

	"github.com/engeloded/sessionbay/internal/store"
)

const (
	reasonAsk      = "it is set to ask first"
	reasonNoParent = "the session that started it did not come back"
)

// plan decides what happens to each session that a reboot closed.
//
//   - A session's own setting always counts, also for a helper: someone chose it for just this
//     session. A default, of an action or the general one, does not make a helper independent.
//   - Every other helper follows the session that started it. That can be a helper too, so the
//     first one above that stands alone decides for all below it.
//   - "Comes back" means that recovery reopens it now. A parent that was deleted, stopped or
//     had crashed before, or that is set to ask or off, does not, so its helpers are listed.
//   - off means closed for a helper too: it is not even listed.
//   - Sessions that started each other in a circle have none above them. The oldest stands
//     alone, since it cannot have been started by a younger one.
func (r *Recovery) plan(closed []store.ClosedSession) []store.BootRecovery {
	byID := make(map[string]store.ClosedSession, len(closed))
	for _, one := range closed {
		byID[one.ID] = one
	}
	follows := r.followed(closed)
	out := make([]store.BootRecovery, 0, len(closed))
	for _, one := range closed {
		item := store.BootRecovery{SessionID: one.ID, RunID: one.RunID, Setting: r.setting(one.Session), State: store.RecoveryWaiting}
		parent, isHelper := follows[one.ID]
		_, parentClosed := byID[parent]
		switch {
		case item.Setting == store.RecoveryOff:
			item.State = store.RecoveryClosed
		case isHelper && !parentClosed:
			item.State, item.Reason = store.RecoveryListed, reasonNoParent
		case isHelper:
			item.Follows = parent
		case item.Setting == store.RecoveryAsk:
			item.State, item.Reason = store.RecoveryListed, reasonAsk
		}
		out = append(out, item)
	}
	return out
}

func (r *Recovery) setting(row store.Session) store.Recovery {
	byAction := store.Recovery("")
	if row.Action != "" {
		byAction = r.cfg.ActionDefault(row.Action)
	}
	if !byAction.Valid() {
		log.Printf("recovery: action %q has the unknown setting %q", row.Action, byAction)
		byAction = ""
	}
	return cmp.Or(row.Recovery, byAction, r.cfg.Default)
}

// followed maps each session that does not stand alone to the one it follows.
func (r *Recovery) followed(closed []store.ClosedSession) map[string]string {
	out := map[string]string{}
	if r.cfg.Helpers == HelpersResume {
		return out
	}
	byID := make(map[string]store.ClosedSession, len(closed))
	for _, one := range closed {
		byID[one.ID] = one
		if one.ParentSessionID != "" && one.Recovery == "" {
			out[one.ID] = one.ParentSessionID
		}
	}
	for _, one := range closed {
		if oldest, ok := oldestInCircle(one.ID, out, byID); ok {
			delete(out, oldest)
		}
	}
	return out
}

// oldestInCircle looks for a circle that the session is part of.
func oldestInCircle(id string, follows map[string]string, byID map[string]store.ClosedSession) (oldest string, ok bool) {
	oldest = id
	at := id
	for range len(byID) {
		next, isHelper := follows[at]
		if !isHelper {
			return "", false
		}
		if at = next; at == id {
			return oldest, true
		}
		if older(byID[at].Session, byID[oldest].Session) {
			oldest = at
		}
	}
	return "", false // it leads into a circle that it is no part of
}

func older(a, b store.Session) bool {
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID)) < 0
}
