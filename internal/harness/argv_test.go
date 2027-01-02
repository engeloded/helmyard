package harness

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestArgv(t *testing.T) {
	wrapper := []string{"router", "--team", "agent"}
	const id = "11111111-2222-4333-8444-555555555555"
	for name, tc := range map[string]struct {
		build   func(store.Harness, Options) ([]string, error)
		harness store.Harness
		options Options
		want    []string
	}{
		"claude": {LaunchArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionAsk},
			[]string{"claude", "--session-id", id, "--permission-mode", "default"}},
		"claude behind a prefix": {LaunchArgv, store.HarnessClaude,
			Options{Command: wrapper, ConversationID: id, PermissionMode: store.PermissionAcceptEdits, Model: "opus", Prompt: "--help"},
			[]string{"router", "--team", "agent", "--session-id", id, "--permission-mode", "acceptEdits", "--model", "opus", "--", "--help"}},
		"claude with an effort": {LaunchArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionAsk, Model: "opus", Effort: "max", Prompt: "hi"},
			[]string{"claude", "--session-id", id, "--permission-mode", "default", "--model", "opus", "--effort", "max", "--", "hi"}},
		"codex with an effort": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true, Model: "m", Effort: "ultra"},
			[]string{"codex", "resume", id, "--no-daemon", "-c", "check_for_update_on_startup=false", "--approve-for-me", "-c", "model=m", "-c", "model_reasoning_effort=ultra"}},
		"claude resumed": {ResumeArgv, store.HarnessClaude,
			Options{Command: wrapper, ConversationID: id, PermissionMode: store.PermissionYolo, Prompt: "go on"},
			[]string{"router", "--team", "agent", "--resume", id, "--dangerously-skip-permissions", "--", "go on"}},
		"claude in auto mode": {LaunchArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionAuto},
			[]string{"claude", "--session-id", id, "--permission-mode", "auto"}},
		"claude that plans": {ResumeArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionPlan},
			[]string{"claude", "--resume", id, "--permission-mode", "plan"}},
		"codex in auto mode": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true},
			[]string{"codex", "resume", id, "--no-daemon", "-c", "check_for_update_on_startup=false", "--approve-for-me"}},
		"codex resumed in a folder": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true, Folder: "/work/new name"},
			[]string{"codex", "resume", id, "--cd", "/work/new name", "--no-daemon", "-c", "check_for_update_on_startup=false", "--approve-for-me"}},
		"codex begun in a folder": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionAuto, OwnSubagents: true, Folder: "/work"},
			[]string{"codex", "--no-daemon", "-c", "check_for_update_on_startup=false", "--approve-for-me"}},
		"claude resumed in a folder": {ResumeArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionAuto, Folder: "/work"},
			[]string{"claude", "--resume", id, "--permission-mode", "auto"}},
		"codex that is to plan": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionPlan, OwnSubagents: true},
			[]string{"codex", "--no-daemon", "-c", "check_for_update_on_startup=false", "--ask-for-approval", "on-request", "--sandbox", "read-only"}},
		"codex": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionAsk, Prompt: "hi"},
			[]string{"codex", "--no-daemon", "-c", "check_for_update_on_startup=false", "--ask-for-approval", "on-request", "--sandbox", "read-only", "-c", "agents.enabled=false", "-c", "features.multi_agent=false", "-c", "features.multi_agent_v2=false", "--", "hi"}},
		"codex with a prompt that would run": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true, Prompt: "!ls"},
			[]string{"codex", "resume", id, "--no-daemon", "-c", "check_for_update_on_startup=false", "--approve-for-me", "--", " !ls"}},
		"codex resumed behind a prefix": {ResumeArgv, store.HarnessCodex,
			Options{Command: wrapper, ConversationID: id, PermissionMode: store.PermissionAcceptEdits, Model: "m"},
			[]string{"router", "--team", "agent", "resume", id, "--no-daemon", "-c", "check_for_update_on_startup=false", "--ask-for-approval", "on-request", "--sandbox", "workspace-write", "-c", "agents.enabled=false", "-c", "features.multi_agent=false", "-c", "features.multi_agent_v2=false", "-c", "model=m"}},
		"codex yolo with the user's subagents": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionYolo, OwnSubagents: true},
			[]string{"codex", "--no-daemon", "-c", "check_for_update_on_startup=false", "--dangerously-bypass-approvals-and-sandbox"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := tc.build(tc.harness, tc.options)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got  %q, %v\nwant %q", got, err, tc.want)
			}
		})
	}
	if !slices.Equal(wrapper, []string{"router", "--team", "agent"}) {
		t.Fatalf("the prefix was changed: %q", wrapper)
	}
}

