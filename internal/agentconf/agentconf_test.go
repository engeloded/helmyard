package agentconf

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	cl = store.HarnessClaude
	cx = store.HarnessCodex
)

const claudeSettings = `{
    "zeta":   [1,2],
    "model": "opus",
    "env": {"MY_TOKEN": "sk-SECRETSECRETSECRET", "CLAUDE_CODE_SUBAGENT_MODEL": "haiku"},
    "permissions": {"allow": ["Bash(ls)"], "deny": ["Read(.env)"], "defaultMode": "plan"},
    "modelSettings": {"claude-opus-5-6": {"effortLevel": "high", "autoCompactWindow": "auto"}}
}
`

const codexConfig = `# mine
model = "gpt-big"   # why
notify = ["SECRET"]

[agents]
enabled = true # helpers

[mcp_servers.docs]
url = "https://user:SECRET@docs.example/SECRET?k=SECRET"

[mcp_servers.local]
command = "npx"
args = ["-y", "SECRET"]
`

const claudeState = `{"other": "SECRET", "mcpServers": {"files": {"command": "/usr/bin/files", "args": ["SECRET"], "env": {"K": "SECRET"}}}}`

type rig struct {
	*testing.T
	home string
	s    *Service
}

// newRig has both agents, faked, in a home of its own. SESSIONBAY_REAL_CLAUDE and SESSIONBAY_REAL_CODEX
// name real programs to try instead, in that home too.
func newRig(t *testing.T) rig {
	t.Helper()
	home := t.TempDir()
	r := rig{t, home, nil}
	r.put(".claude/settings.json", claudeSettings)
	r.put(".claude.json", claudeState)
	r.put(".codex/config.toml", codexConfig)
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + home}
	program := func(variable, fake string) string {
		if real := os.Getenv(variable); real != "" {
			return real
		}
		path, err := filepath.Abs(fake)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	claude := program("SESSIONBAY_REAL_CLAUDE", "testdata/fake-claude.py")
	codex := program("SESSIONBAY_REAL_CODEX", "../hooks/testdata/fake-codex.py")
	r.s = &Service{
		Files:       []hooks.File{{Harness: cl, Path: filepath.Join(home, ".claude", "settings.json")}, {Harness: cx, Path: filepath.Join(home, ".codex", "hooks.json")}},
		ClaudeState: filepath.Join(home, ".claude.json"),
		Claude:      func() (Claude, error) { return Claude{claude, env}, nil },
		Codex:       func() (hooks.Codex, error) { return hooks.Codex{Program: codex, Env: env}, nil },
		Models:      func(_ context.Context, h store.Harness) ([]harness.Model, error) { return offered[h], nil },
	}
	return r
}

var levels = []string{"low", "medium", "high", "xhigh", "max"}

// offered is what the catalog has.
var offered = map[store.Harness][]harness.Model{
	cl: {
		{ID: "default", Name: "Default", Description: "The default.", Resolved: "claude-opus-5-6", Efforts: levels},
		{ID: "opus", Name: "Opus", Runs: "Opus 5.6", Description: "Complex work.", Resolved: "claude-opus-5-6", Efforts: levels},
		{ID: "haiku", Name: "Haiku", Description: "Quick answers.", Resolved: "claude-haiku-5-5", Efforts: levels},
	},
	cx: {{ID: "gpt-big", Name: "GPT Big", Description: "Large.", Efforts: []string{"low", "high"}}},
}

// Behind a gateway a saved alias still stands for a model, and one that only the gateway has takes no effort.
func TestEffortBehindAGateway(t *testing.T) {
	r := newRig(t)
	r.s.Models = func(context.Context, store.Harness) ([]harness.Model, error) {
		return []harness.Model{
			{ID: "opus", Name: "Opus", Resolved: "claude-opus-5-6", Efforts: levels, Unlisted: true},
			{ID: "claude-sonnet-5-5", Name: "Sonnet 5.5"}, {ID: "team/fast-1", Name: "Fast One"},
		}, nil
	}
	models := r.s.Read(t.Context())[0].Models
	if !models[0].Unlisted || models[0].NoEffort || models[1].NoEffort || !models[2].NoEffort {
		t.Errorf("%+v", models)
	}
	r.save(Changes{cl: {Set: map[string]any{idEffort: "low"}}}) // the saved model is opus
	if got := r.s.Read(t.Context())[0].Values[idEffort]; got != "low" {
		t.Errorf("effort %v", got)
	}
	r.save(Changes{cl: {Set: map[string]any{idModel: "team/fast-1"}}})
}

