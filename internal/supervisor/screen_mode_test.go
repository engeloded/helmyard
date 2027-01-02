package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
)

// Each way an agent starts goes through argv and env.
func TestAgentsStartOnTheNormalScreen(t *testing.T) {
	for _, tc := range []struct {
		name        string
		normal      bool
		env         map[string]string
		login       string
		unset       []string
		config      string // Codex's config.toml and Claude's settings.json
		want        bool
		wantPassed  string // the variable Claude gets, "-" for none
		onlyOfAgent string
	}{
		{name: "by default", normal: true, want: true, wantPassed: "1"},
		{name: "left to the agent", wantPassed: "-"},
		{name: "the user's variable", normal: true, env: map[string]string{harness.ClaudeNormalScreen: "0"}, wantPassed: "0", onlyOfAgent: "claude"},
		{name: "the login shell's", normal: true, login: "0", wantPassed: "-", onlyOfAgent: "claude"},
		{name: "one that the agent does not get", normal: true, login: "0", unset: []string{harness.ClaudeNormalScreen}, wantPassed: "1", want: true, onlyOfAgent: "claude"},
		{name: "the agent's configuration", normal: true, config: "chosen", wantPassed: "-"},
	} {
		for _, name := range []string{"plain-claude", "plain-codex"} {
			if tc.onlyOfAgent != "" && name != "plain-"+tc.onlyOfAgent {
				continue
			}
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				r := newRig(t)
				r.cfg.NormalScreen = tc.normal
				if tc.login != "" {
					r.login.Store(&loginState{env: map[string]string{harness.ClaudeNormalScreen: tc.login}})
				}
				spec := r.agents[name]
				spec.Env, spec.Unset = tc.env, tc.unset
				r.agents[name] = spec
				if tc.config != "" {
					for file, text := range map[string]string{".claude/settings.json": `{"tui":"fullscreen"}`, ".codex/config.toml": "[tui]\nalternate_screen = \"always\"\n"} {
						path := filepath.Join(r.dir, file)
						if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				row, argv, err := r.prepare(t.Context(), r.request(name))
				if err != nil {
					t.Fatal(err)
				}
				env, _ := r.env(spec, row, "run")
				if name == "plain-codex" {
					if got := slices.Contains(argv, `tui.alternate_screen="never"`); got != tc.want {
						t.Errorf("argv %q", argv)
					}
					if _, set := env[harness.ClaudeNormalScreen]; set {
						t.Error("Codex got Claude's variable")
					}
					return
				}
				got, set := env[harness.ClaudeNormalScreen]
				if !set {
					got = "-"
				}
				if got != tc.wantPassed {
					t.Errorf("Claude gets %q", got)
				}
			})
		}
	}
}

// A resumed session and one that is restarted with another model start as a new one does.
func TestNormalScreenOfEveryStart(t *testing.T) {
	r := newRig(t)
	r.cfg.NormalScreen = true
	row := r.launched(r.request("plain-codex"))
	r.started(1)
	check := func(what string) {
		t.Helper()
		if argv := r.run(row.ID).Argv; !slices.Contains(argv, `tui.alternate_screen="never"`) {
			t.Errorf("%s: %q", what, argv)
		}
	}
	check("launch")
	r.reconcile()
	r.killed(row.ID)
	r.resumed(row.ID)
	r.started(2)
	check("resume")
	row = r.row(row.ID)
	if _, err := r.Supervisor.restart(context.Background(), row, restartWith{model: "big", mode: row.PermissionMode}); err != nil {
		t.Fatal(err)
	}
	r.started(3)
	check("restart")
}
