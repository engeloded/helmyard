package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/claudemod"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// newReportingRig is a rig whose agents know where to report.
func newReportingRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.cfg.Addr, r.cfg.DraftKey = "127.0.0.1:9191", chat.DraftKey("k")
	return r
}

// reporting is a session that runs with a conversation, and a report of what it runs with.
func reporting(t *testing.T, began store.Settings) (*rig, store.Session, claudemod.Report) {
	t.Helper()
	r := newReportingRig(t)
	req := r.request("plain-claude")
	req.Prompt, req.Model, req.Effort, req.PermissionMode = "begin", began.Model, began.Effort, began.PermissionMode
	row := r.launched(req)
	r.started(1)
	waitFor(t, "its conversation", func() bool { path, err := r.TranscriptPath(row); return err == nil && path != "" })
	return r, row, claudemod.Report{Run: r.run(row.ID).ID, Conversation: row.ConversationID, Model: "claude-opus-5-6", Mode: "default"}
}

func (r *rig) tells(row store.Session, said claudemod.Report) {
	r.t.Helper()
	if err := r.TakeReport(ctx, row.ID, said); err != nil {
		r.t.Fatal(err)
	}
}

func chose(asked, model string) *claudemod.Choice {
	if asked == "" {
		return &claudemod.Choice{Model: model}
	}
	return &claudemod.Choice{Asked: &asked, Model: model}
}

