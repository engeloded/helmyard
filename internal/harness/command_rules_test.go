package harness

import (
	"reflect"
	"slices"
	"testing"
)

func TestRuleOfACommand(t *testing.T) {
	for text, want := range map[string]CommandRule{"/diff": RuleElsewhere, "/exit": RuleTerminal, " /EXIT now": RuleTerminal, "/keybindings": RuleTerminal, "/fork": RuleAsk, "/mcp": RuleFirst, "/new-one": "", "/logout\nnow": RuleTerminal, "/exit\t": RuleTerminal, "\n/quit\r\nnow": RuleTerminal, "/fork\f x": RuleAsk, " \n": "", "/exits": ""} {
		if got := claudeRules.Of(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	for name, r := range map[string]CommandRules{"claude": claudeRules, "codex": codexRules} {
		for _, leaves := range []string{"/exit", "/quit", "/logout"} {
			if r.Of(leaves) != RuleTerminal {
				t.Errorf("%s: %s can be sent", name, leaves)
			}
		}
	}
	for name, r := range map[string]CommandRules{"claude": claudeRules, "codex": codexRules} {
		for text, want := range map[string]CommandRule{"/model": RuleModel, "/MODEL opus": RuleModel, "/effort high": RuleModel, "/fast": RuleDefault, "/fast\non": RuleDefault, "/config": "", "/config a=b": RuleDefault, "/mcp verbose": RuleFirst} {
			if got := r.Of(text); got != want {
				t.Errorf("%s: %q is %q, want %q", name, text, got, want)
			}
		}
		for _, shown := range r.Shows {
			if rule := r.Of(shown); rule != "" && rule != RuleFirst || slices.Contains(r.Loses, shown) {
				t.Errorf("%s: one tap on %s would not only show something", name, shown)
			}
		}
	}
	for text, want := range map[string]CommandRule{"/q": RuleTerminal, "exit": RuleTerminal, " Quit\n": RuleTerminal, ":q": RuleTerminal, ":wq": RuleTerminal,
		"exit the loop": "", "quit\nnow": "", "/plugin list": "", "/plugin install x": RuleDefault} {
		if got := claudeRules.Of(text); got != want {
			t.Errorf("claude: %q is %q, want %q", text, got, want)
		}
	}
	for _, text := range []string{"/q", "exit", "quit", ":q", ":wq"} {
		if got := codexRules.Of(text); got != "" {
			t.Errorf("codex: %q is %q", text, got)
		}
	}
	if codexRules.Of("/delete") != RuleTerminal || codexRules.Of("/memories on") != RuleTerminal || codexRules.Of("/subagents") != RuleTerminal {
		t.Error("codex: /delete can be sent")
	}
}

func TestCommandsAreArranged(t *testing.T) {
	builtin := []Command{{Name: "/exit", Description: "Exit"}, {Name: "/clear", Description: "Start…"}, {Name: "/hooks"}, {Name: "/mcp"}}
	told := []Command{{Name: "/ship", Skill: true}, {Name: "/clear", Description: "Start anew", Hint: "[name]"}, {Name: "/goal"}}
	want := []Command{
		{Name: "/mcp", Rule: RuleFirst, Shows: true},
		{Name: "/clear", Description: "Start anew", Hint: "[name]", Rule: RuleFirst, Loses: true},
		{Name: "/exit", Description: "Exit", Rule: RuleTerminal}, {Name: "/hooks", Shows: true}, {Name: "/goal"},
		{Name: "/ship", Skill: true},
	}
	if got := claudeRules.Arrange(builtin, told); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestPopupCommands(t *testing.T) {
	got := PopupCommands([]string{"❯ /", "  /add-dir     Add a working directory", "› /approve  approve one retry  ", "  /home/me  ", "● Bash  ls"})
	want := []Command{{Name: "/add-dir", Description: "Add a working directory"}, {Name: "/approve", Description: "approve one retry"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}
