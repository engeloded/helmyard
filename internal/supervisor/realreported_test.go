package supervisor

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// takesReports has the real agent report to a daemon that the returned switch turns off.
func (r *realAgent) takesReports() (isDown *atomic.Bool) {
	r.t.Helper()
	isDown = &atomic.Bool{}
	// Only Claude knows of the stand-in, which the daemon would take for another service.
	spec := r.agents["real"]
	wrapper := filepath.Join(r.dir, "claude-of-the-stand-in")
	r.put(wrapper, "#!/bin/sh\nexport ANTHROPIC_BASE_URL='"+r.api.url+"'\nexec '"+spec.Command[0]+"' \"$@\"\n")
	if err := os.Chmod(wrapper, 0o700); err != nil {
		r.t.Fatal(err)
	}
	spec.Command = append([]string{wrapper}, spec.Command[1:]...)
	spec.Env = maps.Clone(spec.Env)
	delete(spec.Env, "ANTHROPIC_BASE_URL")
	spec.Unset = harness.ClaudeServiceNames
	r.agents["real"] = spec
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		id := strings.Split(req.URL.Path, "/")[3]
		if isDown.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if req.URL.Path != claudemod.Path(id) {
			return // what it writes, which is not looked at here
		}
		body, _ := io.ReadAll(req.Body)
		said, err := claudemod.Read(body)
		if err != nil || !r.cfg.DraftKey.ProvesSettings(id, req.Header.Get(claudemod.Header)) {
			r.t.Errorf("a report that is refused: %s, %v", body, err)
			return
		}
		said.Elsewhere = false // the stand-in is the maker here
		if err := r.TakeReport(ctx, id, said); err != nil {
			r.t.Logf("%s: %v", body, err)
			w.WriteHeader(http.StatusConflict)
		}
	}))
	r.t.Cleanup(server.Close)
	r.cfg.Addr, r.cfg.DraftKey = strings.TrimPrefix(server.URL, "http://"), chat.DraftKey("k")
	return isDown
}

// It notices when Claude changes what a plugin can hear of its settings.
func TestRealClaudeReportedSettings(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	isDown := r.takesReports()
	settings := filepath.Join(r.dir, ".claude", "settings.json")
	r.put(settings, `{"model":"sonnet"}`)
	req := r.request("real")
	req.Prompt, req.PermissionMode = "say ok", store.PermissionAsk
	row := r.launched(req)
	if !slices.Contains(r.run(row.ID).Argv, claudemod.PluginOption) {
		t.Fatalf("started without the plugin: %q", r.run(row.ID).Argv)
	}
	shown := func(model, mode string) {
		t.Helper()
		r.until(row, model+" in "+mode, func() bool {
			got := r.setupReported(row.ID)
			return strings.HasPrefix(got.Model, model) && got.Mode == mode
		})
	}
	shown("Sonnet", "manual mode")
	usual := r.lastReport(row.ID).Usual

	// The default changes meanwhile, and the daemon is away when the mode does. Nobody hears of that
	// on Claude's screen.
	r.put(settings, `{"model":"haiku"}`)
	isDown.Store(true)
	r.key(row, "BTab")
	r.shows(row, "accept edits on")
	if screen := r.screen(row); strings.Contains(strings.ToLower(screen), "sessionbay") {
		t.Errorf("the plugin shows:\n%s", screen)
	}
	isDown.Store(false)
	shown("Sonnet", "accept edits")
	r.killed(row.ID)
	row = r.resumed(row.ID)
	shown("Sonnet", "accept edits")
	if got := r.lastReport(row.ID).Usual; got != usual {
		t.Errorf("the default was %s and is %s", usual, got)
	}
	r.wantSettings(row.ID, store.Settings{PermissionMode: store.PermissionAcceptEdits, Effort: r.row(row.ID).Effort})

	// A choice keeps the name that it was made with.
	r.types(row, "/model opus")
	if strings.Contains(r.screen(row), "Yes, switch") {
		r.key(row, "Enter")
	}
	shown("Opus", "accept edits")
	if got := r.row(row.ID).Model; got != "opus" {
		t.Errorf("the ledger has %q", got)
	}
	r.types(row, "say ok again")
	r.until(row, "the effort of the turn", func() bool { return r.setupReported(row.ID).Effort != "" })
	if r.api.asked("SESSIONBAY_REPORT") || r.api.asked("chat/reported") {
		t.Error("the model was told of the plugin")
	}
}

