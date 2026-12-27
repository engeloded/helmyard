package harness

import (
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/store"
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
		"claude resumed": {ResumeArgv, store.HarnessClaude,
			Options{Command: wrapper, ConversationID: id, PermissionMode: store.PermissionYolo, Prompt: "go on"},
			[]string{"router", "--team", "agent", "--resume", id, "--dangerously-skip-permissions", "--", "go on"}},
		"claude in auto mode": {LaunchArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionAuto},
			[]string{"claude", "--session-id", id, "--permission-mode", "auto"}},
		"claude that plans": {ResumeArgv, store.HarnessClaude, Options{ConversationID: id, PermissionMode: store.PermissionPlan},
			[]string{"claude", "--resume", id, "--permission-mode", "plan"}},
		"codex in auto mode": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true},
			[]string{"codex", "resume", id, "--no-daemon", "--approve-for-me"}},
		"codex that is to plan": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionPlan, OwnSubagents: true},
			[]string{"codex", "--no-daemon", "--ask-for-approval", "on-request", "--sandbox", "read-only"}},
		"codex": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionAsk, Prompt: "hi"},
			[]string{"codex", "--no-daemon", "--ask-for-approval", "on-request", "--sandbox", "read-only", "-c", "agents.enabled=false", "-c", "features.multi_agent=false", "-c", "features.multi_agent_v2=false", "--", "hi"}},
		"codex with a prompt that would run": {ResumeArgv, store.HarnessCodex, Options{ConversationID: id, PermissionMode: store.PermissionAuto, OwnSubagents: true, Prompt: "!ls"},
			[]string{"codex", "resume", id, "--no-daemon", "--approve-for-me", "--", " !ls"}},
		"codex resumed behind a prefix": {ResumeArgv, store.HarnessCodex,
			Options{Command: wrapper, ConversationID: id, PermissionMode: store.PermissionAcceptEdits, Model: "m"},
			[]string{"router", "--team", "agent", "resume", id, "--no-daemon", "--ask-for-approval", "on-request", "--sandbox", "workspace-write", "-c", "agents.enabled=false", "-c", "features.multi_agent=false", "-c", "features.multi_agent_v2=false", "-c", "model=m"}},
		"codex yolo with the user's subagents": {LaunchArgv, store.HarnessCodex, Options{PermissionMode: store.PermissionYolo, OwnSubagents: true},
			[]string{"codex", "--no-daemon", "--dangerously-bypass-approvals-and-sandbox"}},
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
