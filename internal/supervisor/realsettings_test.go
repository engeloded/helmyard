package supervisor

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// These say what realnames_test.go says of itself. They notice when an agent changes where it writes
// what the user changed in its terminal.

func (r *realAgent) key(row store.Session, key string) {
	r.t.Helper()
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", key)
	time.Sleep(time.Second)
}

func (r *realAgent) shows(row store.Session, text string) {
	r.t.Helper()
	r.until(row, "the screen to show "+text, func() bool { return strings.Contains(r.screen(row), text) })
}

func (r *realAgent) wantSettings(id string, want store.Settings) {
	r.t.Helper()
	row := r.row(id)
	if got := row.Settings(); got != want {
		r.t.Errorf("the ledger has %+v, want %+v", got, want)
	}
	if got := harness.ModeBegun(row.Harness, r.run(id).Argv); got != want.PermissionMode {
		r.t.Errorf("started in %s, want %s", got, want.PermissionMode)
	}
}

func TestRealClaudeSettings(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	settings := filepath.Join(r.dir, ".claude", "settings.json")
	r.put(settings, `{"skipDangerousModePermissionPrompt":true}`)
	req := r.request("real")
	req.Prompt, req.PermissionMode, req.Model = "say ok", store.PermissionYolo, "opus"
	row := r.launched(req)
	idle := func() {
		t.Helper()
		r.until(row, "Claude to be idle", func() bool { return r.claude(row).Status == "idle" })
	}
	idle()
	// An answer of the alias's model does not pin it.
	r.types(row, "/effort low")
	r.shows(row, "Set effort level to low")
	r.key(row, "BTab")
	r.shows(row, "auto mode on")
	r.killed(row.ID) // no message was sent in that mode
	row = r.resumed(row.ID)
	r.shows(row, "auto mode on")
	r.wantSettings(row.ID, store.Settings{Model: "opus", Effort: "low", PermissionMode: store.PermissionAuto})

	// Another session changes the defaults meanwhile.
	r.types(row, "/model sonnet")
	r.shows(row, "Yes, switch to Sonnet")
	r.key(row, "Enter")
	r.shows(row, "Set model to Sonnet")
	r.types(row, "say ok again")
	idle()
	r.key(row, "BTab")
	r.shows(row, "manual mode on")
	r.types(row, "say ok in this mode")
	idle()
	r.killed(row.ID)
	r.put(settings, `{"skipDangerousModePermissionPrompt":true,"model":"haiku","effortLevel":"high"}`)
	row = r.resumed(row.ID)
	r.shows(row, "manual mode on")
	r.wantSettings(row.ID, store.Settings{Model: "sonnet", Effort: "low", PermissionMode: store.PermissionAsk})
	r.types(row, "say ok after all")
	r.until(row, "a request with the same model", func() bool {
		r.api.mu.Lock()
		defer r.api.mu.Unlock()
		for _, body := range r.api.bodies {
			if strings.Contains(body, "say ok after all") && strings.Contains(body, `"model":"claude-sonnet`) {
				return true
			}
		}
		return false
	})
	// It was launched in the mode that asks nothing, and can go back to it.
	idle()
	for range 4 {
		if strings.Contains(r.screen(row), "bypass permissions on") {
			return
		}
		r.key(row, "BTab")
	}
	r.shows(row, "bypass permissions on")
}

func TestRealCodexSettings(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CODEX", store.HarnessCodex)
	req := r.request("real")
	req.Prompt, req.PermissionMode, req.Model, req.Effort = "say ok", store.PermissionAcceptEdits, "gpt-5", "high"
	row := r.launched(req)
	r.until(row, "its conversation", func() bool {
		r.reconcile()
		return r.api.asked("say ok") && r.row(row.ID).ConversationID != "" && strings.Contains(r.screen(row), "• ok")
	})
	r.types(row, "/permissions")
	r.shows(row, "4. Read Only")
	r.key(row, "4")
	if strings.Contains(r.screen(row), "enter select") {
		r.key(row, "Enter")
	}
	r.shows(row, "requested: Read Only")
	r.types(row, "/model")
	r.shows(row, "enter select")
	r.key(row, "Down")
	r.key(row, "Enter")
	r.shows(row, "Reasoning Level")
	r.key(row, "Down")
	r.key(row, "s")
	r.shows(row, "Model changed to")
	r.killed(row.ID)
	path := r.transcriptOf(r.row(row.ID))
	model, err := harness.CodexLastModel(path)
	if err != nil || model == "" || model == "gpt-5" {
		t.Fatalf("model %q, %v", model, err)
	}
	row = r.resumed(row.ID)
	r.shows(row, "medium")
	r.wantSettings(row.ID, store.Settings{Model: model, Effort: "medium", PermissionMode: store.PermissionAsk})
}