// Without a catalog the settings are there all the same, and a model can be typed.
func TestNoCatalog(t *testing.T) {
	r := newRig(t)
	r.s.Models = func(context.Context, store.Harness) ([]harness.Model, error) { return nil, errors.New("no answer") }
	for _, a := range r.s.Read(context.Background()) {
		if a.Problem != "" || a.Models == nil || len(a.Models) > 0 || a.Values[idModel] == nil {
			t.Errorf("%+v", a)
		}
	}
}

func (r rig) path(name string) string { return filepath.Join(r.home, name) }

func (r rig) put(name, text string) {
	r.Helper()
	if err := os.MkdirAll(filepath.Dir(r.path(name)), 0o700); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(r.path(name), []byte(text), 0o600); err != nil {
		r.Fatal(err)
	}
}

func (r rig) get(name string) string {
	r.Helper()
	raw, err := os.ReadFile(r.path(name))
	if err != nil {
		r.Fatal(err)
	}
	return string(raw)
}

func (r rig) save(changes Changes) Plan {
	r.Helper()
	plan, err := r.s.Preview(context.Background(), changes)
	if err != nil {
		r.Fatal(err)
	}
	if err := r.s.Save(context.Background(), changes, plan.ID); err != nil {
		r.Fatal(err)
	}
	return plan
}

func (r rig) refused(changes Changes, want string) {
	r.Helper()
	var bad *Invalid
	if _, err := r.s.Preview(context.Background(), changes); !errors.As(err, &bad) || !strings.Contains(err.Error(), want) {
		r.Errorf("%+v: %v, want %q", changes, err, want)
	}
}

func set(h store.Harness, id string, value any) Changes {
	return Changes{h: {Set: map[string]any{id: value}}}
}

func (r rig) agent(h store.Harness) Agent {
	all := r.s.Read(context.Background())
	return all[slices.IndexFunc(all, func(a Agent) bool { return a.Harness == h })]
}

func TestReadShowsTheSettingsAndNoSecret(t *testing.T) {
	r := newRig(t)
	r.put(".claude/CLAUDE.md", "Be brief.\n")
	r.put(".codex/AGENTS.md", "key: sk-SECRETSECRETSECRET\n")
	all := r.s.Read(context.Background())
	raw, err := json.Marshal(all)
	if err != nil || strings.Contains(string(raw), "SECRET") {
		t.Fatal(string(raw), err)
	}
	claude, codex := all[0], all[1]
	if want := map[string]any{idModel: "opus", idEffort: "high", "subagent_model": "haiku", "permissions": "plan"}; !reflect.DeepEqual(claude.Values, want) {
		t.Error(claude.Values)
	}
	if want := map[string]any{idModel: "gpt-big", idSubagents: true}; !reflect.DeepEqual(codex.Values, want) {
		t.Error(codex.Values, codex.Problem)
	}
	if want := []Server{{Name: "files", On: true, Target: "files"}}; !reflect.DeepEqual(claude.MCP, want) {
		t.Error(claude.MCP)
	}
	if want := []Server{{Name: "docs", On: true, Target: "docs.example"}, {Name: "local", On: true, Target: "npx"}}; !reflect.DeepEqual(codex.MCP, want) {
		t.Error(codex.MCP)
	}
	if claude.Instructions.Text != "Be brief.\n" || codex.Instructions.Withheld == "" {
		t.Error(claude.Instructions, codex.Instructions)
	}
	if len(claude.Models) < 2 || claude.Models[1].Runs != "Opus 5.6" || !slices.Equal(claude.Models[1].Efforts, levels) || len(codex.Models) == 0 {
		t.Error(claude.Models, codex.Models)
	}
	if r.get(".claude/settings.json") != claudeSettings || r.get(".codex/config.toml") != codexConfig {
		t.Error("a look changed a file")
	}
}

