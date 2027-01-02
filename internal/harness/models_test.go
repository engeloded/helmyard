package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

var styles = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// modelScreens are recorded from Claude 2.1.358 and Codex 0.180.0.
func modelScreens(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "model_screens.txt"))
	if err != nil {
		t.Fatal(err)
	}
	screens := map[string][]string{}
	for _, screen := range strings.Split(string(raw), "=== ")[1:] {
		head, text, _ := strings.Cut(styles.ReplaceAllString(screen, ""), "\n")
		screens[strings.Fields(head)[0]] = strings.Split(strings.TrimRight(text, "\n"), "\n")
	}
	return screens
}

func TestModelName(t *testing.T) {
	for id, want := range map[string]string{
		"claude-opus-5-6": "Opus 5.6", "claude-haiku-4-5-20251001": "Haiku 4.5", "claude-sonnet-5": "Sonnet 5", "claude-opus-4-6[1m]": "Opus 4.6", "Sonnet 4.6 (1M context)": "Sonnet 4.6",
		"glm-5.3[1m]": "Glm 5.3", "Opus 5.6": "Opus 5.6",
		"gpt-6.2-sol": "GPT-6.2 Sol", "GPT-6.2-Sol": "GPT-6.2 Sol", "GPT-6 Astra": "GPT-6 Astra", "kimi-k3": "Kimi K3", "": "",
	} {
		if got := ModelName(id); got != want {
			t.Errorf("%q: %q, want %q", id, got, want)
		}
	}
}

func TestReadModels(t *testing.T) {
	claude, found, err := readClaudeModels([]byte(`{"type":"control_response","response":{"request_id":"commands","response":{"models":[{"value":"default","resolvedModel":"claude-opus-5-6","displayName":"Default (recommended)","description":"Opus 5.6 · For complex work","supportedEffortLevels":["low","high"]}]}}}`))
	if want := []Model{{ID: "default", Name: "Default (recommended)", Description: "Opus 5.6 · For complex work", Runs: "Opus 5.6", Resolved: "claude-opus-5-6", Window: WindowUsual, Efforts: []string{"low", "high"}}}; err != nil || !found || !reflect.DeepEqual(claude, want) {
		t.Errorf("claude: %+v %t %v", claude, found, err)
	}
	codex, found, err := readCodexModels([]byte(`{"id":2,"result":{"data":[{"model":"gpt-6.2-sol","displayName":"GPT-6.2-Sol","description":"Fast","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"xhigh"}]},{"model":"secret","hidden":true}]}}`))
	if want := []Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Description: "Fast", Runs: "GPT-6.2 Sol", Efforts: []string{"low", "xhigh"}}}; err != nil || !found || !reflect.DeepEqual(codex, want) {
		t.Errorf("codex: %+v %t %v", codex, found, err)
	}
	for name, read := range map[string]func([]byte) ([]Model, bool, error){"claude": readClaudeModels, "codex": readCodexModels} {
		if _, found, err := read([]byte(`{"type":"system","id":1}`)); found || err != nil {
			t.Errorf("%s: another line: %t %v", name, found, err)
		}
		if _, _, err := read([]byte(`oops`)); err == nil {
			t.Errorf("%s: nonsense", name)
		}
	}
}

