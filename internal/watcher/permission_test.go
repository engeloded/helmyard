package watcher

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestCodexPermissionAppearance(t *testing.T) {
	const (
		head   = `{"type":"session_meta","payload":{"source":"cli"}}`
		output = `{"type":"response_item","payload":{"type":"function_call_output"}}`
	)
	for _, tc := range []struct {
		name    string
		harness store.Harness
		screen  harness.Held
		first   int
		later   int
		result  bool
	}{
		{"automatic review finishes quickly", store.HarnessCodex, harness.HeldUnknown, 0, 0, true},
		{"automatic review with a longer command", store.HarnessCodex, harness.HeldMessageBox, 0, 0, false},
		{"interactive Codex dialog", store.HarnessCodex, harness.HeldTaken, 1, 1, false},
		{"unreadable Codex screen", store.HarnessCodex, harness.HeldUnknown, 0, 1, false},
		{"Claude dialog", store.HarnessClaude, harness.HeldUnknown, 1, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			at := t0
			r.w.cfg.Now = func() time.Time { return at }
			r.w.cfg.Screen = func(string, string) harness.Held { return tc.screen }
			path := r.file("t.jsonl", head)
			r.mark(marker.Marker{Harness: tc.harness, Asks: marker.Dialog, SessionID: "row", Transcript: path, Size: int64(len(head) + 1)})
			first := r.w.Refresh(r.sessions)
			if got := first.PendingDialogs["conv"]; got != (tc.first == 0) {
				t.Errorf("unconfirmed delivery guard: %t, want %t", got, tc.first == 0)
			}
			if got := len(first.Asks); got != tc.first {
				t.Fatalf("immediately: %d visible waits, want %d", got, tc.first)
			}
			if tc.result {
				r.file("t.jsonl", head, output)
			}
			at = at.Add(4 * time.Second)
			if got := len(r.w.Refresh(r.sessions).Asks); got != tc.later {
				t.Errorf("after the grace: %d visible waits, want %d", got, tc.later)
			}
		})
	}
}