func TestSaveChangesOnlyWhatWasChosen(t *testing.T) {
	r := newRig(t)
	plan := r.save(Changes{
		cl: {Set: map[string]any{idModel: "haiku", idEffort: "low", idSubagents: false, "permissions": nil, idSandbox: "true"}},
		cx: {Set: map[string]any{idModel: "gpt-new", idSubagents: false, "codex_threads": 3.0}},
	})
	want := []string{
		`model: "opus" → "haiku"`, `modelSettings.claude-haiku-5-5.effortLevel: not set → "low"`, "permissions.deny: add Agent",
		`permissions.defaultMode: "plan" → not set`, "sandbox.enabled: not set → true",
	}
	if len(plan.Files) != 2 || !slices.Equal(plan.Files[0].Lines, want) {
		t.Errorf("%+v", plan)
	}
	text := r.get(".claude/settings.json")
	for _, kept := range []string{"{\n    \"zeta\":   [1,2],\n", `"MY_TOKEN": "sk-SECRETSECRETSECRET"`, `"claude-opus-5-6": {"effortLevel": "high", "autoCompactWindow": "auto"}`, `["Read(.env)","Agent"]`} {
		if !strings.Contains(text, kept) {
			t.Errorf("no %s in %s", kept, text)
		}
	}
	toml := r.get(".codex/config.toml")
	for _, kept := range []string{"# mine\nmodel = \"gpt-new\"   # why\n", "enabled = false # helpers", `args = ["-y", "SECRET"]`, "max_concurrent_threads_per_session = 3"} {
		if !strings.Contains(toml, kept) {
			t.Errorf("no %s in %s", kept, toml)
		}
	}
	for name, before := range map[string]string{".claude/settings.json": claudeSettings, ".codex/config.toml": codexConfig} {
		backups, _ := filepath.Glob(r.path(name) + ".bak.*")
		if len(backups) != 1 {
			t.Fatal(name, backups)
		}
		if raw, _ := os.ReadFile(backups[0]); string(raw) != before {
			t.Error(name, "the backup is another")
		}
	}
	// And back again.
	r.save(Changes{cl: {Set: map[string]any{idSubagents: true}}, cx: {Set: map[string]any{idSubagents: nil}}})
	if text := r.get(".claude/settings.json"); !strings.Contains(text, `["Read(.env)"]`) {
		t.Error(text)
	}
	if r.agent(cx).Values[idSubagents] != nil {
		t.Error(r.get(".codex/config.toml"))
	}
	if plan, err := r.s.Preview(context.Background(), set(cl, idModel, "haiku")); err != nil || len(plan.Files) != 0 {
		t.Error("nothing differs", plan, err)
	}
}

func TestSaveRefusesWhatTheUserWasNotShown(t *testing.T) {
	ctx := context.Background()
	// Codex goes by what the file says, and merges with a mere change of its spaces.
	more := map[store.Harness]string{cl: "\n", cx: "\n[tui]\nanimations = false\n"}
	for h, name := range map[store.Harness]string{cl: ".claude/settings.json", cx: ".codex/config.toml"} {
		r := newRig(t)
		change := set(h, idModel, "other")
		plan, err := r.s.Preview(ctx, change)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.s.Save(ctx, set(h, idModel, "third"), plan.ID); !errors.Is(err, ErrChanged) {
			t.Error("another change", err)
		}
		later := r.get(name) + more[h]
		r.put(name, later)
		if err := r.s.Save(ctx, change, plan.ID); !errors.Is(err, ErrChanged) || r.get(name) != later {
			t.Error("another file", err)
		}
	}
	// It changes between the look and the write.
	r := newRig(t)
	for _, h := range []store.Harness{cl, cx} {
		steps, err := r.s.steps(ctx, set(h, idModel, "other"))
		if err != nil {
			t.Fatal(err)
		}
		name := map[store.Harness]string{cl: ".claude/settings.json", cx: ".codex/config.toml"}[h]
		later := r.get(name) + more[h]
		r.put(name, later)
		if err := steps[0].apply(ctx); !errors.Is(err, ErrChanged) || r.get(name) != later {
			t.Error(h, err)
		}
	}
}