func TestClaudeContextLimit(t *testing.T) {
	said := func(fields string) string {
		return `{"type":"control_response","response":{"request_id":"context","response":{` + fields + `}}}`
	}
	early := said(`"maxTokens":1000000,"autocompactSource":"model-default","autoCompactThreshold":967000,"isAutoCompactEnabled":true`)
	for _, tc := range []struct {
		name  string
		lines []string
		want  ContextLimit
	}{
		{"the smaller window of a session with a screen, known a moment later", []string{early, said(`"maxTokens":1000000,"autoWindowAhead":400000,"autocompactSource":"model-default","autoCompactThreshold":967000,"isAutoCompactEnabled":true`)}, ContextLimit{Limit: 367_000, Compacts: true}},
		{"a model without one", []string{said(`"maxTokens":200000,"autocompactSource":"model-default","autoCompactThreshold":167000,"isAutoCompactEnabled":true`)}, ContextLimit{Limit: 167_000, Compacts: true, HasLarger: true}},
		{"no summing up", []string{said(`"maxTokens":1000000,"autocompactSource":"auto","isAutoCompactEnabled":false`)}, ContextLimit{Limit: 1_000_000, Compacts: false}},
		{"a model that Claude does not know", []string{said(`"maxTokens":1000000,"autocompactSource":"unknown-model","autoCompactThreshold":967000,"isAutoCompactEnabled":true`)}, ContextLimit{}},
	} {
		query := claudeLimit("x")
		// "set_model" would send a message to the model.
		if n := len(query.Argv); query.Argv[n-2] != "--model" || query.Argv[n-1] != "x" || strings.Contains(query.Input, "set_model") || !slices.Contains(query.Argv, claudeOffline) {
			t.Fatal(query.Argv, query.Input)
		}
		for i, line := range tc.lines {
			got, found, err := query.Read([]byte(line))
			if last := i == len(tc.lines)-1; err != nil || found != last || got != tc.want && last {
				t.Errorf("%s: line %d: %+v %t %v", tc.name, i, got, found, err)
			}
		}
	}
	if _, _, err := claudeLimit("x").Read([]byte(`{"type":"control_response","response":{"request_id":"context","error":"no such model"}}`)); err == nil {
		t.Error("a model that it does not have")
	}
}

