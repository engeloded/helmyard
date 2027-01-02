package supervisor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestRestartKeepsConversationAndCurrentSettings(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionYolo)
	if _, err := r.store.SetModel(row.ID, "sonnet", "low"); err != nil {
		t.Fatal(err)
	}
	view.view = harness.Screen{Styled: "◐ high · /effort\n" + inMode("plan mode").Styled, CursorX: 2, CursorY: 2}
	before := r.run(row.ID).ID
	now, err := r.Restart(ctx, row.ID, before)
	if err != nil {
		t.Fatal(err)
	}
	if now.ID != row.ID || now.ConversationID != row.ConversationID || now.Label != row.Label || now.State != store.StateRunning {
		t.Fatalf("restarted as %+v", now)
	}
	args := r.started(2).Args
	for option, want := range map[string]string{"--resume": row.ConversationID, "--model": "sonnet", "--permission-mode": "plan", "--effort": "high"} {
		if got := after(args, option); got != want {
			t.Errorf("%s %q, want %q: %q", option, got, want, args)
		}
	}
	if len(view.submitted)+len(view.keys) != 0 {
		t.Fatal("restart typed into the agent")
	}
	if _, err := r.Restart(ctx, row.ID, before); !errors.Is(err, store.ErrRunChanged) {
		t.Fatalf("old request returned %v", err)
	}
	if got := r.run(row.ID).ID; got == before || len(r.starts()) != 2 {
		t.Fatalf("restart did not replace exactly one run: %s", got)
	}
}

func TestRestartRefusesPendingShellCommand(t *testing.T) {
	r, row, _ := gatewayTalk(t, store.PermissionAsk)
	before := r.run(row.ID).ID
	r.lines.line = map[string]*heldLine{row.ID: {WaitingLine: WaitingLine{ID: "m"}}}
	_, err := r.Restart(ctx, row.ID, before)
	var refused RestartRefused
	if !errors.As(err, &refused) || refused.Reason != store.RefusedBusy {
		t.Fatalf("restart returned %v", err)
	}
	if r.run(row.ID).ID != before || len(r.starts()) != 1 {
		t.Fatal("restart replaced the run with a shell command waiting")
	}
	r.wantEnded(row.ID, false)
}

func TestRestartKeepsTheModelChosenInTheTerminal(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionAsk)
	if _, err := r.store.SetModel(row.ID, "sonnet", ""); err != nil {
		t.Fatal(err)
	}
	file, err := r.Conversation(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	const model = "claude-opus-4-6"
	sayTo(file.Path, fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"model":%q,"stop_reason":"end_turn"}}`,
		time.Now().UTC().Format(time.RFC3339Nano), model))
	view.view = inMode("plan mode")
	if _, err := r.Restart(ctx, row.ID, r.run(row.ID).ID); err != nil {
		t.Fatal(err)
	}
	if args := r.started(2).Args; after(args, "--model") != model {
		t.Fatalf("restarted with %q", args)
	}
}

func TestRestartKeepsClaudeLargerWindow(t *testing.T) {
	for _, model := range []string{"claude-sonnet-4-6[1m]", "sonnet[1m]"} {
		t.Run(model, func(t *testing.T) {
			r := newRig(t)
			req := r.request("plain-claude")
			req.Prompt, req.Model = "begin", model
			row := r.launched(req)
			r.started(1)
			var file string
			waitFor(t, "its conversation", func() bool {
				conversation, err := r.Conversation(ctx, row.ID)
				file = conversation.Path
				return err == nil && file != ""
			})
			sayTo(file, fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"model":"claude-sonnet-4-6","stop_reason":"end_turn"}}`,
				time.Now().UTC().Format(time.RFC3339Nano)))
			r.input = &tap{view: inMode("plan mode")}
			if _, err := r.Restart(ctx, row.ID, r.run(row.ID).ID); err != nil {
				t.Fatal(err)
			}
			if args := r.started(2).Args; after(args, "--model") != "claude-sonnet-4-6[1m]" {
				t.Fatalf("restarted with %q", args)
			}
		})
	}
}

func TestRestartRefusesADifferentConversation(t *testing.T) {
	r, row, _ := gatewayTalk(t, store.PermissionAsk)
	run := r.run(row.ID)
	if changed, err := r.store.FollowConversation(row.ID, run.ID, row.ConversationID, "a-stale-conversation"); err != nil || !changed {
		t.Fatalf("change conversation in ledger: %v, %v", changed, err)
	}
	if _, err := r.Restart(ctx, row.ID, run.ID); !errors.Is(err, store.ErrStateChanged) {
		t.Fatalf("restart returned %v", err)
	}
	if got := r.run(row.ID).ID; got != run.ID || len(r.starts()) != 1 {
		t.Fatalf("replaced the run while its conversation did not match: %s", got)
	}
	r.wantEnded(row.ID, false)
}

func TestRestartRechecksDraftAfterPreparingTheCommand(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionAsk)
	run := r.run(row.ID)
	resolve := r.cfg.Resolve
	r.cfg.Resolve = func(ctx context.Context, name string) (AgentSpec, error) {
		view.view = harness.Screen{Styled: strings.Replace(inMode("plan mode").Styled, "❯\u00a0", "❯\u00a0wait", 1), CursorX: 6, CursorY: 1}
		return resolve(ctx, name)
	}
	_, err := r.Restart(ctx, row.ID, run.ID)
	var refused RestartRefused
	if !errors.As(err, &refused) || refused.Reason != store.RefusedDraft {
		t.Fatalf("restart returned %v", err)
	}
	if r.run(row.ID).ID != run.ID || len(r.starts()) != 1 {
		t.Fatal("restart replaced the run with a draft in its terminal")
	}
}

func TestRestartRefusesAChangedPermissionMode(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionYolo)
	run := r.run(row.ID)
	resolve := r.cfg.Resolve
	r.cfg.Resolve = func(ctx context.Context, name string) (AgentSpec, error) {
		view.view = inMode("plan mode")
		return resolve(ctx, name)
	}
	if _, err := r.Restart(ctx, row.ID, run.ID); !errors.Is(err, store.ErrStateChanged) {
		t.Fatalf("restart returned %v", err)
	}
	if r.run(row.ID).ID != run.ID || len(r.starts()) != 1 {
		t.Fatal("restart replaced the run after the permission mode changed")
	}
}

func TestRestartFailureBeforeClaimLeavesSessionResumable(t *testing.T) {
	r, row, _ := gatewayTalk(t, store.PermissionAsk)
	run := r.run(row.ID)
	if err := r.endRun(ctx, row, run.ID); err != nil {
		t.Fatal(err)
	}
	dead, err := r.failedRestart(row, run.ID, ErrConversationOpen)
	if !errors.Is(err, ErrNotRestarted) || !errors.Is(err, ErrConversationOpen) {
		t.Fatalf("restart returned %v", err)
	}
	if dead.State != store.StateDead || dead.ConversationID != row.ConversationID {
		t.Fatalf("cannot resume original conversation after restart failed: %+v", dead)
	}
}