func TestValuesThatAreRefused(t *testing.T) {
	r := newRig(t)
	for _, bad := range []struct {
		h     store.Harness
		id    string
		value any
	}{
		{cl, idEffort, "max"}, {cl, idSubagents, "false"}, {cl, "permissions", "never"}, {cl, idModel, "-x"}, {cl, idModel, "a\nb"},
		{cl, "claude_language", "sk-SECRETSECRETSECRET"}, {cx, "codex_threads", 0.0}, {cx, "codex_threads", 1.5}, {cx, idSandbox, "true"}, {cx, idEffort, "A b"},
	} {
		r.refused(set(bad.h, bad.id, bad.value), "needs")
	}
	r.refused(set(cl, "codex_web", "live"), "no such setting")
	r.refused(set(cl, "hooks", nil), "no such setting")
	r.refused(set(store.HarnessShell, idModel, "x"), "not on this machine")
	r.s.Found = func(h store.Harness) bool { return h == cx }
	r.refused(set(cl, idModel, "x"), "not on this machine")
	if all := r.s.Read(context.Background()); len(all) != 1 || all[0].Harness != cx {
		t.Error(all)
	}
}

func TestValuesOfAnotherShapeStayByHand(t *testing.T) {
	r := newRig(t)
	r.put(".claude/settings.json", `{"model": {"SECRET": 1}, "env": "SECRET", "permissions": {"deny": "SECRET", "defaultMode": "manual"}, "effortLevel": "low"}`)
	r.put(".codex/config.toml", "default_permissions = \":workspace\"\n[approval_policy.granular]\nsandbox_approval = true\nrules = true\nmcp_elicitations = true\n")
	claude, codex := r.agent(cl), r.agent(cx)
	for _, id := range []string{idModel, "subagent_model", idSubagents} {
		if claude.ByHand[id] == "" {
			t.Error(id, claude.ByHand)
		}
	}
	if claude.Values["permissions"] != "default" || len(claude.Notes) != 1 {
		t.Error(claude.Values, claude.Notes)
	}
	if codex.ByHand["permissions"] == "" || codex.ByHand[idSandbox] == "" {
		t.Error(codex.ByHand, codex.Problem)
	}
	r.refused(set(cl, idSubagents, false), "in the file")
	r.refused(set(cx, "permissions", "never"), "in the file")
}

func TestFilesThatCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.put(".claude/settings.json", `{"SECRET": `)
	r.put(".codex/config.toml", "a = 1\nSECRET = = 2\n")
	for _, h := range []store.Harness{cl, cx} {
		if a := r.agent(h); a.Problem == "" || strings.Contains(a.Problem, "SECRET") {
			t.Error(h, a.Problem)
		}
		r.refused(set(h, idModel, "x"), "cannot")
	}
	if !strings.Contains(r.agent(cx).Problem, "line 2") {
		t.Error(r.agent(cx).Problem)
	}
}

func TestAgentsThatNeverRan(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{".claude", ".codex", ".claude.json"} {
		if err := os.RemoveAll(r.path(name)); err != nil {
			t.Fatal(err)
		}
	}
	if a := r.agent(cx); a.Problem != "" || len(a.Values) != 0 {
		t.Error(a)
	}
	if _, err := os.Stat(r.path(".codex")); err == nil {
		t.Error("a look made the folder")
	}
	r.save(Changes{
		cl: {Set: map[string]any{idModel: "opus"}, Instructions: &NewText{Text: "Hi\n", Revision: "none"}},
		cx: {Set: map[string]any{idModel: "m"}},
	})
	if r.agent(cl).Values[idModel] != "opus" || r.agent(cx).Values[idModel] != "m" || r.get(".claude/CLAUDE.md") != "Hi\n" {
		t.Error("not written")
	}
}

