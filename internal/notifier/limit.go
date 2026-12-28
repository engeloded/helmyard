package notifier

import (
	"maps"
	"strconv"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/overview"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/watcher"
)

// Limited is what an alert says of a session that a usage or rate limit stopped. No hook tells of it.
const Limited marker.Kind = "limit"

// rateSettle is how long a rate limit has to last before anyone is told. Many are over in a moment.
const rateSettle = 5 * time.Minute

// LimitLasts reports whether the limit is worth telling of now.
func LimitLasts(limit harness.Limit, now time.Time) bool {
	return !limit.Rate || now.Sub(limit.Since) >= rateSettle
}

// LimitKey tells one pause of a session from the next. The same limit, hit again by a try before
// its reset, is the same pause.
func LimitKey(sessionID string, limit harness.Limit) string {
	at := limit.Since
	if limit.Until != nil {
		at = *limit.Until
	}
	return sessionID + "|" + string(Limited) + "|" + strconv.FormatInt(at.Unix(), 10)
}

// paused is the alert of a pause. For a helper it says nothing new when its parent has the same.
func paused(row store.Session, limit harness.Limit, snap watcher.Snapshot, rows map[string]store.Session) item {
	name := overview.Name(row)
	title, message := name+" is paused", "Paused by a usage limit"
	switch {
	case limit.Rate:
		title, message = name+" has stopped", "Stopped by a rate limit"
	case limit.Window == harness.LimitFiveHour:
		message = "Paused by its 5-hour usage limit"
	case limit.Window == harness.LimitWeekly:
		message = "Paused by its weekly usage limit"
	}
	if limit.Until != nil {
		message += " until " + clock(limit.Until.Local(), snap.At.Local())
	}
	_, parentToo := snap.Paused[row.ParentSessionID]
	return item{alerts: !parentToo && LimitLasts(limit, snap.At), event: Event{
		Key: LimitKey(row.ID, limit), Title: title, Name: name, Message: message, Cwd: row.Cwd,
		LedgerID: row.ID, SessionID: row.ConversationID, TicketKey: row.TicketKey, Asks: Limited,
	}}
}

// clock names the zone, since the reader's can be another than this machine's.
func clock(t, now time.Time) string {
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04 MST")
	}
	return t.Format("Mon 2 Jan 15:04 MST")
}

// Paused are the sessions that a usage or rate limit stopped, as of the last snapshot.
func (n *Notifier) Paused() map[string]harness.Limit {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.paused)
}
