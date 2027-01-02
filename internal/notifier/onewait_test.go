package notifier

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// What Claude's hooks say of one thing at two moments, and what its status says of it, is one alert, also
// for a daemon that is started between them.
func TestTheLaterNoticeOfAWaitAlertsNobodyAgain(t *testing.T) {
	for name, c := range map[string]struct {
		process  harness.ClaudeProcess
		hook     map[string]any // at once, nil for none
		notice   map[string]any
		later    time.Duration
		settling time.Duration
	}{
		"the end of a turn": {harness.ClaudeProcess{PID: 1, Status: "idle"}, map[string]any{"hook_event_name": "Stop"},
			map[string]any{"hook_event_name": "Notification", "notification_type": "idle_prompt"}, time.Minute, settle},
		"a dialog": {harness.ClaudeProcess{PID: 1, Status: "waiting", WaitingFor: "permission prompt"}, nil,
			map[string]any{"hook_event_name": "Notification", "notification_type": "permission_prompt", "message": "Claude needs your permission"}, 6 * time.Second, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			dir := t.TempDir()
			transcript := filepath.Join(dir, "t.jsonl")
			if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c.process.StatusUpdatedAt = t0.UnixMilli()
			hook := func(payload map[string]any) {
				payload["session_id"], payload["transcript_path"] = "conv", transcript
				raw, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				opts := marker.Options{DataDir: dir, SessionID: "row", ConfigDir: dir, Now: func() time.Time { return r.now }}
				if err := marker.Report(store.HarnessClaude, raw, opts); err != nil {
					t.Fatal(err)
				}
			}
			var w *watcher.Watcher
			restart := func() {
				r.n = New(r.cfg)
				w = watcher.New(watcher.Config{Markers: marker.Dir(dir), Now: func() time.Time { return r.now },
					Process: func(string, string) harness.ClaudeProcess { return c.process }})
			}
			// look is one of the daemon, after that time.
			look := func(after time.Duration) []Wait {
				t.Helper()
				r.now = r.now.Add(after)
				snap := w.Refresh([]watcher.Session{{ID: "row", Conversation: "conv", RunStarted: t0.Add(-time.Hour)}})
				waits := r.see(0, snap.Asks...)
				if len(waits) != 1 {
					t.Fatalf("waits = %+v", waits)
				}
				return waits
			}
			restart()
			if c.hook != nil {
				hook(c.hook)
			}
			first := look(time.Second)[0]
			r.now = t0.Add(c.later)
			hook(c.notice)
			if got := look(time.Second)[0]; got.Key != first.Key || got.TurnKey != first.TurnKey || !got.Since.Equal(first.Since) {
				t.Errorf("after the notice: %+v, before %+v", got, first)
			}
			// The two minutes after a turn count from its end and not from the notice.
			r.now = t0.Add(c.settling + 2*time.Second)
			look(time.Second)
			r.want(1, "one wait")
			restart()
			look(time.Hour)
			r.want(1, "after a restart")
		})
	}
}

// Whether a dialog is about a plan can turn out after it was told.
func TestARequestThatTurnsOutToBeAPlanIsOneWait(t *testing.T) {
	r := newRig(t)
	dialog := ask(marker.Dialog, "d1", "")
	dialog.Request = true
	plan := dialog
	plan.Asks = marker.Plan
	first := r.see(0, dialog)[0].Key
	r.want(1, "the dialog")
	if got := r.see(time.Second, plan)[0]; got.Key != first || got.Asks != marker.Plan {
		t.Errorf("then %+v, before %s", got, first)
	}
	r.n = New(r.cfg)
	r.see(time.Second, dialog)
	r.want(1, "one wait")
}

// With one of the two kinds off, a first guess that was wrong must not swallow the alert of the other.
func TestAMutedFirstGuessDoesNotSwallowTheOtherKind(t *testing.T) {
	for off, c := range map[marker.Kind][2]marker.Kind{marker.Plan: {marker.Plan, marker.Dialog}, marker.Dialog: {marker.Dialog, marker.Plan}} {
		t.Run(string(off)+" off", func(t *testing.T) {
			r := newRig(t)
			r.cfg.Switches = switchesOf(t, &keptPreferences{values: map[string]string{"alert." + string(off): "off"}})
			r.n = New(r.cfg)
			first := ask(c[0], "d1", "")
			first.Request = true
			then := first
			then.Asks = c[1]
			r.see(0, first)
			r.want(0, "its kind is off")
			r.n = New(r.cfg)
			r.see(time.Second, then)
			r.want(1, "the other kind is on")
			r.see(time.Second, first)
			r.see(time.Second, then)
			r.want(1, "once")
		})
	}
}