func TestLinksStayLinks(t *testing.T) {
	r := newRig(t)
	r.put("dotfiles/settings.json", `{}`)
	r.put("dotfiles/rules.md", "one\ntwo\n")
	for link, target := range map[string]string{".claude/settings.json": "settings.json", ".claude/CLAUDE.md": "rules.md", ".codex/AGENTS.md": "rules.md"} {
		_ = os.Remove(r.path(link))
		if err := os.Symlink(r.path("dotfiles/"+target), r.path(link)); err != nil {
			t.Fatal(err)
		}
	}
	revision := r.agent(cl).Instructions.Revision
	text := func(s string) Change { return Change{Instructions: &NewText{Text: s, Revision: revision}} }
	r.refused(Changes{cl: text("a"), cx: text("b")}, "two texts")
	plan := r.save(Changes{cl: text("one\n2\n"), cx: text("one\n2\n")})
	if len(plan.Files) != 1 || !slices.Equal(plan.Files[0].Lines, []string{"- two", "+ 2"}) {
		t.Error(plan)
	}
	r.save(set(cl, idModel, "opus"))
	if r.get("dotfiles/rules.md") != "one\n2\n" || !strings.Contains(r.get("dotfiles/settings.json"), "opus") {
		t.Error("the targets are not changed")
	}
	for _, link := range []string{".claude/settings.json", ".codex/AGENTS.md"} {
		if _, err := os.Readlink(r.path(link)); err != nil {
			t.Error(err)
		}
	}
}

func TestInstructions(t *testing.T) {
	r := newRig(t)
	r.put(".codex/AGENTS.md", "base\n")
	r.put(".codex/AGENTS.override.md", " \n")
	if at := r.agent(cx).Instructions; filepath.Base(at.Path) != "AGENTS.md" || at.Text != "base\n" {
		t.Error(at)
	}
	r.put(".codex/AGENTS.override.md", "now\n")
	if at := r.agent(cx).Instructions; filepath.Base(at.Path) != "AGENTS.override.md" {
		t.Error(at)
	}
	r.refused(Changes{cl: {Instructions: &NewText{Text: "token: abcdefghijklmnop1234", Revision: "none"}}}, "seems to hold a key")
	if _, err := r.s.Preview(context.Background(), Changes{cx: {Instructions: &NewText{Text: "x", Revision: "none"}}}); !errors.Is(err, ErrChanged) {
		t.Error(err)
	}
	for range keptBackups + 3 {
		r.save(Changes{cx: {Instructions: &NewText{Text: r.agent(cx).Instructions.Text + "x\n", Revision: r.agent(cx).Instructions.Revision}}})
	}
	if backups, _ := filepath.Glob(r.path(".codex/AGENTS.override.md.bak.*")); len(backups) != keptBackups {
		t.Error(len(backups))
	}
}