func TestNextModelKey(t *testing.T) {
	screens := modelScreens(t)
	efforts := []string{"low", "medium", "high", "xhigh", "max"}
	claude := func(name, says string) Model { return Model{Name: name, Description: says, Efforts: efforts} }
	haiku, sonnet := claude("Haiku 5.5", "Fastest for quick answers"), claude("Sonnet 5.6", "Most efficient for simpler tasks")
	sol := Model{Name: "GPT-6.2 Sol", Description: "Fast, go-to model for coding and everyday work.", Efforts: append(efforts, "ultra")}
	terra := Model{Name: "GPT-6.1 Terra", Description: "Efficient model that excels at visual understanding and computer use.", Efforts: efforts}
	luna := Model{Name: "GPT-5.6 Luna", Description: "Legacy fast model for simpler tasks.", Efforts: efforts}
	old := Model{Name: "GPT-5.5", Description: "Legacy coding model.", Efforts: efforts}
	astra := Model{Name: "GPT-6.2 Astra", Efforts: efforts}
	latest := claude("Sonnet", "Sonnet 5.6 · Most efficient for simpler tasks · $2/$10 per Mtok")
	byDefault := claude("Default (recommended)", "Use the default model (currently Opus 5.6) · $4/$20 per Mtok")
	for _, tc := range []struct {
		screen string
		want   ModelChoice
		key    string
	}{
		{"claude-models", ModelChoice{Model: haiku}, "s"},
		{"claude-models", ModelChoice{Model: haiku, Effort: "medium"}, "s"},
		{"claude-models", ModelChoice{Model: haiku, Effort: "max"}, "Right"},
		{"claude-models", ModelChoice{Model: haiku, Effort: "low"}, "Left"},
		{"claude-models", ModelChoice{Model: haiku, Effort: "ultra"}, ""},
		{"claude-models", ModelChoice{Model: sonnet}, "Up"},
		{"claude-models", ModelChoice{Model: claude("Default (recommended)", "Opus 5.6 · For complex work and everyday tasks")}, "Up"},
		{"claude-models", ModelChoice{Model: claude("Opus 5", "For complex work and everyday tasks")}, "Down"},
		{"claude-more", ModelChoice{Model: claude("Opus 5", "For complex work and everyday tasks")}, "Enter"},
		{"claude-more", ModelChoice{Model: haiku}, "Up"},
		{"claude-more-open", ModelChoice{Model: claude("Opus 5", "For complex work and everyday tasks")}, "Down"},
		{"claude-more-open", ModelChoice{Model: haiku}, "Up"},
		{"claude-models-45x20", ModelChoice{Model: haiku}, "s"},
		{"claude-models-45x20", ModelChoice{Model: haiku, Effort: "high"}, "Right"},
		{"claude-models-45x20", ModelChoice{Model: sonnet}, "Up"},
		{"claude-more-45x20", ModelChoice{Model: claude("Fable 5.1", "For your toughest challenges")}, "s"},
		{"claude-glm", ModelChoice{Model: claude("glm-5-air", "Custom Haiku model")}, "s"},
		{"claude-glm", ModelChoice{Model: claude("glm-5.3", "Custom Opus model")}, "Up"},
		{"claude-glm", ModelChoice{Model: claude("glm-5.3", "")}, "Down"}, // which of the two is not known
		{"claude-switch", ModelChoice{Model: sonnet}, "Enter"},
		{"claude-box", ModelChoice{Model: sonnet}, ""},

		{"codex-models", ModelChoice{Model: sol}, "Enter"},
		{"codex-models", ModelChoice{Model: Model{Name: sol.Name, Description: sol.Description, Efforts: []string{"high"}}}, ""},
		{"codex-models", ModelChoice{Model: terra}, "Down"},
		{"codex-models", ModelChoice{Model: Model{Name: "GPT-5.6 Luna", Efforts: efforts}}, "Down"},
		{"codex-models-45x20", ModelChoice{Model: sol}, "Enter"},
		{"codex-models-scrolled", ModelChoice{Model: sol}, "Down"},
		{"codex-efforts", ModelChoice{Model: sol}, "s"},
		{"codex-efforts", ModelChoice{Model: sol, Effort: "xhigh"}, "s"},
		{"codex-efforts", ModelChoice{Model: sol, Effort: "low"}, "Up"},
		{"codex-efforts", ModelChoice{Model: sol, Effort: "ultra"}, "Down"},
		{"codex-efforts", ModelChoice{Model: terra}, ""},
		{"codex-efforts-again", ModelChoice{Model: sol}, "Enter"},
		{"codex-efforts-again", ModelChoice{Model: sol, Effort: "medium"}, "Down"},
		{"codex-most", ModelChoice{Model: sol, Effort: "max"}, "s"},
		{"codex-most", ModelChoice{Model: sol, Effort: "ultra"}, "Down"},
		{"codex-box", ModelChoice{Model: sol}, ""},

		// From the tenth on Codex gives the lines no number.
		{"codex-models-end", ModelChoice{Model: luna}, "Enter"},
		{"codex-models-end", ModelChoice{Model: Model{Name: "GPT-5.6 Terra", Description: "Legacy balanced model for agentic coding.", Efforts: efforts}}, "Up"},
		{"codex-models-end", ModelChoice{Model: old}, "Down"},
		{"codex-models-end-45x20", ModelChoice{Model: old}, "Enter"},
		{"codex-models-end-45x20", ModelChoice{Model: luna}, "Up"},
		{"codex-models-100x10", ModelChoice{Model: luna}, "Enter"},
		{"codex-models-25x12", ModelChoice{Model: sol}, "Enter"},
		{"codex-efforts-30x15", ModelChoice{Model: astra, Effort: "low"}, "s"},
		{"codex-efforts-30x15", ModelChoice{Model: astra, Effort: "xhigh"}, "Down"},
		{"codex-efforts-30x15", ModelChoice{Model: sol}, ""},
		{"codex-efforts-25x12", ModelChoice{Model: terra}, "s"},
		{"claude-max-45x20", ModelChoice{Model: latest, Effort: "max"}, "s"},
		{"claude-default-45x20", ModelChoice{Model: byDefault}, "s"},
		{"claude-default-45x20", ModelChoice{Model: latest}, "Down"},
		// Nothing says which key is for this session only.
		{"claude-models-100x10", ModelChoice{Model: latest, Effort: "max"}, ""},
		{"claude-models-30x15", ModelChoice{Model: latest}, ""},
	} {
		models := ModelsOf(store.HarnessClaude)
		if strings.HasPrefix(tc.screen, "codex") {
			models = ModelsOf(store.HarnessCodex)
		}
		got, chooses := models.NextKey(screens[tc.screen], tc.want)
		if got != tc.key || chooses != (tc.key == "s" || tc.screen == "codex-efforts-again" && tc.key == "Enter") {
			t.Errorf("%s: %s %s: %q, %t, want %q", tc.screen, tc.want.Model.Name, tc.want.Effort, got, chooses, tc.key)
		}
		// On a high screen a menu can have empty rows below it.
		if high, _ := models.NextKey(append(slices.Clone(screens[tc.screen]), make([]string, 12)...), tc.want); high != got {
			t.Errorf("%s: %s %s: %q with empty rows below, want %q", tc.screen, tc.want.Model.Name, tc.want.Effort, high, got)
		}
		if got := models.MenuShown(screens[tc.screen]); got == strings.HasSuffix(tc.screen, "-box") {
			t.Errorf("%s: menu %t", tc.screen, got)
		}
	}
}

