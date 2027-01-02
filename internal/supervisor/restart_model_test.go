package supervisor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestTheListOfASessionIsThatOfANewOne(t *testing.T) {
	menu := []harness.Model{{ID: "default", Name: "Default"}, {ID: "opus", Name: "Opus"}, {ID: "sonnet", Name: "Sonnet 5.6 of the menu"}, {ID: "mine", Name: "Of the project"}}
	offered := []harness.Model{{ID: "default"}, {ID: "opus", Unlisted: true}, {ID: "sonnet", Name: "Sonnet"}, {ID: "team/fast-1", Name: "Fast One", Runs: "Fast One"}, {ID: "old", Unlisted: true}}
	got := withOffered(menu, offered)
	if want := []string{"default", "sonnet", "mine", "team/fast-1"}; !slices.Equal(idsOf(got), want) {
		t.Fatalf("%+v", got)
	}
	if got[1].Name != "Sonnet 5.6 of the menu" || got[1].Restart || got[2].Restart {
		t.Errorf("the menu's: %+v", got)
	}
	if last := got[3]; !last.Restart || last.Name != "Fast One" || last.Runs != "Team/fast 1" {
		t.Errorf("the gateway's: %+v", last)
	}
}

const claudeInMode = "────\n❯\u00a0\n────\n  ⏵⏵ %s on (shift+tab to cycle)"

func inMode(mode string) harness.Screen {
	return harness.Screen{Styled: strings.Replace(claudeInMode, "%s", mode, 1), CursorX: 2, CursorY: 1}
}

// The menu and the gateway are both asked for the list of a session.
func TestModelsOfASessionWithAGateway(t *testing.T) {
	g := newGateway(t)
	r := ownClaude(t, `{"env":{"ANTHROPIC_BASE_URL":"`+g.URL+`","ANTHROPIC_AUTH_TOKEN":"tok","ANTHROPIC_API_KEY":"","ANTHROPIC_CUSTOM_HEADERS":""}}`, AgentSpec{})
	rows, err := r.store.ListSessions(store.Filter{}, 0, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v, %v", rows, err)
	}
	got, err := r.Models(ctx, rows[0].ID)
	if err != nil || !slices.Equal(idsOf(got), servedIDs) {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, m := range got {
		if inMenu := m.ID == "default" || m.ID == "sonnet"; m.Restart == inMenu {
			t.Errorf("%+v", m)
		}
	}
	// Without the gateway's list those of the menu are left.
	g.Close()
	r.models.kept = nil
	if got, err := r.Models(ctx, rows[0].ID); err != nil || !slices.Equal(idsOf(got), []string{"default", "opus", "sonnet"}) {
		t.Errorf("%+v, %v", got, err)
	}
}

// keepLists has the lists of a session's menu and of its agent known, so that nobody asks for them.
func keepLists(t *testing.T, s *Supervisor, row store.Session, menu, offered []harness.Model) {
	t.Helper()
	run, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := s.cfg.Resolve(ctx, row.Agent)
	if err != nil {
		t.Fatal(err)
	}
	program, err := s.agentBuild(spec, "claude")
	if err != nil {
		t.Fatal(err)
	}
	agent := "agent " + row.Agent + "\n" + program + "\n" + s.endpointMark(spec, store.Session{Agent: row.Agent, Harness: row.Harness, ConfigDir: row.ConfigDir})
	for key, models := range map[string][]harness.Model{run.ID: menu, agent: offered} {
		if _, err := s.models.get(key, func() ([]harness.Model, error) { return models, nil }); err != nil {
			t.Fatal(err)
		}
	}
}

// gatewayTalk is an idle Claude whose gateway has more models than its menu.
func gatewayTalk(t *testing.T, mode store.PermissionMode) (*rig, store.Session, *tap) {
	t.Helper()
	r := newRig(t)
	req := r.request("plain-claude")
	req.Prompt, req.PermissionMode, req.Label = "begin", mode, "mine"
	row := r.launched(req)
	r.started(1)
	waitFor(t, "its conversation", func() bool {
		file, err := r.Conversation(ctx, row.ID)
		return err == nil && file.ID == row.ConversationID
	})
	menu := []harness.Model{{ID: "default", Name: "Default"}, {ID: "sonnet", Name: "Sonnet"}}
	keepLists(t, r.Supervisor, row, menu, append(slices.Clone(menu), harness.Model{ID: "team/fast-1", Name: "Fast One"}))
	view := &tap{view: inMode("bypass permissions")}
	r.input = view
	return r, row, view
}

func TestRestartWithAModelOfTheGateway(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionYolo)
	// Without a yes nothing happens, and nothing is typed.
	if got, err := r.ChooseModel(ctx, row.ID, "team/fast-1", ""); err != nil || got.Outcome != ModeUnsure || len(view.submitted)+len(view.keys) > 0 {
		t.Fatalf("%+v, %v; typed %q", got, err, view.submitted)
	}
	// Those of the menu need no restart.
	if _, err := r.RestartWithModel(ctx, row.ID, "sonnet", ""); !errors.Is(err, ErrNoModel) {
		t.Errorf("a model of the menu: %v", err)
	}
	was, n := r.run(row.ID), len(r.starts())
	view.view = harness.Screen{Styled: "◐ high · /effort\n" + inMode("plan mode").Styled, CursorX: 2, CursorY: 2}
	if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got.Outcome != ModelChanged {
		t.Fatalf("%+v, %v", got, err)
	}
	args := r.started(n + 1).Args
	for option, want := range map[string]string{"--resume": row.ConversationID, "--model": "team/fast-1", "--permission-mode": "plan", "--effort": "high"} {
		if got := after(args, option); got != want {
			t.Errorf("%s %q, want %q: %q", option, got, want, args)
		}
	}
	if !slices.Contains(args, "--allow-dangerously-skip-permissions") {
		t.Errorf("it can no longer go back to the mode it had: %q", args)
	}
	// The conversation on the screen shows an earlier choice again, which no longer counts.
	view.view = harness.Screen{Styled: "▐▛█ Claude Code v2.1.358\n▝▜█  team/fast-1 with high effort · Claude Max\n\n❯ /model\n  ⎿  Set model to Sonnet 5.6 for this session only\n\n" + inMode("plan mode").Styled, CursorX: 2, CursorY: 7}
	waitFor(t, "its conversation", func() bool {
		file, err := r.Conversation(ctx, row.ID)
		return err == nil && file.ID == row.ConversationID
	})
	if got, err := r.AgentScreen(ctx, row.ID); err != nil || got.Began.Model != "Team/fast 1" || got.Began.Effort != "high" || got.Now.Mode != "plan mode" {
		t.Errorf("on the screen: %+v, %v", got, err)
	}
	now := r.row(row.ID)
	if now.State != store.StateRunning || now.Model != "team/fast-1" || now.Effort != "high" || now.ConversationID != row.ConversationID || now.Label != "mine" || now.PermissionMode != store.PermissionPlan || r.run(row.ID).ID == was.ID {
		t.Errorf("%+v", now)
	}
	if modes, err := r.Modes(ctx, row.ID); err != nil || modes.Began != store.PermissionPlan || !slices.Contains(modes.Offered, store.PermissionYolo) {
		t.Errorf("%+v, %v", modes, err)
	}

	// It stays with the session, in the mode it had last, when that is resumed later.
	r.killed(row.ID)
	r.resumed(row.ID)
	if args := r.started(n + 2).Args; after(args, "--model") != "team/fast-1" || after(args, "--effort") != "high" || after(args, "--permission-mode") != "plan" || !slices.Contains(args, "--allow-dangerously-skip-permissions") {
		t.Errorf("resumed with %q", args)
	}
	// No other session gets it.
	r.launched(r.request("plain-claude"))
	if args := r.started(n + 3).Args; slices.Contains(args, "--model") {
		t.Errorf("another session has %q", args)
	}
}

