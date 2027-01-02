package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// What the agent tells while it is being replaced counts for the next one.
func TestARestartTakesWhatIsToldMeanwhile(t *testing.T) {
	withModel := func(r *rig, row store.Session) error {
		_, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", "")
		return err
	}
	plainly := func(r *rig, row store.Session) error {
		_, err := r.Restart(ctx, row.ID, r.run(row.ID).ID)
		return err
	}
	isChoice := func(asked, model string) func() *claudemod.Choice {
		return func() *claudemod.Choice { return chose(asked, model) }
	}
	for name, tc := range map[string]struct {
		restart func(*rig, store.Session) error
		// decided is which time the agent is looked up that nothing else is asked any more.
		decided     int
		mode        string
		choice      func() *claudemod.Choice
		want        store.Settings
		wantStarted string
	}{
		"a stricter mode":             {withModel, 2, "plan", nil, store.Settings{Model: "team/fast-1", PermissionMode: plans}, "team/fast-1"},
		"another model than the one":  {withModel, 2, "bypassPermissions", isChoice("haiku", "claude-haiku-5-5"), store.Settings{Model: "haiku", PermissionMode: yolo}, "haiku"},
		"another model":               {plainly, 1, "plan", isChoice("haiku", "claude-haiku-5-5"), store.Settings{Model: "haiku", PermissionMode: plans}, "haiku"},
		"what the default stands for": {plainly, 1, "plan", isChoice("", "claude-haiku-5-5"), store.Settings{PermissionMode: plans}, "claude-haiku-5-5"},
	} {
		t.Run(name, func(t *testing.T) {
			r, row, _ := gatewayTalk(t, yolo)
			said := claudemod.Report{Run: r.run(row.ID).ID, Conversation: row.ConversationID, Model: "claude-opus-5-6", Mode: tc.mode}
			resolve, calls := r.cfg.Resolve, 0
			r.cfg.Resolve = func(ctx context.Context, name string) (AgentSpec, error) {
				if calls++; calls == tc.decided {
					time.Sleep(2 * time.Millisecond) // the clock of a report counts in whole ones
					if tc.choice != nil {
						said.Choice = tc.choice()
					}
					r.tells(row, said)
				}
				return resolve(ctx, name)
			}
			if err := tc.restart(r, row); err != nil {
				t.Fatal(err)
			}
			if calls != tc.decided {
				t.Fatalf("the agent was looked up %d times", calls)
			}
			if got := r.row(row.ID).Settings(); got != tc.want {
				t.Errorf("the ledger has %+v, want %+v", got, tc.want)
			}
			args := r.started(2).Args
			if got := harness.ModeBegun(row.Harness, args); after(args, "--model") != tc.wantStarted || got != tc.want.PermissionMode {
				t.Errorf("started with %q", args)
			}
		})
	}
}

func TestOnlyALaterChoiceUndoesTheOneOfARestart(t *testing.T) {
	asked := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	next := nextStart{
		set:      store.Settings{Model: "new", Effort: "max", PermissionMode: yolo},
		known:    store.Settings{Model: "opus", Effort: "low", PermissionMode: yolo},
		chosenAt: asked,
	}
	last := settingsSeen{Settings: store.Settings{Model: "haiku", Effort: "high", PermissionMode: asks}, modelAt: asked.Add(-time.Second)}
	if got := next.after(last); got != (store.Settings{Model: "new", Effort: "max", PermissionMode: asks}) {
		t.Errorf("told late: %+v", got)
	}
	// Also when it is the one from before again.
	last = settingsSeen{Settings: next.known, modelAt: asked.Add(time.Second)}
	if got := next.after(last); got != next.known {
		t.Errorf("chosen later: %+v", got)
	}
	// Without a choice all that changed counts, and what the screen told of the rest.
	next.chosenAt, last = time.Time{}, settingsSeen{Settings: store.Settings{Model: "opus", Effort: "high", PermissionMode: yolo}}
	if got := next.after(last); got != (store.Settings{Model: "new", Effort: "high", PermissionMode: yolo}) {
		t.Errorf("no choice: %+v", got)
	}
}