// A key that would make the choice the default of all sessions is never pressed.
func TestNoKeyWithoutItsHint(t *testing.T) {
	screens := modelScreens(t)
	without := func(screen, hint string) []string {
		return strings.Split(strings.ReplaceAll(strings.Join(screens[screen], "\n"), hint, ""), "\n")
	}
	haiku := ModelChoice{Model: Model{Name: "Haiku 5.5", Description: "Fastest for quick answers"}}
	if got, _ := claudeModelKey(without("claude-models", "s to use this session only"), haiku); got != "" {
		t.Errorf("claude: %q", got)
	}
	if got, _ := codexModelKey(without("codex-efforts", "s session"), ModelChoice{Model: Model{Name: "GPT-6.2 Sol"}}); got != "" {
		t.Errorf("codex: %q", got)
	}
}

func TestSetupOnTheScreen(t *testing.T) {
	screens := modelScreens(t)
	shown := claudeShown(screens["claude-box"])
	if now, began := shown.Now, shown.Began; now != (Setup{Mode: "bypass permissions"}) || began != (Setup{Model: "Haiku 5.5", Window: WindowUsual}) {
		t.Errorf("claude: %+v, %+v", now, began)
	}
	shown = claudeShown(strings.Split(" ▐▛███▛█   Claude Code v2.1.358\n▝▜██████▀  Opus 5.6 with max effort · Claude Ultra\n\n  ◈ max · /effort\n────────\n❯ \n────────\n  ⏸ plan mode on (shift+tab to cycle)", "\n"))
	if now, began := shown.Now, shown.Began; now != (Setup{Effort: "max", Mode: "plan mode"}) || began != (Setup{Model: "Opus 5.6", Window: WindowUsual, Effort: "max"}) {
		t.Errorf("claude after a change: %+v, %+v", now, began)
	}
	if shown = codexShown(screens["codex-box"]); shown.Now != (Setup{Model: "GPT-6.2 Sol", Effort: "xhigh"}) || !shown.Fresh {
		t.Errorf("codex: %+v", shown)
	}
	asked := append(slices.Clone(screens["codex-box"][:8]), append([]string{"› Hello", "• Hi"}, screens["codex-box"][8:]...)...)
	if codexShown(asked).Fresh {
		t.Error("a conversation of codex that has begun")
	}
	if now := codexShown([]string{"  GPT-6 Sol high · that is what I use", "────────", "› ", "────────", "  something else"}).Now; now != (Setup{}) {
		t.Errorf("codex's own words: %+v", now)
	}
}

