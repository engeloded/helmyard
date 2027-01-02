package daemon

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestUnconfirmedCodexPermissionHoldsDelivery(t *testing.T) {
	now := time.Now()
	var a asked
	a.set(watcher.Snapshot{At: now, PendingDialogs: map[string]bool{"codex-conversation": true}})
	if waiting, err := a.waits("codex-conversation", now); err != nil || !waiting {
		t.Fatalf("pending permission: waiting = %t, error = %v", waiting, err)
	}
	if waiting, err := a.waits("another-conversation", now); err != nil || waiting {
		t.Fatalf("another conversation: waiting = %t, error = %v", waiting, err)
	}
	a.set(watcher.Snapshot{At: now.Add(time.Second)})
	if waiting, err := a.waits("codex-conversation", now); err != nil || waiting {
		t.Fatalf("after resolution: waiting = %t, error = %v", waiting, err)
	}
}