func TestRestartWithAModelNotNow(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionAsk)
	shorten(t, map[*time.Duration]time.Duration{&busyWait: 20 * time.Millisecond, &busyPoll: time.Millisecond})
	run := r.run(row.ID).ID
	draft := harness.Screen{Styled: strings.Replace(inMode("plan mode").Styled, "❯\u00a0", "❯\u00a0wait", 1), CursorX: 6, CursorY: 1}
	for name, c := range map[string]struct {
		view harness.Screen
		want store.MessageRefusal
	}{
		"text in the box":                        {draft, store.RefusedDraft},
		"a dialog":                               {permissionShown, store.RefusedBusy},
		"a mode that no session is started with": {inMode("don't ask"), store.RefusedUnchecked},
	} {
		view.view = c.view
		if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: c.want}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	view.view = inMode("plan mode")
	file, err := r.Conversation(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	sayTo(file.Path, strings.TrimSpace(claudeWorking))
	if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}) {
		t.Errorf("it works: %+v, %v", got, err)
	}
	sayTo(file.Path, turnEnded)
	if _, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", "ultra"); !errors.Is(err, ErrNoModel) {
		t.Errorf("an effort that nobody offers: %v", err)
	}
	process := filepath.Join(fakeDir(store.HarnessClaude), "sessions", fmt.Sprintf("%d.json", r.started(1).PID))
	idle, err := os.ReadFile(process)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(process, []byte(strings.Replace(string(idle), "{", `{"status":"busy",`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}) {
		t.Errorf("a shell line runs: %+v, %v", got, err)
	}
	if err := os.WriteFile(process, idle, 0o600); err != nil {
		t.Fatal(err)
	}
	r.lines.line = map[string]*heldLine{row.ID: {WaitingLine: WaitingLine{ID: "m"}}}
	if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}) {
		t.Errorf("a shell line waits: %+v, %v", got, err)
	}
	r.lines.line = nil
	// What cannot be started ends nothing.
	if err := os.RemoveAll(row.Cwd); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("without its folder: %v", err)
	}
	if got := r.run(row.ID).ID; got != run {
		t.Error("the agent was restarted")
	}
	r.wantEnded(row.ID, false)
}

// An effort that the session was given is kept when neither the screen nor the conversation has it,
// and one that it was resumed with goes before what the conversation had.
func TestRestartKeepsTheEffortItWasGiven(t *testing.T) {
	r, row, view := gatewayTalk(t, store.PermissionAsk)
	view.view = inMode("plan mode")
	if err := setModel(r.store, row.ID, "", "max"); err != nil {
		t.Fatal(err)
	}
	n := len(r.starts())
	if got, err := r.RestartWithModel(ctx, row.ID, "team/fast-1", ""); err != nil || got.Outcome != ModelChanged {
		t.Fatalf("%+v, %v", got, err)
	}
	if args := r.started(n + 1).Args; after(args, "--effort") != "max" {
		t.Errorf("restarted with %q", args)
	}
	if got := r.row(row.ID); got.Effort != "max" {
		t.Errorf("%+v", got)
	}
}
