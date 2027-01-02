package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
)

func load(t *testing.T, content string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path, "/home/someone")
}

func loaded(t *testing.T, content string) *Config {
	t.Helper()
	c, err := load(t, content)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func names[T any](all []T, name func(T) string) (out []string) {
	for _, one := range all {
		out = append(out, name(one))
	}
	return out
}

func TestExample(t *testing.T) {
	example, err := os.ReadFile("testdata/example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := loaded(t, string(example))
	if got := names(c.Agents, func(a Agent) string { return a.Name }); !slices.Equal(got, []string{"claude-work", "codex-work", "other-provider"}) {
		t.Errorf("agents %v", got)
	}
	if got := names(c.Actions, func(a Action) string { return a.Name }); !slices.Equal(got, []string{"build", "fix", "chat"}) {
		t.Errorf("actions %v", got)
	}
	build := c.Actions[0]
	if build.Label != "Build feature" || !slices.Equal(build.For.Type, []string{"Epic", "Story"}) ||
		build.Prompt[store.HarnessCodex] != "/build-feature {key}" || build.AfterReboot != store.RecoveryContinue {
		t.Errorf("build %+v", build)
	}
	if c.ActionDefault("build") != store.RecoveryContinue || c.ActionDefault("fix") != "" || c.ActionDefault("gone") != "" {
		t.Error("action defaults")
	}
	other := c.Agents[2]
	if other.APIKey == nil || other.APIKey.Env != "OTHER_API_KEY" || other.BaseURL != "https://example.com/anthropic" {
		t.Errorf("other %+v", other)
	}
	if c.DefaultAgent != "claude-work" || c.Projects["PROJ"].Tasks.Mode != TasksJira || c.Projects["PROJ"].Tasks.Token.File != "/home/someone/.config/sessionbay/jira-token" {
		t.Errorf("default %q tasks %+v", c.DefaultAgent, c.Projects)
	}
	if c.Projects["PROJ"].Folder != "/home/someone/code/main-app" || !slices.Equal(c.HookFolders, []string{"/home/someone/code"}) || !slices.Equal(c.ProjectOrder, []string{"PROJ"}) {
		t.Errorf("folders %v %v", c.Projects, c.HookFolders)
	}
	if !slices.Equal(c.GroupBy, []string{"epic", "ticket", "parent_session"}) || c.Permissions != store.PermissionAsk {
		t.Errorf("group %v %v", c.GroupBy, c.Permissions)
	}
	if c.Recovery.Default != store.RecoveryResume || c.Recovery.Helpers != recovery.HelpersWithParent ||
		c.Alerts != (Alerts{Browser: true, HideTitles: true, SeenWithinMinutes: 5, Ntfy: defaults().Alerts.Ntfy}) {
		t.Errorf("%+v %+v", c.Recovery, c.Alerts)
	}
	if len(c.Warnings) != 2 || !strings.Contains(c.Warnings[0], "projects.PROJ.folder") {
		t.Errorf("warnings %v", c.Warnings)
	}
}

func TestRecoveryPrompt(t *testing.T) {
	for content, want := range map[string]string{
		"":                                recovery.DefaultPrompt,
		"recovery: {prompt: \"\"}\n":      recovery.DefaultPrompt,
		"recovery: {prompt: \"  \"}\n":    recovery.DefaultPrompt,
		"recovery: {prompt: Carry on.}\n": "Carry on.",
		"recovery:\n  prompt: >\n    Carry on.\n": "Carry on.",
	} {
		c, err := load(t, content)
		if err != nil || c.Recovery.Prompt != want {
			t.Errorf("%q: %v", content, err)
		}
	}
	long := strings.Repeat("é", recovery.MaxPrompt)
	if _, err := load(t, "recovery: {prompt: "+long+"}\n"); err != nil {
		t.Errorf("the longest one: %v", err)
	}
	for _, content := range []string{long + "é", `"a\nb"`, `"a\eb"`, `"a\0b"`, `"a\u009bb"`, "[a]"} {
		if _, err := load(t, "recovery: {prompt: "+content+"}\n"); err == nil || !strings.Contains(err.Error(), "recovery.prompt") {
			t.Errorf("%.20q: %v", content, err)
		}
	}
}

func TestNoConfig(t *testing.T) {
	for name, get := range map[string]func() (*Config, error){
		"no file":    func() (*Config, error) { return Load(filepath.Join(t.TempDir(), "none.yaml"), "/h") },
		"empty":      func() (*Config, error) { return load(t, "") },
		"a comment":  func() (*Config, error) { return load(t, "# nothing\n") },
		"a document": func() (*Config, error) { return load(t, "---\n") },
	} {
		c, err := get()
		if err != nil {
			t.Fatal(name, err)
		}
		if len(c.Agents) != 2 || c.DefaultAgent != "claude" || c.Agents[1].Harness != store.HarnessCodex ||
			c.HasTasks() || !c.TicketPattern.MatchString("AB-1") || c.Recovery.Default != store.RecoveryResume ||
			c.Theme.Palette != "bay" {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

func TestPromptPerHarnessAndDefaults(t *testing.T) {
	c := loaded(t, `experimental: {jira: true}
actions:
  a:
    prompt: {claude: "/x {key}", codex: "$x {url} {type} {project} {title} {\"json\": 1}"}
  b: {}
`)
	if c.Actions[0].Prompt[store.HarnessClaude] != "/x {key}" || c.Actions[0].Label != "a" {
		t.Errorf("%+v", c.Actions[0])
	}
	if c.Actions[1].Prompt[store.HarnessCodex] != "{key}" {
		t.Errorf("%+v", c.Actions[1])
	}
}

func TestBadFiles(t *testing.T) {
	const agent = "agents:\n  a:\n    harness: claude\n"
	for _, tc := range []struct {
		name, content string
		want          string // the start of one line of the error
	}{
		{"unknown top key", "agent: {}\n", "config.yaml:1: agent: unknown key"},
		{"unknown agent key", "agents:\n  other:\n    harness: claude\n    modles: [x]\n", "config.yaml:4: agents.other.modles: unknown key"},
		{"duplicate key", "permissions: ask\npermissions: ask\n", "config.yaml:2: permissions: given twice"},
		{"duplicate agent", agent + "  a:\n    harness: codex\n", "config.yaml:4: agents.a: given twice"},
		{"wrong kind", "agents: [a]\n", "config.yaml:1: agents: needs a mapping"},
		{"not a list", agent + "    command: 3\n", "config.yaml:4: agents.a.command: needs a list"},
		{"not text", "default_agent: 3\n", "config.yaml:1: default_agent: needs text"},
		{"not a bool", "alerts: {browser: 1}\n", "config.yaml:1: alerts.browser: needs true or false"},
		{"empty section", "projects:\n", "config.yaml:1: projects: needs a mapping"},
		{"top is a list", "- a\n", "config.yaml:1: needs a mapping"},
		{"two documents", "permissions: ask\n---\npermissions: ask\n", "config.yaml:2: only one YAML document"},
		{"anchor", "projects: &p {}\n", "config.yaml:1: anchors, aliases and merge keys are not allowed"},
		{"merge", "recovery:\n  <<: {default: ask}\n", "config.yaml:2: anchors, aliases and merge keys are not allowed"},
		{"unknown anchor", "permissions: *nothing\n", "config.yaml: an alias names an unknown anchor"},
		{"syntax", "permissions: ask\n  bad: [\n", "config.yaml:"},
		{"agent name", "agents:\n  A b: {harness: claude}\n", "config.yaml:2: agents.A b: a name is"},
		{"no agents", "agents: {}\n", "config.yaml:1: agents: needs at least one agent"},
		{"no harness", "agents:\n  a: {}\n", "config.yaml:2: agents.a.harness: is required"},
		{"harness", "agents:\n  a: {harness: gemini}\n", "config.yaml:2: agents.a.harness: \"gemini\" is not one of claude, codex"},
		{"relative program", agent + "    command: [bin/x]\n", "config.yaml:4: agents.a.command: the program needs an absolute path"},
		{"empty command", agent + "    command: []\n", "config.yaml:4: agents.a.command: is empty"},
		{"option as model", agent + "    models: [-x]\n", "config.yaml:4: agents.a.models: a model cannot be empty or start with a dash"},
		{"missing default", "default_agent: nobody\n", "config.yaml:1: default_agent: no agent \"nobody\""},
		{"url scheme", agent + "    base_url: ftp://x\n", "config.yaml:4: agents.a.base_url: needs an http or https URL without user info"},
		{"url user", agent + "    base_url: https://u:p@x\n", "config.yaml:4: agents.a.base_url: needs an http or https URL without user info"},
		{"codex key without url", "agents:\n  c:\n    harness: codex\n    api_key: {env: K}\n", "config.yaml:4: agents.c.api_key: a Codex agent needs base_url"},
		{"two secrets", agent + "    api_key: {env: K, file: /k}\n", "config.yaml:4: agents.a.api_key: needs exactly one of env, file, command"},
		{"no secret", agent + "    api_key: {}\n", "config.yaml:4: agents.a.api_key: needs exactly one of env, file, command"},
		{"secret file relative", agent + "    api_key: {file: k}\n", "config.yaml:4: agents.a.api_key.file: needs an absolute path or ~/"},
		{"secret command", agent + "    api_key: {command: []}\n", "config.yaml:4: agents.a.api_key.command: is empty"},
		{"secret env name", agent + "    api_key: {env: a-b}\n", "config.yaml:4: agents.a.api_key.env: is not the name of a variable"},
		{"a board that is no project", "experimental: {jira: true}\nprojects: {p: {folder: /w/p, tasks: {mode: jira, site: \"https://x.example\", email: a@b.example, token: {env: T}, boards: [AB, \"a b\"]}}}\n", "config.yaml:2: projects.p.tasks.boards: \"a b\" is not the key of a project, such as AB"},
		{"a board that is no repository", "experimental: {github: true}\nprojects: {p: {folder: /w/p, tasks: {mode: github, boards: [shop]}}}\n", "config.yaml:2: projects.p.tasks.boards: \"shop\" is not a repository, such as owner/repo"},
		{"a board twice", "experimental: {github: true}\nprojects: {p: {folder: /w/p, tasks: {mode: github, boards: [a/b, a/b]}}}\n", "config.yaml:2: projects.p.tasks.boards: \"a/b\" is there twice"},
		{"mode", "projects: {p: {folder: /w/p, tasks: {mode: x}}}\n", "config.yaml:1: projects.p.tasks.mode: \"x\" is not one of off, jira"},
		{"jira needs", "projects: {p: {folder: /w/p, tasks: {mode: jira}}}\nexperimental: {jira: true}\n", "config.yaml:1: projects.p.tasks.site: jira needs it"},
		{"jira http", "projects: {p: {folder: /w/p, tasks: {mode: jira, site: \"http://x\", email: a@b, token: {env: T}}}}\nexperimental: {jira: true}\n", "config.yaml:1: projects.p.tasks.site: needs an https URL"},
		{"project folder", "projects: {P: {folder: code}}\n", "config.yaml:1: projects.P.folder: needs an absolute path or ~/"},
		{"action agent", "actions:\n  a: {agent: nobody}\n", "config.yaml:2: actions.a.agent: no agent \"nobody\""},
		{"placeholder", "actions:\n  a: {prompt: \"{summary}\"}\n", "config.yaml:2: actions.a.prompt: unknown placeholder {summary}"},
		{"prompt harness", "actions:\n  a: {prompt: {gpt: x}}\n", "config.yaml:2: actions.a.prompt.gpt: unknown key"},
		{"after reboot", "actions:\n  a: {after_reboot: no}\n", "config.yaml:2: actions.a.after_reboot: \"no\" is not one of"},
		{"match value", "actions:\n  a: {for: {type: {}}}\n", "config.yaml:2: actions.a.for.type: needs text or a list"},
		{"group_by", "group_by: [sprint]\n", "config.yaml:1: group_by: \"sprint\" is not one of"},
		{"group twice", "group_by: [epic, epic]\n", "config.yaml:1: group_by: \"epic\" is given twice"},
		{"pattern", "ticket_pattern: \"(\"\n", "config.yaml:1: ticket_pattern: is not a regular expression"},
		{"pattern matches nothing", "ticket_pattern: \"a*\"\n", "config.yaml:1: ticket_pattern: must not match empty text"},
		{"permissions", "permissions: all\n", "config.yaml:1: permissions: \"all\" is not one of"},
		{"helpers", "recovery: {helpers: x}\n", "config.yaml:1: recovery.helpers: \"x\" is not one of"},
		{"palette", "theme: {palette: green}\n", "config.yaml:1: theme.palette: \"green\" is not one of seasons, bay, fern, lichen, lagoon, iris, paper, graphite"},
		{"theme key", "theme: {colour: fern}\n", "config.yaml:1: theme.colour: unknown key"},
		{"theme is a word", "theme: fern\n", "config.yaml:1: theme: needs a mapping"},
		{"clock", "theme: {clock: maybe}\n", "config.yaml:1: theme.clock: needs true or false"},
		{"hook folder", "hook_folders: [x]\n", "config.yaml:1: hook_folders: needs an absolute path or ~/"},
		{"origin path", "allowed_origins: [\"https://x/y\"]\n", "config.yaml:1: allowed_origins: needs a scheme and a host only"},
	} {
		_, err := load(t, tc.content)
		if err == nil || !slices.ContainsFunc(strings.Split(err.Error(), "\n"), func(line string) bool { return strings.HasPrefix(line, tc.want) }) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestAllErrorsAtOnce(t *testing.T) {
	_, err := load(t, "nope: 1\npermissions: all\n")
	if err == nil || strings.Count(err.Error(), "\n") != 1 {
		t.Errorf("%v", err)
	}
}

// A key that was pasted where its reference belongs must not show up anywhere.
func TestPastedKeyIsNotQuoted(t *testing.T) {
	const key = "sk-pasted-0123456789"
	const agent = "agents:\n  a:\n    harness: claude\n    "
	for _, value := range []string{
		"api_key: " + key, "api_key: [" + key + "]", "api_key: {env: " + key + "}", "api_key: {file: " + key + "}",
		"api_key: {command: " + key + "}", "api_key: {" + key + ": x}", "api_key: {value: " + key + "}",
		"api_key: *" + key, "api_key: &" + key + " x", "api_key: " + key + ": x", "api_key: {env: " + key + ", env: " + key + "}",
		"api_key: {env: {" + key + ": 1}}", "base_url: https://u:" + key + "@x", "api_key: \"" + key,
	} {
		c, err := load(t, agent+value+"\n")
		if err == nil {
			t.Errorf("%q was accepted: %+v", value, c)
		} else if strings.Contains(err.Error(), key) {
			t.Errorf("%q: %v", value, err)
		}
	}
	if _, err := load(t, "tasks: {token: "+key+"}\n"); err == nil || strings.Contains(err.Error(), key) {
		t.Errorf("%v", err)
	}
}

// Many keys look like the name of a variable, so one pasted under env passes the check.
func TestTheNameOfAVariableIsNotLogged(t *testing.T) {
	const key = "sk_pasted_0123456789"
	c := loaded(t, "agents:\n  a:\n    harness: claude\n    api_key: {env: "+key+"}\n")
	_, err := c.Resolve(context.Background(), "a")
	if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "agents.a.api_key") {
		t.Fatal(err)
	}
	agent, _ := c.Agent("a")
	if shown := fmt.Sprintf("%v %+v %#v", agent.APIKey, *agent.APIKey, agent.APIKey); strings.Contains(shown, key) {
		t.Fatal(shown)
	}
}

// How long after the last input a page still counts as looked at.
func TestTheMinutesOfWhatCountsAsSeen(t *testing.T) {
	for text, want := range map[string]int{"": 5, "alerts: {seen_within_minutes: 0}\n": 0, "alerts: {seen_within_minutes: 1440}\n": 1440} {
		c, err := parsed(t, text)
		if err != nil || c.Alerts.SeenWithinMinutes != want || c.Settings().Alerts.SeenWithinMinutes != want {
			t.Errorf("%q: %v %+v", text, err, c)
		}
	}
	for _, value := range []string{"-1", "1441", "1.5", "soon", "true", `"5"`, "[5]"} {
		_, err := parsed(t, "alerts: {seen_within_minutes: "+value+"}\n")
		if err == nil || !strings.Contains(err.Error(), "alerts.seen_within_minutes: needs a whole number of minutes from 0 to 1440") {
			t.Errorf("%s: %v", value, err)
		}
	}
}

func TestNamesTellsAConfiguredAgentFromABuiltInOne(t *testing.T) {
	for content, want := range map[string][2]bool{
		"": {false, false}, "listen: 127.0.0.1:7272\n": {false, false}, "default_agent: codex\n": {false, true},
		"agents:\n  claude: {harness: claude}\n": {true, false},
	} {
		c := loaded(t, content)
		if got := [2]bool{c.Names("claude"), c.Names("codex")}; got != want {
			t.Errorf("%q: %v", content, got)
		}
	}
}

// A folder was once a group. A file that still says so loads, and it counts for nothing.
func TestOldGroupByFolderIsIgnored(t *testing.T) {
	c := loaded(t, "group_by: [folder, ticket, folder]\n")
	if !slices.Equal(c.GroupBy, []string{"ticket"}) {
		t.Errorf("group %v", c.GroupBy)
	}
}
