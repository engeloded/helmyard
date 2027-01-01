package recovery

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// A move of the install closes the terminals without a reboot. Its ledger says so, and the sessions
// come back as after one, in the same boot.
func TestAMovedInstallReopensItsSessions(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("open", func(row *store.Session) { row.TmuxSession = "earlier-1" })
	h.add("stopped", nil)
	h.kill("stopped")
	h.check(h.store.Moved(ctx, time.Now(), "earlier-", "today-"))
	h.up = map[string]string{}

	r := h.daemon()
	h.check(r.Note(ctx))
	h.check(r.Run(ctx))

	h.want(map[string]store.RecoveryState{"open": "back"})
	row, err := h.store.GetSession("open")
	h.check(err)
	if row.TmuxSession != "today-1" || row.ConversationID != "c-open" {
		t.Errorf("%q %q", row.TmuxSession, row.ConversationID)
	}
	// The next start of the daemon is an ordinary one.
	h.check(h.daemon().Note(ctx))
	h.want(map[string]store.RecoveryState{"open": "back"})
}