func TestClaudeStartsWithThePluginWhereItCan(t *testing.T) {
	r := newReportingRig(t)
	old := filepath.Join(r.dir, "bin", "old-claude")
	script := "#!/bin/sh\n[ \"$1\" = --version ] && echo '2.1.332 (Claude Code)' && exit\nexec claude \"$@\"\n"
	if err := os.WriteFile(old, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	r.agents["old"] = AgentSpec{Name: "old", Harness: store.HarnessClaude, Command: []string{old}}
	r.agents["forbidden"] = AgentSpec{Name: "forbidden", Harness: store.HarnessClaude, Env: map[string]string{noPluginsEnv: "1"}}
	for n, tc := range []struct {
		agent string
		loads bool
	}{{"plain-claude", true}, {"routed-claude", true}, {"old", false}, {"forbidden", false}, {"plain-codex", false}} {
		row := r.launched(r.request(tc.agent))
		start := r.started(n + 1)
		at := slices.Index(start.Args, claudemod.PluginOption)
		if (at >= 0) != tc.loads || (start.ReportURL != "") != tc.loads || (start.ReportSecret != "") != tc.loads {
			t.Errorf("%s: %+v", tc.agent, start)
			continue
		}
		if !tc.loads {
			continue
		}
		if _, err := os.Stat(filepath.Join(start.Args[at+1], "hooks", "report.ts")); err != nil {
			t.Error(err)
		}
		secret := r.cfg.DraftKey.SettingsSecret(row.ID)
		if start.ReportURL != "http://127.0.0.1:9191/api/sessions/"+row.ID+"/chat/reported" || start.ReportSecret != secret {
			t.Errorf("%s: %q", tc.agent, start.ReportURL)
		}
		if strings.Contains(strings.Join(start.Args, " "), secret) {
			t.Errorf("%s: the secret is in the command line", tc.agent)
		}
	}
	// Without a place for it the agent starts all the same.
	if err := os.WriteFile(filepath.Join(r.dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.cfg.DataDir = filepath.Join(r.dir, "file")
	r.launched(r.request("plain-claude"))
	if start := r.started(6); slices.Contains(start.Args, claudemod.PluginOption) || start.ReportURL != "" {
		t.Errorf("%+v", start)
	}
}

func TestAReportChangesTheSettings(t *testing.T) {
	r, row, said := reporting(t, store.Settings{Model: "opus[1m]", PermissionMode: auto})
	began := said
	began.Began, began.Mode = "claude-opus-5-6", "auto"
	wants := func(what string, want store.Settings) {
		t.Helper()
		if got := r.row(row.ID).Settings(); got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	r.tells(row, began)
	wants("the start", store.Settings{Model: "opus[1m]", PermissionMode: auto})

	// Claude takes another model by itself.
	next := said
	next.Model, next.Mode, next.Effort = "claude-sonnet-5-6", "plan", "high"
	r.tells(row, next)
	wants("by itself", store.Settings{Model: "opus[1m]", Effort: "high", PermissionMode: plans})
	if got := r.setupReported(row.ID); got != (harness.Setup{Model: "Sonnet 5.6", ModelID: "claude-sonnet-5-6", Effort: "high", Mode: "plan mode"}) {
		t.Errorf("shown: %+v", got)
	}

	next = said
	next.Choice = chose("fable", "claude-fable-5-2")
	next.Model = "claude-fable-5-2"
	r.tells(row, next)
	wants("a choice", store.Settings{Model: "fable", Effort: "high", PermissionMode: asks})
	if got := r.setupReported(row.ID); got.Effort != "" {
		t.Errorf("the effort of another model: %+v", got)
	}
	// What the conversation says of the same choice has only the whole ID.
	r.says(row, claudeTold("model", "", "Set model to `Fable 5.2` for this session only"), claudeAnswered("claude-fable-5-2", "low"))
	if got := r.withLastSettings(ctx, r.row(row.ID)); got.Model != "fable" || got.Effort != "low" {
		t.Errorf("with the conversation: %+v", got.Settings())
	}
	// A choice that no report tells counts still.
	r.says(row, claudeTold("model", "haiku", "Set model to `Haiku 5.5`"))
	next.Choice = nil
	r.tells(row, next)
	wants("only in the conversation", store.Settings{Model: "haiku", Effort: "low", PermissionMode: asks})

	next.Choice = chose("", "claude-opus-5-6")
	r.tells(row, next)
	wants("the default", store.Settings{Effort: "low", PermissionMode: asks})

	// It was not started so that it could ever do this.
	next.Choice, next.Mode = nil, "bypassPermissions"
	r.tells(row, next)
	wants("more than it can", store.Settings{Effort: "low", PermissionMode: asks})
	next.Mode = "someday"
	r.tells(row, next)
	wants("a mode that is not known", store.Settings{Effort: "low", PermissionMode: asks})
	if got := r.setupReported(row.ID).Mode; got != "someday" {
		t.Errorf("shown: %q", got)
	}
}

// Claude reports no choice that leads to the model that runs already.
func TestAChoiceThatIsNotReported(t *testing.T) {
	for began, want := range map[string]string{"": "claude-opus-5-6", claudemod.TwoModels: "claude-opus-5-6", "opus": "opus"} {
		r, row, said := reporting(t, store.Settings{Model: began, PermissionMode: plans})
		said.Began, said.Mode = "claude-opus-5-6", "plan"
		r.tells(row, said)
		r.says(row, claudeTold("model", "", "Set model to `Opus 5.6` for this session only"), claudeAnswered("claude-opus-5-6", "high"))
		if got := r.withLastSettings(ctx, r.row(row.ID)).Model; got != want {
			t.Errorf("from %q: %q, want %q", began, got, want)
		}
	}
}

func TestAReportOfAnotherAgentIsRefused(t *testing.T) {
	r, row, said := reporting(t, store.Settings{PermissionMode: asks})
	refuses := func(what string, said claudemod.Report, want error) {
		t.Helper()
		if err := r.TakeReport(ctx, row.ID, said); !errors.Is(err, want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	other := said
	other.Conversation = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	refuses("another conversation", other, ErrEarlyReport)
	other = said
	other.Run, other.Mode = "older", "plan"
	refuses("another run", other, ErrStaleReport)
	if err := r.TakeReport(ctx, "nobody", said); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	// The user has gone to another conversation, which the ledger has yet to learn.
	next := r.foreign(store.HarnessClaude, r.work())
	pid := r.started(1).PID
	raw, err := os.ReadFile(r.processFile(pid))
	if err != nil {
		t.Fatal(err)
	}
	r.put(r.processFile(pid), strings.Replace(string(raw), row.ConversationID, next, 1))
	other = said
	other.Conversation = next
	r.tells(row, other)

	r.killed(row.ID)
	refuses("one that has ended", said, ErrStaleReport)
	if got := r.row(row.ID).PermissionMode; got != asks {
		t.Errorf("mode %s", got)
	}
}

func TestAResumeKeepsWhatTheDefaultStoodFor(t *testing.T) {
	r, row, said := reporting(t, store.Settings{PermissionMode: asks})
	said.Began = "claude-sonnet-4-5[1m]"
	r.tells(row, said)
	argvHas := func(n int, want string) {
		t.Helper()
		if got := harness.ClaudeModelOption(r.started(n).Args); got != want {
			t.Errorf("start %d with %q, want %q", n, got, want)
		}
		if got := r.row(row.ID).Model; got != "" {
			t.Errorf("the user chose no model, but the ledger has %q", got)
		}
	}
	again := func() { r.killed(row.ID); r.resumed(row.ID) }
	again()
	argvHas(2, "claude-sonnet-4-5[1m]")
	again() // a run that reported nothing
	argvHas(3, "claude-sonnet-4-5[1m]")
	said.Run, said.Began, said.Choice = r.run(row.ID).ID, "claude-sonnet-4-5[1m]", chose("", "claude-opus-5-6")
	r.tells(row, said)
	again()
	argvHas(4, "claude-opus-5-6")

	// By now the default is a name for two models, which this session did not start with.
	said.Run, said.Began, said.Choice = r.run(row.ID).ID, claudemod.TwoModels, nil
	r.tells(row, said)
	again()
	argvHas(5, "claude-opus-5-6")

	// The configured agent names one, which is the user's to change.
	r.killed(row.ID)
	r.agents["plain-claude"] = AgentSpec{Name: "plain-claude", Harness: store.HarnessClaude, Env: map[string]string{harness.ClaudeModelEnv: "other"}}
	r.resumed(row.ID)
	argvHas(6, "")
	r.killed(row.ID)
	r.agents["plain-claude"] = AgentSpec{Name: "plain-claude", Harness: store.HarnessClaude, Command: []string{"claude", "--model=haiku"}}
	r.resumed(row.ID)
	argvHas(7, "haiku")
}

func TestChatShowsOnlyWhatItsOwnAgentReports(t *testing.T) {
	r, row, said := reporting(t, store.Settings{PermissionMode: asks})
	file := chat.File{Started: r.run(row.ID).StartedAt}
	if got := r.SetupReported(row.ID, file); got != nil {
		t.Errorf("nothing was told: %+v", got)
	}
	r.tells(row, said)
	if got := r.SetupReported(row.ID, file); got == nil || got.Model != "Opus 5.6" {
		t.Errorf("%+v", got)
	}
	file.Started = file.Started.Add(startedByUs * 2)
	if got := r.SetupReported(row.ID, file); got != nil {
		t.Errorf("of an agent that the user started by hand: %+v", got)
	}
	r.killed(row.ID)
	r.resumed(row.ID)
	if got := r.setupReported(row.ID); got != (harness.Setup{}) {
		t.Errorf("of the run before: %+v", got)
	}
}
