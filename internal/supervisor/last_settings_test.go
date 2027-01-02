package supervisor

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// now gives a line the time at which says writes it.
func now(line string) string { return `{"timestamp":"@now",` + strings.TrimPrefix(line, "{") }

// says has the agent of the session write lines into its conversation.
func (r *rig) says(row store.Session, lines ...string) {
	r.t.Helper()
	for _, line := range lines {
		sayTo(r.transcriptOf(row), strings.ReplaceAll(line, "@now", time.Now().UTC().Format("2006-01-02T15:04:05.000000Z07:00")))
	}
}

func claudePrompted(mode string) string {
	return now(`{"type":"user","permissionMode":"` + mode + `","message":{"content":"go on"}}`)
}

func claudeAnswered(model, effort string) string {
	return now(`{"type":"assistant","effort":"` + effort + `","message":{"model":"` + model + `","stop_reason":"end_turn","content":[]}}`)
}

func claudeTold(command, args, printed string) string {
	return now(`{"type":"user","message":{"content":"<command-name>/`+command+`</command-name>\n<command-args>`+args+`</command-args>"}}`) + "\n" +
		now(`{"type":"user","message":{"content":"<local-command-stdout>`+printed+`</local-command-stdout>"}}`)
}

func codexSetTo(model, effort, approval, reviewer, sandbox string) string {
	return now(fmt.Sprintf(`{"type":"turn_context","payload":{"model":%q,"effort":%q,"approval_policy":%q,"approvals_reviewer":%q,"sandbox_policy":{"type":%q}}}`, model, effort, approval, reviewer, sandbox))
}

// endedTalk is a session with a conversation whose agent has ended.
func endedTalk(t *testing.T, agent string, began store.Settings) (*rig, store.Session) {
	t.Helper()
	r := newRig(t)
	req := r.request(agent)
	req.Prompt, req.Model, req.Effort, req.PermissionMode = "begin", began.Model, began.Effort, began.PermissionMode
	row := r.launched(req)
	r.started(1)
	waitFor(t, "its conversation", func() bool {
		r.reconcile()
		row = r.row(row.ID)
		path, err := r.TranscriptPath(row)
		return row.ConversationID != "" && err == nil && path != ""
	})
	r.killed(row.ID)
	return r, r.row(row.ID)
}

// wantStart checks how the agent was started last, and that the ledger says the same.
func (r *rig) wantStart(n int, id string, want store.Settings, mayBypass bool) {
	r.t.Helper()
	args, row := r.started(n).Args, r.row(id)
	if got := row.Settings(); got != want {
		r.t.Errorf("the ledger has %+v, want %+v", got, want)
	}
	if mode := harness.ModeBegun(row.Harness, args); mode != want.PermissionMode {
		r.t.Errorf("started in %s, want %s: %q", mode, want.PermissionMode, args)
	}
	set := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	if got := setupIn(args); got != set(want.Model)+" "+set(want.Effort) {
		r.t.Errorf("started with %s, want %+v", got, want)
	}
	if got := slices.Contains(harness.ModesOf(row.Harness, args).Offered, store.PermissionYolo); got != mayBypass {
		r.t.Errorf("may bypass: %v, want %v: %q", got, mayBypass, args)
	}
}