func TestArgvRefusals(t *testing.T) {
	for name, build := range map[string]func() ([]string, error){
		"claude without an id": func() ([]string, error) {
			return LaunchArgv(store.HarnessClaude, Options{PermissionMode: store.PermissionAsk})
		},
		"a resume without an id": func() ([]string, error) {
			return ResumeArgv(store.HarnessCodex, Options{PermissionMode: store.PermissionAsk})
		},
		"no permission mode": func() ([]string, error) { return LaunchArgv(store.HarnessCodex, Options{}) },
		"another harness": func() ([]string, error) {
			return LaunchArgv("other", Options{PermissionMode: store.PermissionAsk})
		},
	} {
		if got, err := build(); err == nil {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

// What Claude writes is reported through settings of its own launch, which it adds to the user's.
func TestClaudeReportsWhatItWrites(t *testing.T) {
	const url = "http://127.0.0.1:7070/api/sessions/row-1/chat/draft"
	const settings = `{"hooks":{"MessageDisplay":[{"hooks":[{"headers":{"X-Test":"s"},"timeout":0.25,"type":"http","url":"` + url + `"}]}]}}`
	for _, prompt := range []string{"", "--settings={}"} {
		o := Options{ConversationID: "c", PermissionMode: store.PermissionYolo, DraftURL: url, DraftHeaders: map[string]string{"X-Test": "s"}, Prompt: prompt}
		for _, build := range []func(store.Harness, Options) ([]string, error){LaunchArgv, ResumeArgv} {
			argv, err := build(store.HarnessClaude, o)
			at := slices.Index(argv, "--settings")
			if err != nil || at < 0 || argv[at+1] != settings || slices.Contains(argv[:at], "--") {
				t.Errorf("%q, %v", argv, err)
			}
			if argv, err := build(store.HarnessCodex, o); err != nil || slices.Contains(argv, "--settings") {
				t.Errorf("Codex reports nothing: %q, %v", argv, err)
			}
		}
	}
}

// Claude takes one --settings, so a second one would drop what the user configured for the agent.
func TestTheUsersOwnSettingsStay(t *testing.T) {
	for _, own := range [][]string{{"claude", "--settings", "mine.json"}, {"wrap", "claude", "--settings=mine.json"}} {
		o := Options{Command: own, ConversationID: "c", PermissionMode: store.PermissionAsk, DraftURL: "http://127.0.0.1:7070/x"}
		for _, build := range []func(store.Harness, Options) ([]string, error){LaunchArgv, ResumeArgv} {
			argv, err := build(store.HarnessClaude, o)
			if err != nil || !slices.Equal(argv[:len(own)], own) || strings.Contains(strings.Join(argv[len(own):], " "), "--settings") {
				t.Errorf("%q, %v", argv, err)
			}
		}
	}
}

// What a command line begins with is read back from it.
func TestModeBegun(t *testing.T) {
	for _, h := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		for _, mode := range []store.PermissionMode{store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo} {
			argv, err := ResumeArgv(h, Options{ConversationID: "c", PermissionMode: mode, MayBypass: true, Prompt: "--dangerously-skip-permissions"})
			if err != nil {
				t.Fatal(err)
			}
			if got := ModeBegun(h, argv); got != ModeFor(h, mode) {
				t.Errorf("%s %s: %q from %q", h, mode, got, argv)
			}
			if h == store.HarnessClaude && !claudeCanBypass(argv) {
				t.Errorf("%s: %q cannot go to the most permissive mode", mode, argv)
			}
		}
	}
	if got := ModeSaid(store.HarnessCodex, "workspace access, approvals reviewed automatically"); got != store.PermissionAuto {
		t.Errorf("%q", got)
	}
	if got := ModeSaid(store.HarnessCodex, "plan mode"); got != "" {
		t.Errorf("%q", got)
	}
}

// Codex's update question quits it, so its check is off unless the user wants it.
func TestCodexUpdateCheck(t *testing.T) {
	for _, on := range []bool{false, true} {
		for _, build := range []func(store.Harness, Options) ([]string, error){LaunchArgv, ResumeArgv} {
			got, err := build(store.HarnessCodex, Options{ConversationID: "c", PermissionMode: store.PermissionAsk, UpdateCheck: on})
			if err != nil || slices.Contains(got, "check_for_update_on_startup=false") == on {
				t.Errorf("check %v: %q, %v", on, got, err)
			}
		}
	}
}

// A name is one argument, so that nothing takes it for an option, and Codex has none for it.
func TestAStartWithAName(t *testing.T) {
	const name = "--dangerously-skip-permissions"
	o := Options{ConversationID: "c", PermissionMode: store.PermissionAsk, Name: name, Prompt: "hi"}
	for _, build := range []func(store.Harness, Options) ([]string, error){LaunchArgv, ResumeArgv} {
		argv, err := build(store.HarnessClaude, o)
		at := slices.Index(argv, "--name="+name)
		if err != nil || at < 0 || at > slices.Index(argv, "--") || claudeCanBypass(argv) {
			t.Errorf("%q, %v", argv, err)
		}
		if argv, err := build(store.HarnessCodex, o); err != nil || strings.Contains(strings.Join(argv, " "), name) {
			t.Errorf("%q, %v", argv, err)
		}
	}
}

// Claude takes its next name with a message, from a hook that stands beside the one for its text.
// Neither needs the other.
func TestClaudeAsksForItsName(t *testing.T) {
	const command = `'/opt/it'\''s/sessionbay' name-hook 2>/dev/null || true`
	for _, c := range []struct {
		options       Options
		message, name bool
	}{
		{Options{DraftURL: "http://127.0.0.1:1/x", NameHook: "/opt/it's/sessionbay"}, true, true},
		{Options{NameHook: "/opt/it's/sessionbay"}, false, true},
		{Options{DraftURL: "http://127.0.0.1:1/x"}, true, false},
		{Options{}, false, false},
		{Options{Command: []string{"claude", "--settings", "own.json"}, NameHook: "/opt/it's/sessionbay", DraftURL: "http://127.0.0.1:1/x"}, false, false},
	} {
		c.options.ConversationID, c.options.PermissionMode = "c", store.PermissionAsk
		argv, err := LaunchArgv(store.HarnessClaude, c.options)
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Hooks map[string][]struct {
				Hooks []struct {
					Type, Command string
					Timeout       float64
				}
			}
		}
		if at := slices.Index(argv, "--settings"); at >= 0 && argv[at+1] != "own.json" {
			if err := json.Unmarshal([]byte(argv[at+1]), &settings); err != nil {
				t.Fatal(err)
			}
		}
		if _, there := settings.Hooks["MessageDisplay"]; there != c.message {
			t.Errorf("%+v: %q", c, argv)
		}
		hooks, there := settings.Hooks["UserPromptSubmit"]
		if there != c.name {
			t.Errorf("%+v: %q", c, argv)
		}
		if there {
			if got := hooks[0].Hooks[0]; got.Type != "command" || got.Command != command || got.Timeout != 2 {
				t.Errorf("%+v", got)
			}
		}
	}
}