// Claude tells of a default of two models only by its name in the settings, and a resume by that name
// has both. What Claude runs gets none of the secret that it reports with.
func TestRealClaudeTwoModelSettings(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	r.takesReports()
	settings := filepath.Join(r.dir, ".claude", "settings.json")
	r.put(settings, `{"model":"opusplan[1m]"}`)
	req := r.request("real")
	req.Prompt, req.PermissionMode = "say ok", store.PermissionAsk
	row := r.launched(req)
	runs := func(model string) {
		t.Helper()
		r.until(row, model, func() bool { return strings.HasPrefix(r.setupReported(row.ID).Model, model) })
	}
	runs("Sonnet")
	r.types(row, `!echo "secrets: $(env | grep -c ^SESSIONBAY_REPORT_SECRET)"`)
	r.shows(row, "secrets: 0")

	r.put(settings, `{"model":"haiku"}`)
	for range 2 {
		r.killed(row.ID)
		row = r.resumed(row.ID)
		if got := harness.ClaudeModelOption(r.run(row.ID).Argv); got != "opusplan[1m]" {
			t.Fatalf("resumed with %q", got)
		}
		runs("Sonnet")
	}

	// In plan mode the default is the model that runs already, and nothing tells of the choice.
	r.key(row, "BTab")
	r.key(row, "BTab")
	runs("Opus")
	r.types(row, "/model default")
	r.shows(row, "(default)")
	r.types(row, "say ok in plan") // Claude writes the command down along with the next message
	r.until(row, "the choice in the conversation", func() bool {
		path, err := r.TranscriptPath(row)
		raw, readErr := os.ReadFile(path)
		return err == nil && readErr == nil && strings.Contains(string(raw), "(default)")
	})
	r.killed(row.ID)
	if got := r.lastReport(row.ID).Usual; got != "opusplan[1m]" {
		t.Errorf("Claude told of it, as %q", got)
	}
	row = r.resumed(row.ID)
	if got := harness.ClaudeModelOption(r.run(row.ID).Argv); got != "" {
		t.Errorf("resumed with %q after the default was chosen", got)
	}
}

// The default of the menu is one model, also where new sessions start with two.
func TestRealClaudeMenuDefaultSettings(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	r.takesReports()
	r.put(filepath.Join(r.work, ".claude", "settings.json"), `{"model":"opusplan"}`)
	req := r.request("real")
	req.Prompt, req.PermissionMode = "say ok", store.PermissionAsk
	row := r.launched(req)
	runs := func(model string) {
		t.Helper()
		r.until(row, model, func() bool { return strings.HasPrefix(r.setupReported(row.ID).Model, model) })
	}
	runs("Sonnet")
	r.types(row, "/model default")
	if strings.Contains(r.screen(row), "Yes, switch") {
		r.key(row, "Enter")
	}
	runs("Opus")
	if got := r.lastReport(row.ID).Usual; !strings.HasPrefix(got, "claude-opus-") || r.row(row.ID).Model != "" {
		t.Errorf("the default stands for %q, and the ledger has %q", got, r.row(row.ID).Model)
	}
}

// Claude drops what a plugin keeps with a conversation when another one begins. The reports go on.
func TestRealClaudeSettingsInTheNextConversation(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	r.takesReports()
	req := r.request("real")
	req.Prompt, req.PermissionMode = "say ok", store.PermissionAsk
	row := r.launched(req)
	first := row.ConversationID
	mode := func(want string) {
		t.Helper()
		r.until(row, want, func() bool { return r.setupReported(row.ID).Mode == want })
	}
	mode("manual mode")
	r.types(row, "say ok again") // without a message there is nothing to branch from, or to go back to
	r.shows(row, "say ok again")
	r.types(row, "/branch")
	r.key(row, "BTab")
	mode("accept edits")
	r.types(row, "/clear")
	r.key(row, "BTab")
	mode("plan mode")
	r.types(row, "/resume "+first)
	r.key(row, "BTab")
	r.until(row, "the mode after plan", func() bool { got := r.setupReported(row.ID).Mode; return got != "" && got != "plan mode" })
}