func TestAResumeGoesOnWithTheLastSettings(t *testing.T) {
	const opus, sonnet = "claude-opus-5-6", "claude-sonnet-4-6"
	began := func(model, effort string, mode store.PermissionMode) store.Settings {
		return store.Settings{Model: model, Effort: effort, PermissionMode: mode}
	}
	noted := func(mode string) string { return `{"type":"permission-mode","permissionMode":"` + mode + `"}` }
	for name, tc := range map[string]struct {
		agent     string
		began     store.Settings
		said      []string
		want      store.Settings
		mayBypass bool
	}{
		"nothing said":                    {"plain-claude", began("opus", "high", auto), nil, began("opus", "high", auto), false},
		"a name stays one":                {"plain-claude", began("opus[1m]", "high", asks), []string{claudeAnswered(opus, "high")}, began("opus[1m]", "high", asks), false},
		"the default stays it":            {"plain-claude", began("", "", asks), []string{claudePrompted("default"), claudeAnswered(opus, "medium")}, began("", "medium", asks), false},
		"another model by itself":         {"plain-claude", began("opus", "", asks), []string{claudeAnswered(sonnet, "high")}, began("opus", "high", asks), false},
		"a model, an effort and a mode":   {"plain-claude", began("opus", "high", asks), []string{claudeTold("model", "sonnet", "Set model to `Sonnet 4.6` for this session only"), claudeTold("effort", "low", "Set effort level to low: Quick"), claudePrompted("acceptEdits")}, began("sonnet", "low", edits), false},
		"a larger window from the menu":   {"plain-claude", began("", "", asks), []string{claudeTold("model", "", "Set model to `Sonnet 4.6 (1M context)` for this session only"), claudeAnswered(sonnet, "high")}, began(sonnet+"[1m]", "high", asks), false},
		"back to the default":             {"plain-claude", began("opus", "high", asks), []string{claudeTold("model", "", "Set model to `Opus 5.6 (default)` and saved as your default for new sessions")}, began("", "high", asks), false},
		"names that are no option":        {"plain-claude", began("opus", "high", asks), []string{claudeAnswered("-m", "--bad")}, began("opus", "high", asks), false},
		"less freedom, and back again":    {"plain-claude", began("", "", yolo), []string{claudePrompted("plan")}, began("", "", plans), true},
		"a mode as it ended":              {"plain-claude", began("", "", yolo), []string{claudePrompted("bypassPermissions"), noted("default")}, began("", "", asks), true},
		"a mode of an unknown time, less": {"plain-claude", began("", "", yolo), []string{noted("default")}, began("", "", asks), true},
		"a mode of an unknown time, more": {"plain-claude", began("", "", asks), []string{noted("bypassPermissions")}, began("", "", asks), false},
		"a mode that no session has":      {"plain-claude", began("", "", yolo), []string{claudePrompted("dontAsk")}, began("", "", asks), true},
		"a mode that is not known":        {"plain-claude", began("", "", plans), []string{claudePrompted("someday")}, began("", "", plans), false},
		"no conversation but noise":       {"plain-claude", began("opus", "high", asks), []string{"{broken", "[]", "null"}, began("opus", "high", asks), false},
		"codex": {"plain-codex", began("gpt-a", "high", yolo), []string{codexSetTo("gpt-b", "low", "on-request", "auto_review", "workspace-write")},
			began("gpt-b", "low", auto), true},
		"codex with settings of its own": {"plain-codex", began("gpt-a", "high", yolo), []string{codexSetTo("gpt-a", "high", "never", "user", "read-only")}, began("gpt-a", "high", asks), true},
		"codex that can only read":       {"plain-codex", began("gpt-a", "high", asks), []string{codexSetTo("gpt-a", "high", "on-request", "user", "read-only")}, began("gpt-a", "high", asks), true},
	} {
		t.Run(name, func(t *testing.T) {
			r, row := endedTalk(t, tc.agent, tc.began)
			r.says(row, tc.said...)
			r.resumed(row.ID)
			r.wantStart(2, row.ID, tc.want, tc.mayBypass)
			// It says nothing in the next run, where the lines are from before.
			r.killed(row.ID)
			if _, err := r.Reopen(ctx, row.ID, r.run(row.ID).ID, ""); !errors.Is(err, ErrStopped) {
				t.Errorf("reopened what was stopped: %v", err)
			}
			r.resumed(row.ID)
			r.wantStart(3, row.ID, tc.want, tc.mayBypass)
		})
	}
}

// The conversation has only the readable name of a model that has not answered yet.
func TestAModelThatHasNotAnswered(t *testing.T) {
	for printed, want := range map[string]string{"Sonnet 4.6": "claude-sonnet-4-6", "Nobody 9": "opus"} {
		r, row := endedTalk(t, "plain-claude", store.Settings{Model: "opus", PermissionMode: asks})
		list := []harness.Model{{ID: "sonnet", Name: "Sonnet", Runs: "Sonnet 4.6", Resolved: "claude-sonnet-4-6"}}
		keepLists(t, r.Supervisor, row, list, list)
		r.says(row, claudeTold("model", "", "Set model to `"+printed+"` for this session only"))
		r.resumed(row.ID)
		r.wantStart(2, row.ID, store.Settings{Model: want, PermissionMode: asks}, false)
	}
}

// A Codex without a model keeps that of its conversation, and its effort, when it is told neither.
func TestACodexWithoutAModelIsToldNone(t *testing.T) {
	r, row := endedTalk(t, "plain-codex", store.Settings{PermissionMode: asks})
	r.says(row, codexSetTo("gpt-b", "low", "on-request", "user", "workspace-write"))
	r.resumed(row.ID)
	args := r.started(2).Args
	if got := setupIn(args); got != "- -" || harness.ModeBegun(row.Harness, args) != edits {
		t.Errorf("started with %q", args)
	}
	if got := r.row(row.ID).Settings(); got != (store.Settings{Effort: "low", PermissionMode: edits}) {
		t.Errorf("%+v", got)
	}
}

