package watcher

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestDialogGone(t *testing.T) {
	old := dialogRecheck
	dialogRecheck = 0
	t.Cleanup(func() { dialogRecheck = old })
	marked := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	ask := Ask{SessionID: "s", Conversation: "c"}
	screen := harness.HeldMessageBox
	w := New(Config{Screen: func(string, string) harness.Held { return screen }})
	look := func(at time.Time, shown harness.Held, marked time.Time) bool {
		screen, w.seen = shown, map[string]dialogSight{}
		gone := w.dialogGone(ask, marked, at)
		w.dialogs = w.seen
		return gone
	}
	later := marked.Add(dialogDrawn)
	for i, step := range []struct {
		at     time.Time
		shown  harness.Held
		marked time.Time
		gone   bool
	}{
		{marked, harness.HeldMessageBox, marked, false}, // it may not be drawn yet
		{marked, harness.HeldUnknown, marked, false},
		{marked, harness.HeldTaken, marked, false},
		{marked, harness.HeldMessageBox, marked, true},
		{marked, harness.HeldTaken, marked, true}, // something else now
		{later, harness.HeldTaken, later, false},  // the next dialog
		{later, harness.HeldUnknown, later, false},
		{later.Add(time.Minute), harness.HeldMessageBox, later, true},
		{later.Add(dialogDrawn), harness.HeldMessageBox, later.Add(time.Second), false},
	} {
		if got := look(step.at, step.shown, step.marked); got != step.gone {
			t.Errorf("step %d: %t, want %t", i, got, step.gone)
		}
	}
}

// Codex tells no hook that it asks about a plan: its turn just ends with one. Once the dialog is
// gone and nothing goes on, it waits for a message.
func TestPlanToApprove(t *testing.T) {
	old := dialogRecheck
	dialogRecheck = 0
	t.Cleanup(func() { dialogRecheck = old })
	const (
		head     = `{"type":"session_meta","payload":{}}`
		started  = `{"type":"event_msg","payload":{"type":"task_started"}}`
		plan     = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"Plan","id":"p","text":"# Do it"}}}`
		complete = `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":null}}`
	)
	taken, box := harness.HeldTaken, harness.HeldMessageBox
	for name, tc := range map[string]struct {
		harness store.Harness
		asks    marker.Kind
		lines   []string
		looks   []harness.Held
		want    []marker.Kind // after each look, "" for no wait
	}{
		"Claude":                {store.HarnessClaude, marker.Dialog, nil, []harness.Held{taken, box}, []marker.Kind{marker.Plan, ""}},
		"Codex":                 {store.HarnessCodex, marker.Message, []string{head, started, plan, complete}, []harness.Held{taken, box}, []marker.Kind{marker.Plan, marker.Message}},
		"Codex goes on with it": {store.HarnessCodex, marker.Message, []string{head, started, plan, complete, started}, []harness.Held{box}, []marker.Kind{""}},
		"Codex without one":     {store.HarnessCodex, marker.Message, []string{head, started, complete}, []harness.Held{box}, []marker.Kind{marker.Message}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			look := 0
			r.w.cfg.Screen = func(string, string) harness.Held { return tc.looks[min(look, len(tc.looks)-1)] }
			m := marker.Marker{Harness: tc.harness, Asks: tc.asks, SessionID: "row", Transcript: r.file("t.jsonl", tc.lines...)}
			if tc.harness == store.HarnessCodex {
				m.Size = int64(len(head) + len(started) + len(plan) + 3)
			} else {
				m.Prompt = "Claude Code needs your approval for the plan"
			}
			if name == "Codex without one" {
				m.Size = int64(len(head) + len(started) + 2)
			}
			r.mark(m)
			for ; look < len(tc.want); look++ {
				var got marker.Kind
				if asks := r.asks(); len(asks) == 1 {
					got = asks[0].Asks
					if got == marker.Plan && asks[0].Prompt != "" {
						t.Errorf("look %d: a plan has no prompt: %+v", look, asks[0])
					}
				}
				if got != tc.want[look] {
					t.Fatalf("look %d: %q, want %q", look, got, tc.want[look])
				}
			}
		})
	}
}