func TestServers(t *testing.T) {
	r := newRig(t)
	add := []ServerChange{{Name: "web", Do: "add", URL: "https://mcp.example/v1", Variable: "WEB_KEY"}, {Name: "run", Do: "add", Command: []string{"npx", "-y", "@a/b"}, Variable: "RUN_KEY"}}
	plan := r.save(Changes{
		cl: {MCP: append([]ServerChange{{Name: "files", Do: "off"}}, add...)},
		cx: {MCP: append([]ServerChange{{Name: "docs", Do: "off"}, {Name: "local", Do: "remove"}}, add...)},
	})
	if len(plan.Files) != 4 || len(plan.Files[3].Risks) != 1 {
		t.Errorf("%+v", plan)
	}
	if text := r.get(".claude/settings.json"); !strings.Contains(text, `"serverName": "files"`) || !strings.Contains(text, `"zeta":   [1,2]`) {
		t.Error(text)
	}
	var state struct {
		Other string                    `json:"other"`
		MCP   map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(r.get(".claude.json")), &state); err != nil || state.Other != "SECRET" || len(state.MCP) != 3 {
		t.Fatal(state, err)
	}
	if got := show(state.MCP["web"]["headers"]) + show(state.MCP["run"]["env"]); got != `{"Authorization":"Bearer ${WEB_KEY}"}{"RUN_KEY":"${RUN_KEY}"}` {
		t.Error(got)
	}
	toml := r.get(".codex/config.toml")
	if strings.Contains(toml, "mcp_servers.local") || !strings.Contains(toml, `bearer_token_env_var = "WEB_KEY"`) || !strings.Contains(toml, `env_vars = ["RUN_KEY"]`) {
		t.Error(toml)
	}
	if got := r.agent(cx).MCP; len(got) != 3 || got[0].On || !got[1].On {
		t.Error(got)
	}
	// A server that goes takes its block along.
	r.save(Changes{cl: {MCP: []ServerChange{{Name: "files", Do: "remove"}, {Name: "web", Do: "off"}}}, cx: {MCP: []ServerChange{{Name: "docs", Do: "on"}}}})
	if text := r.get(".claude/settings.json"); strings.Contains(text, "files") || !strings.Contains(text, `"serverName": "web"`) {
		t.Error(text)
	}
	if got := r.agent(cx).MCP; !got[0].On {
		t.Error(got)
	}
}

func TestServersThatAreRefused(t *testing.T) {
	r := newRig(t)
	for _, bad := range []struct {
		change ServerChange
		want   string
	}{
		{ServerChange{Name: "files", Do: "add", URL: "https://x"}, "already"},
		{ServerChange{Name: "nope", Do: "remove"}, "no MCP server"},
		{ServerChange{Name: "a b", Do: "add", URL: "https://x"}, "letters"},
		{ServerChange{Name: "--x", Do: "add", URL: "https://x"}, "letters"},
		{ServerChange{Name: "files", Do: "delete"}, "added, removed"},
		{ServerChange{Name: "n", Do: "add"}, "an address or a command"},
		{ServerChange{Name: "n", Do: "add", URL: "file:///x"}, "https://"},
		{ServerChange{Name: "n", Do: "add", URL: "https://me:pw@x"}, "hold a key"},
		{ServerChange{Name: "n", Do: "add", URL: "https://x/s/abcdef0123456789abcdef/mcp"}, "hold a key"},
		{ServerChange{Name: "n", Do: "add", URL: "https://x/?key=abcdefg"}, "hold a key"},
		{ServerChange{Name: "n", Do: "add", Command: []string{"x", "--api-key", "abcdefg"}}, "hold a key"},
		{ServerChange{Name: "n", Do: "add", Command: []string{"env", "MY_TOKEN=abcdefg", "x"}}, "hold a key"},
		{ServerChange{Name: "n", Do: "add", Command: []string{"x"}, Variable: "sk-abc"}, "name the variable"},
	} {
		r.refused(Changes{cl: {MCP: []ServerChange{bad.change}}}, bad.want)
	}
	fine := ServerChange{Name: "n", Do: "add", Command: []string{"npx", "-y", "@scope/token-server", "--token-file", "/home/me/file", "--key", "$MY_KEY"}}
	if err := fine.check(); err != nil {
		t.Error(err)
	}
}

func TestCodexThatRefuses(t *testing.T) {
	if os.Getenv("SESSIONBAY_REAL_CODEX") != "" {
		t.Skip("only the fake one can be told to")
	}
	r := newRig(t)
	r.put(".codex/fake-mode", "strict")
	plan, err := r.s.Preview(context.Background(), set(cx, idModel, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Save(context.Background(), set(cx, idModel, "x"), plan.ID); err == nil || strings.Contains(err.Error(), "SECRET") || r.get(".codex/config.toml") != codexConfig {
		t.Error(err)
	}
}