func TestAChoiceGoesBeforeTheLastSettings(t *testing.T) {
	r, row := endedTalk(t, "plain-claude", store.Settings{Model: "opus", Effort: "high", PermissionMode: yolo})
	titleIn(r.transcriptOf(row), row.Cwd, "mine")
	r.says(row, claudeTold("model", "sonnet", "Set model to `Sonnet 4.6`"), claudePrompted("plan"), claudeAnswered("claude-sonnet-4-6", "low"))
	req := LaunchRequest{Agent: r.agents["plain-claude"], PermissionMode: yolo, KeptModel: "haiku", Effort: "max"}
	// It was last in another mode than it was launched in.
	if found, err := r.FindConversations(ctx, req.Agent, row.ConversationID, 5); err != nil || len(found.Items) != 1 || found.Items[0].Session.PermissionMode != plans {
		t.Errorf("%+v, %v", found, err)
	}
	if _, err := r.ResumeConversation(ctx, row.ConversationID, req, asks); !errors.Is(err, ErrKeepsMode) {
		t.Fatalf("resumed in the mode of its launch: %v", err)
	}
	req.PermissionMode = plans
	if _, err := r.ResumeConversation(ctx, row.ConversationID, req, asks); err != nil {
		t.Fatal(err)
	}
	r.wantStart(2, row.ID, store.Settings{Model: "haiku", Effort: "max", PermissionMode: plans}, true)
}

func TestAResumeWithoutItsTranscript(t *testing.T) {
	began := store.Settings{Model: "opus", Effort: "high", PermissionMode: edits}
	r, row := endedTalk(t, "plain-claude", began)
	path := r.transcriptOf(row)
	r.says(row, claudePrompted("plan"))
	if os.Getuid() == 0 {
		t.Log("root reads every file, so it is there")
		began.PermissionMode = plans
	} else if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	r.resumed(row.ID)
	r.wantStart(2, row.ID, began, false)
}

// What was chosen in Chat can be missing in the conversation, and what that says from before is older.
func TestWhatWasSeenLastIsKept(t *testing.T) {
	r := newRig(t)
	req := r.request("plain-claude")
	req.Prompt, req.PermissionMode, req.Model = "begin", yolo, "opus"
	row := r.launched(req)
	r.started(1)
	waitFor(t, "its conversation", func() bool { path, err := r.TranscriptPath(row); return err == nil && path != "" })
	r.says(row, claudePrompted("bypassPermissions"), claudeTold("model", "sonnet", "Set model to `Sonnet 4.6`"), claudeAnswered("claude-sonnet-4-6", "low"))
	r.noteSettings(ctx, row, func(seen settingsSeen) settingsSeen { seen.PermissionMode = plans; return seen })
	if got := r.row(row.ID).Settings(); got != (store.Settings{Model: "sonnet", Effort: "low", PermissionMode: plans}) {
		t.Errorf("noted %+v", got)
	}
	r.keepChoice(ctx, row, "haiku", "max")
	r.killed(row.ID)
	r.resumed(row.ID)
	r.wantStart(2, row.ID, store.Settings{Model: "haiku", Effort: "max", PermissionMode: plans}, true)
	// What comes after it counts again.
	r.keepChoice(ctx, row, defaultModel, "")
	r.says(row, claudePrompted("auto"))
	r.killed(row.ID)
	r.resumed(row.ID)
	r.wantStart(3, row.ID, store.Settings{PermissionMode: auto}, true)
}

// Linux can give a file a time from just before the clock's, and what was written is newer all the same.
func TestAFileIsALittleBehindTheClock(t *testing.T) {
	r, row := endedTalk(t, "plain-claude", store.Settings{PermissionMode: asks})
	noted := time.Now()
	if _, err := r.store.NoteSettings(row.ID, r.run(row.ID).ID, store.Noted{Settings: store.Settings{PermissionMode: plans}, At: noted}); err != nil {
		t.Fatal(err)
	}
	r.says(row, claudePrompted("auto"))
	if err := os.Chtimes(r.transcriptOf(row), noted, noted.Add(-3*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if got := r.withLastSettings(ctx, r.row(row.ID)).PermissionMode; got != auto {
		t.Errorf("in %s", got)
	}
}

// The user begins another conversation in the same agent, which keeps its settings.
func TestSettingsFollowToAnotherConversation(t *testing.T) {
	r := newRig(t)
	req := r.request("plain-claude")
	req.Prompt, req.PermissionMode = "begin", asks
	row := r.launched(req)
	began := r.started(1)
	waitFor(t, "its conversation", func() bool { path, err := r.TranscriptPath(row); return err == nil && path != "" })
	r.says(row, claudeTold("model", "sonnet", "Set model to `Sonnet 4.6`"), claudePrompted("plan"))
	next := r.foreign(store.HarnessClaude, r.work())
	raw, err := os.ReadFile(r.processFile(began.PID))
	if err != nil {
		t.Fatal(err)
	}
	r.put(r.processFile(began.PID), strings.Replace(string(raw), row.ConversationID, next, 1))
	r.reconcile()
	if got := r.row(row.ID); got.ConversationID != next || got.Settings() != (store.Settings{Model: "sonnet", PermissionMode: plans}) {
		t.Errorf("%+v", got)
	}
}