func TestStatusLineOfCodex(t *testing.T) {
	for line, want := range map[string]Setup{
		"  GPT-6.2 Sol xhigh · ~/work":        {Model: "GPT-6.2 Sol", Effort: "xhigh"},
		"  GPT-6.2 Sol · ~/work":              {Model: "GPT-6.2 Sol"},
		"  GPT-5.5 low fast · ~/work":         {Model: "GPT-5.5", Effort: "low"},
		"  GPT-6.2 Sol fast · ~/work":         {Model: "GPT-6.2 Sol"},
		"  GPT-6.2 Sol default fast · ~/work": {Model: "GPT-6.2 Sol"},
		"  GPT-6.1 Terra high fas…":           {Model: "GPT-6.1 Terra", Effort: "high"},
		"  GPT-6.1 Terra hi…":                 {Model: "GPT-6.1 Terra"},
		"  GPT-6.1 Ter…":                      {},
		"  GPT-6 Sol says that it is done":    {},
	} {
		if got := codexShown([]string{"────────", "› ", "────────", line}).Now; got != want {
			t.Errorf("%q: %+v", line, got)
		}
	}
}

func TestChosenModelOnTheScreen(t *testing.T) {
	sonnet, haiku := Model{Runs: "Sonnet 5.6"}, Model{Runs: "Haiku 5.5"}
	screen := func(answer string) []string {
		return strings.Split("● ok\n\n❯ /model\n  ⎿ \u00a0"+answer+"\n\n────────\n❯ \n────────", "\n")
	}
	for _, tc := range []struct {
		name string
		rows []string
		want ModelChoice
		is   bool
	}{
		{"live confirmation", strings.Split("✶ Working…\n              Set model to Haiku 5.5 for this session only with low effort\n────────\n❯ \n────────", "\n"), ModelChoice{Model: haiku, Effort: "low"}, true},
		{"wrapped live confirmation", strings.Split("✶ Working…\n  Set model to Haiku 5.5 for this\n    session only with low effort\n────────\n❯ \n────────", "\n"), ModelChoice{Model: haiku, Effort: "low"}, true},
		{"live confirmation without requested effort", strings.Split("✶ Working…\n  Set model to Haiku 5.5 for this session only\n────────\n❯ \n────────", "\n"), ModelChoice{Model: haiku, Effort: "low"}, false},
		{"chosen", screen("Set model to Sonnet 5.6 for this session only"), ModelChoice{Model: sonnet}, true},
		{"in a narrow pane", screen("Set model to Sonnet 5.6 for this\n     session only with max effort"), ModelChoice{Model: sonnet, Effort: "max"}, true},
		{"another effort", screen("Set model to Sonnet 5.6 for this session only with max effort"), ModelChoice{Model: sonnet, Effort: "low"}, false},
		{"the default", screen("Set model to Opus 5.6 (default) for this session only"), ModelChoice{Model: Model{Runs: "Opus 5.6"}}, true},
		{"for all sessions", screen("Set model to Sonnet 5.6 and saved as your default for new sessions"), ModelChoice{Model: sonnet}, false},
		{"another model", screen("Set model to Sonnet 5.6 for this session only"), ModelChoice{Model: haiku}, false},
		{"the same as before", screen("Kept model as Haiku 5.5"), ModelChoice{Model: haiku}, true},
		{"an earlier choice", append(screen("Set model to Haiku 5.5 for this session only"), "❯ /model", ""), ModelChoice{Model: haiku}, false},
	} {
		if got := claudeChosen(nil, tc.rows, tc.want); got != tc.is {
			t.Errorf("%s: %t", tc.name, got)
		}
		if claudeChosen(tc.rows, tc.rows, tc.want) {
			t.Errorf("%s: the old confirmation was accepted", tc.name)
		}
	}
	box := modelScreens(t)["codex-box"]
	sol := Model{Runs: "GPT-6.2 Sol"}
	if !codexChosen(box, ModelChoice{Model: sol, Effort: "xhigh"}) || !codexChosen(box, ModelChoice{Model: sol}) || codexChosen(box, ModelChoice{Model: sol, Effort: "low"}) {
		t.Error("codex")
	}
	began := claudeShown(append(strings.Split("  ▐▛███▛█   Claude Code v2.1.358\n▝▜██████▀  Opus 5.6 with max effort · Claude Ultra", "\n"), screen("Set model to Sonnet 5.6 for this session only")...)).Began
	if began != (Setup{Model: "Sonnet 5.6", Window: WindowUsual}) {
		t.Errorf("changed since the title: %+v", began)
	}
	// Claude writes its title anew, with the effort that its answer leaves out.
	began = claudeShown(append(strings.Split("  ▐▛███▛█   Claude Code v2.1.358\n▝▜██████▀  Sonnet 5.6 with low effort · Claude Ultra", "\n"), screen("Set model to Sonnet 5.6 for this session only")...)).Began
	if began != (Setup{Model: "Sonnet 5.6", Window: WindowUsual, Effort: "low"}) {
		t.Errorf("the title of now: %+v", began)
	}
}

func TestClaudeCommandSetup(t *testing.T) {
	for output, want := range map[string]Setup{
		"Set model to `Haiku 5.5` for this session only with `max` effort":    {Model: "Haiku 5.5", Window: WindowUsual, Effort: "max"},
		"Set model to `Opus 5.6 (default)` for this session only":             {Model: "Opus 5.6", Window: WindowUsual},
		"Set model to `glm-5.3[1m] (default)` for this session only":          {Model: "Glm 5.3", Window: WindowLarger},
		"Set model to `Haiku 5.5` and saved as your default for new sessions": {Model: "Haiku 5.5", Window: WindowUsual},
		"Kept model as `Opus 5.6`":                                            {}, // nothing changed
		"Set model to `Opus 5.6`":                                             {Model: "Opus 5.6", Window: WindowUsual},
		"Set effort level to high (this session only): Comprehensive":         {Effort: "high"},
		"Set model to `Sonnet 4.6 (1M context)` for this session only":        {Model: "Sonnet 4.6", Window: WindowLarger},
		"Total cost: `5`": {},
	} {
		if got := ClaudeCommandSetup(output); got != want {
			t.Errorf("%s: %+v", output, got)
		}
	}
}

func TestCodexSetup(t *testing.T) {
	for _, tc := range [][4]string{
		{"danger-full-access", "never", "user", "full access, never asks"},
		{"workspace-write", "on-request", "user", "workspace access, asks first"},
		{"workspace-write", "on-request", "auto_review", "workspace access, approvals reviewed automatically"},
		{"read-only", "on-request", "", "read only, asks first"},
		{"something", "on-request", "", ""},
	} {
		if got := CodexMode(tc[0], tc[1], tc[2]); got != tc[3] {
			t.Errorf("%q: %q", tc, got)
		}
	}
	if got := CodexContextLimit(475_000); got != (ContextLimit{Limit: 450_000, Compacts: true}) {
		t.Errorf("%+v", got)
	}
}

func TestClaudeLimitSettings(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	env := map[string]string{"HOME": home, "ANTHROPIC_AUTH_TOKEN": "secret"}
	said := func() string { return claudeLimitSettings(dir, func(name string) string { return env[name] }) }
	write := func(file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := said()
	write(filepath.Join(home, ".claude", "settings.json"), `{"model":"opus","env":{"ANTHROPIC_API_KEY":"secret"}}`)
	if said() != before || strings.Contains(before, "secret") {
		t.Errorf("%s, then %s", before, said())
	}
	for name, change := range map[string]func(){
		"the environment":       func() { env["DISABLE_AUTO_COMPACT"] = "1" },
		"a setting of the user": func() { write(filepath.Join(home, ".claude.json"), `{"autoCompactEnabled":false}`) },
		"a variable of a project": func() {
			write(filepath.Join(dir, ".claude", "settings.local.json"), `{"env":{"CLAUDE_CODE_AUTO_COMPACT_WINDOW":"100000"}}`)
		},
	} {
		before := said()
		if change(); said() == before {
			t.Errorf("%s makes no difference", name)
		}
	}
}

// Two models can have one name, and differ only in the size of their context.
func TestWindowOfAModel(t *testing.T) {
	title := func(rows ...string) Setup {
		return claudeShown(append(rows, "", "────────", "❯ ", "────────")).Began
	}
	larger := Setup{Model: "Sonnet 4.6", Window: WindowLarger}
	if got := title(" ▐▛███▛█   Claude Code v2.1.358", "▝▜██████▀  Sonnet 4.6 (1M context) · API Usage Billing"); got != larger {
		t.Errorf("in the title: %+v", got)
	}
	if got := title("           Claude Code v2.1.358", " ▐▛███▛█   Sonnet 4.6 (1M context)", "▝▜██████▀  API Usage Billing"); got != larger {
		t.Errorf("in a narrow title: %+v", got)
	}
	if got := title("           Claude Code v2.1.358", " ▐▛███▛█   Sonnet 4.6 (1M conte…"); got != (Setup{}) {
		t.Errorf("in a title that is cut off: %+v", got)
	}

	rows := strings.Split("❯ /model\n  ⎿  Set model to Sonnet 4.6 (1M context) for this session only\n\n────────\n❯ \n────────", "\n")
	if !claudeChosen(nil, rows, ModelChoice{Model: Model{Runs: "Sonnet 4.6", Window: WindowLarger}}) || claudeChosen(nil, rows, ModelChoice{Model: Model{Runs: "Sonnet 4.6", Window: WindowUsual}}) {
		t.Error("the choice of one is not that of the other")
	}

	for name, tc := range map[string]struct {
		argv []string
		want Setup
	}{
		"launched":          {[]string{"claude", "--session-id", "c1", "--model", "claude-sonnet-4-6[1m]"}, larger},
		"resumed":           {[]string{"claude", "--resume", "c1", "--model", "claude-sonnet-4-6"}, Setup{Model: "Sonnet 4.6", Window: WindowUsual}},
		"another one since": {[]string{"claude", "--session-id", "c0", "--model", "claude-sonnet-4-6[1m]"}, Setup{}},
		"a short name":      {[]string{"claude", "--session-id", "c1", "--model", "sonnet[1m]"}, Setup{}},
		"in the prompt":     {[]string{"claude", "--session-id", "c1", "--", "--model", "claude-sonnet-4-6"}, Setup{}},
		"without a model":   {[]string{"claude", "--session-id", "c1"}, Setup{}},
	} {
		if got := claudeLaunched(tc.argv, "c1"); got != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := claudeInWindow("claude-sonnet-4-6", WindowLarger); got != "claude-sonnet-4-6[1m]" || claudeInWindow(got, WindowLarger) != got || claudeInWindow("claude-sonnet-4-6", WindowUsual) != "claude-sonnet-4-6" {
		t.Error("the id to ask for")
	}
}

func TestClaudeResizeDoesNotConfirmAnOlderReply(t *testing.T) {
	before := strings.Split("\n◦ Working…\n────\n❯ \n────", "\n")
	for _, after := range [][]string{
		strings.Split("❯ /model\n  ⎿ Set model to Haiku 5.5 for this session only with low effort\n◦ Working…\n────\n❯ \n────", "\n"),
		strings.Split("❯ /model\n  ⎿ Set model to Haiku 5.5 for this session only with low effort\n────────\n❯ \n────────", "\n"),
	} {
		if claudeChosen(before, after, ModelChoice{Model: Model{Runs: "Haiku 5.5"}, Effort: "low"}) {
			t.Error("older reply exposed by a resize confirmed the selection")
		}
	}
}
