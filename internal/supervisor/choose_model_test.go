package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// modelMenuShown is Claude's /model, as it draws it and by what its keys do.
type modelMenuShown struct {
	at, effort        int
	open, asks, extra bool
	// said is what Claude writes below the command.
	said string
	// noSession leaves out the hint for this session only, and strange shows another menu.
	noSession, strange bool
	// quiet takes a choice without asking anything about it.
	quiet        bool
	keepsDefault bool // whether a key made something the default
	// unclear is the page from which on a small screen shows neither the title nor a choice, and
	// stuck a menu that takes no Escape.
	unclear string
	stuck   bool
}

var menuEfforts = []string{"low", "medium", "high"}

func (m *modelMenuShown) names() []string {
	names := []string{"Default (recommended)", "Opus 5.6", "Haiku 5.5"}
	if m.extra {
		names = append(names, "Opus 5")
	}
	return names
}

func (m *modelMenuShown) view() harness.Screen {
	rule := strings.Repeat("─", 40)
	if !m.open {
		return harness.Screen{Styled: "● ok\n\n❯ /model\n  ⎿  " + m.said + "\n\n" + rule + "\n❯\u00a0\n" + rule + "\n  ⏵⏵ bypass permissions on", CursorX: 2, CursorY: 6}
	}
	if m.unclear == "menu" || m.unclear == "question" && m.asks {
		return harness.Screen{Styled: "● ok\n" + strings.Repeat("▔", 40) + "\n  sessions. For other models, use", CursorX: 2, CursorY: 2}
	}
	rows := []string{"● ok", strings.Repeat("▔", 40)}
	mark := func(on bool) string {
		if on {
			return "❯"
		}
		return " "
	}
	switch {
	case m.strange:
		rows = append(rows, "  Select model", "", "  ❯ 1. Something else", "", "  esc to cancel")
	case m.asks:
		rows = append(rows, "  Switch model?", "", "  ❯ 1. Yes, switch to "+m.names()[m.at], "    2. No, go back", "", "  enter to confirm · esc to cancel")
	default:
		rows = append(rows, "  Select model", "")
		for i, name := range m.names() {
			rows = append(rows, fmt.Sprintf("  %s %d.  %s", mark(m.at == i), i+1, name))
		}
		hint := ""
		if !m.extra {
			rows = append(rows, fmt.Sprintf("  %s ▸   More models", mark(m.at == 3)))
			if m.at == 3 {
				hint = " · enter to expand"
			}
		}
		session := "s to use this session only · "
		if m.noSession {
			session = ""
		}
		rows = append(rows, "", "  ◐ "+strings.ToUpper(menuEfforts[m.effort][:1])+menuEfforts[m.effort][1:]+" effort ←/→ to adjust", "", "  ↑/↓ to navigate · "+session+"enter to save · esc to cancel"+hint)
	}
	return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 2, CursorY: 4}
}

func (m *modelMenuShown) press(key string) {
	unfolds := !m.extra && m.at == 3
	switch {
	case key == "Escape" && m.stuck:
	case key == "Escape" && m.asks:
		m.asks = false
	case key == "Escape":
		m.open, m.said = false, "Kept model as Haiku 4"
	case m.asks && key == "Enter":
		m.open, m.said = false, "Set model to "+m.names()[m.at]+" for this session only with "+menuEfforts[m.effort]+" effort"
	case key == "Up":
		m.at--
	case key == "Down":
		m.at++
	case key == "Left":
		m.effort--
	case key == "Right":
		m.effort++
	case key == "Enter" && unfolds:
		m.extra = true
	case key == "s" && !m.noSession && m.quiet:
		m.open, m.said = false, "Set model to "+m.names()[m.at]+" for this session only with "+menuEfforts[m.effort]+" effort"
	case key == "s" && !m.noSession:
		m.asks = true
	default:
		m.keepsDefault = true
	}
}

// choosingFixture has a Claude that offers what its menu does.
func choosingFixture(t *testing.T, menu *modelMenuShown) (*Supervisor, *tap, store.Session) {
	t.Helper()
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&dialogWait: 100 * time.Millisecond, &dialogPoll: time.Millisecond, &modelProofWait: 50 * time.Millisecond})
	sup, tap, row := k.Supervisor, k.tap, k.row
	if !menu.open {
		tap.view = menu.view()
	}
	models := []harness.Model{{ID: "sonnet", Name: "Sonnet 5.6", Runs: "Sonnet 5.6"}}
	for _, name := range []string{"Opus 5.6", "Haiku 5.5", "Opus 5"} {
		models = append(models, harness.Model{ID: strings.ToLower(name), Name: name, Runs: name, Efforts: menuEfforts})
	}
	keepLists(t, sup, row, models, models)
	tap.pasted = harness.Screen{Styled: "  ❯ /model  Set the AI model\n────\n❯\u00a0/model\n────", CursorX: 8, CursorY: 2}
	tap.onSubmit = func() error { menu.open = true; tap.view = menu.view(); return nil }
	tap.onKey = func(key string) error { menu.press(key); tap.view = menu.view(); return nil }
	return sup, tap, row
}

func TestChooseModel(t *testing.T) {
	for _, tc := range []struct {
		name          string
		menu          modelMenuShown
		model, effort string
		keys          []string
		want          ModelOutcome
	}{
		{"where the cursor is", modelMenuShown{at: 2}, "haiku 5.5", "", []string{"s", "Enter"}, ModelChanged},
		{"further up, with less effort", modelMenuShown{at: 2, effort: 2}, "opus 5.6", "low", []string{"Up", "Left", "Left", "s", "Enter"}, ModelChanged},
		{"below the fold", modelMenuShown{at: 2}, "opus 5", "high", []string{"Down", "Enter", "Right", "Right", "s", "Enter"}, ModelChanged},
		{"not in the menu", modelMenuShown{at: 0, extra: true, strange: true}, "opus 5", "", nil, ModelKept},
		{"nothing of it to be seen", modelMenuShown{at: 2, unclear: "menu"}, "haiku 5.5", "", []string{}, ModelOpen},
		{"nothing of the question to be seen", modelMenuShown{at: 2, unclear: "question"}, "haiku 5.5", "", []string{"s"}, ModelOpen},
		{"no key for this session only", modelMenuShown{at: 2, noSession: true}, "haiku 5.5", "", []string{"Escape"}, ModelKept},
	} {
		t.Run(tc.name, func(t *testing.T) {
			menu := tc.menu
			sup, tap, row := choosingFixture(t, &menu)
			got, err := sup.ChooseModel(ctx, row.ID, tc.model, tc.effort, true)
			if err != nil || got.Outcome != tc.want || (tc.want != ModelOpen && menu.open) || menu.keepsDefault {
				t.Fatalf("%+v, %v; pressed %q; %+v", got, err, tap.keys, menu)
			}
			if tc.keys != nil && !slices.Equal(tap.keys, tc.keys) {
				t.Errorf("pressed %q, want %q", tap.keys, tc.keys)
			}
		})
	}
}

// What the agent asks is answered by the user, never by helmyard on its own.
func TestChooseModelLeavesTheQuestionToTheUser(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", false)
	if err != nil || got.Outcome != ModelAsks || got.Question == nil || got.Question.Title != "Switch model?" {
		t.Fatalf("%+v, %v", got, err)
	}
	if menu.open || menu.keepsDefault || !slices.Equal(tap.keys, []string{"s", "Escape", "Escape"}) {
		t.Errorf("pressed %q; %+v", tap.keys, menu)
	}

	tap.keys = nil
	got, err = sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true)
	if err != nil || got.Outcome != ModelChanged || got.Question != nil || !slices.Equal(tap.keys, []string{"s", "Enter"}) {
		t.Errorf("confirmed: %+v, %v; pressed %q", got, err, tap.keys)
	}
}

func TestChooseModelThatAsksNothing(t *testing.T) {
	menu := modelMenuShown{at: 2, quiet: true}
	sup, tap, row := choosingFixture(t, &menu)
	got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", false)
	if err != nil || got.Outcome != ModelChanged || got.Question != nil || !slices.Equal(tap.keys, []string{"s"}) {
		t.Errorf("%+v, %v; pressed %q", got, err, tap.keys)
	}
}

// Claude's answer to the choice can leave the effort out, which its menu has.
func TestChooseModelTellsEffort(t *testing.T) {
	for _, tc := range []struct{ effort, want string }{{"", "high"}, {"low", "low"}} {
		menu := modelMenuShown{at: 2, effort: 2}
		sup, _, row := choosingFixture(t, &menu)
		if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", tc.effort, true); err != nil || got != (ModelResult{Outcome: ModelChanged, Effort: tc.want}) {
			t.Errorf("%q: %+v, %v", tc.effort, got, err)
		}
	}
}

func TestOldModelNoticeDoesNotConfirmLiveEffort(t *testing.T) {
	menu := modelMenuShown{at: 2, effort: 1}
	sup, tap, row := choosingFixture(t, &menu)
	if err := os.WriteFile(transcriptOf(t, sup, row), []byte(claudeStarted), 0o600); err != nil {
		t.Fatal(err)
	}
	old := harness.Screen{Styled: "◦ Working…\n  Set model to Haiku 5.5 for this session only\n────\n❯ \n────", CursorX: 2, CursorY: 3}
	tap.view = old
	press := tap.onKey
	tap.onKey = func(key string) error {
		if menu.asks && key == "Enter" {
			tap.view = old
			return nil
		}
		return press(key)
	}
	got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "high", true)
	if err != nil || got != (ModelResult{Outcome: ModelUnconfirmed}) {
		t.Errorf("old notice confirmed the new effort: %+v, %v", got, err)
	}
}

// The menu is no question to the user while helmyard goes through it.
func TestNoDialogWhileChoosing(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	looks := 0
	press := tap.onKey
	tap.onKey = func(key string) error {
		if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != HoldNone {
			t.Errorf("a dialog: %+v, %v", got, err)
		}
		looks++
		return press(key)
	}
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelChanged || looks == 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	got, err := sup.AgentScreen(ctx, row.ID)
	if err != nil || got.Now.Mode != "bypass permissions" {
		t.Errorf("afterwards: %+v, %v", got, err)
	}
}

func TestChooseModelNotNow(t *testing.T) {
	side := claudeEmpty
	side.Side = harness.SideFocused
	for _, tc := range []struct {
		name       string
		view       harness.Screen
		transcript string
		want       store.MessageRefusal
	}{
		{"a draft while it works", claudeDraft, claudeStarted, store.RefusedDraft},
		{"text in the box", claudeDraft, claudeFinished, store.RefusedDraft},
		{"a dialog", permissionShown, claudeFinished, store.RefusedBusy},
		{"a side pane", side, claudeFinished, store.RefusedSidePane},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sup, tap, row := choosingFixture(t, &modelMenuShown{})
			if err := os.WriteFile(transcriptOf(t, sup, row), []byte(tc.transcript), 0o600); err != nil {
				t.Fatal(err)
			}
			tap.view = tc.view
			got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true)
			if err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: tc.want}) || len(tap.submitted)+len(tap.keys) > 0 {
				t.Errorf("%+v, %v; typed %q, pressed %q", got, err, tap.submitted, tap.keys)
			}
		})
	}
}

func TestChooseModelWhileWorking(t *testing.T) {
	for _, tc := range []struct {
		name            string
		listed, unclear bool
		want            ModelOutcome
		keys            []string
	}{
		{"native command", true, false, ModelChanged, []string{"s", "Enter"}},
		{"unrecognized slash command", false, false, ModelKept, nil},
		{"unrecognized screen after opening", true, true, ModelOpen, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			menu := modelMenuShown{at: 2}
			sup, tap, row := choosingFixture(t, &menu)
			if err := os.WriteFile(transcriptOf(t, sup, row), []byte(claudeStarted), 0o600); err != nil {
				t.Fatal(err)
			}
			if !tc.listed {
				tap.pasted.Styled = strings.SplitN(tap.pasted.Styled, "\n", 2)[1]
				tap.pasted.CursorY--
			}
			if tc.unclear {
				tap.onSubmit = func() error { tap.view = harness.Screen{Styled: "Working…"}; return nil }
			}
			if !tc.listed {
				tap.onKey = func(string) error { tap.view = claudeEmpty; return nil } // clear the pasted command
			}
			got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true)
			if err != nil || got.Outcome != tc.want || (tap.submitKey == "Enter") != tc.listed {
				t.Fatalf("%+v, %v; submitted with %q", got, err, tap.submitKey)
			}
			if tc.listed && !slices.Equal(tap.keys, tc.keys) || !tc.listed && slices.Contains(tap.keys, "Escape") {
				t.Errorf("pressed %q", tap.keys)
			}
		})
	}
}

func TestFailedSettingsSubmitLeavesNewDialogAlone(t *testing.T) {
	sup, tap, row := choosingFixture(t, &modelMenuShown{})
	if err := os.WriteFile(transcriptOf(t, sup, row), []byte(claudeStarted), 0o600); err != nil {
		t.Fatal(err)
	}
	tap.pasted = harness.Screen{Styled: "────\n❯ /model\n────", CursorX: 8, CursorY: 1}
	tap.onKey = func(string) error { tap.view = permissionShown; return nil }
	got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true)
	if err != nil || got.Outcome != ModelUnconfirmed || tap.submitKey != "" || !slices.Equal(tap.keys, []string{"C-u"}) {
		t.Errorf("%+v, %v; submitted with %q; pressed %q", got, err, tap.submitKey, tap.keys)
	}
}

func TestChooseModelThatIsNotOffered(t *testing.T) {
	sup, tap, row := choosingFixture(t, &modelMenuShown{})
	for _, choice := range [][2]string{{"gpt", ""}, {"haiku 5.5", "ultra"}, {"sonnet", "low"}} {
		if _, err := sup.ChooseModel(ctx, row.ID, choice[0], choice[1], true); err != ErrNoModel {
			t.Errorf("%q: %v", choice, err)
		}
	}
	if len(tap.submitted) > 0 {
		t.Errorf("typed %q", tap.submitted)
	}
}

const modelsAnswer = `{"type":"control_response","response":{"response":{"models":[{"value":"opus","resolvedModel":"glm-5.3","displayName":"glm-5.3"}]}}}`

// The program is asked with the provider that the agent has, and only once.
func TestModelsAreThoseOfTheAgentsProvider(t *testing.T) {
	r, id := asked(t, "read -r question; echo \"$ANTHROPIC_BASE_URL [$HELMYARD_SESSION_ID]\" >> log; echo '"+modelsAnswer+"'; cat > /dev/null\n")
	spec := r.agents["plain-claude"]
	spec.Env = map[string]string{"ANTHROPIC_BASE_URL": "http://provider"}
	r.agents["plain-claude"] = spec
	for range 2 {
		if got, err := r.Models(ctx, id); err != nil || len(got) != 1 || got[0].Runs != "Glm 5.3" {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if log, _ := os.ReadFile(filepath.Join(r.dir, "work", "log")); string(log) != "http://provider []\n" {
		t.Errorf("asked %q", log)
	}
}

// At its highest effort Codex has another mark in its message box.
func TestMessageBoxOfCodexAtItsHighestEffort(t *testing.T) {
	view, ok := recordedScreens(t, "screens.txt")["codex-box-ultra"]
	if !ok || harness.ReadComposer(view) != harness.ComposerEmpty || !boxShown(view) {
		t.Fatalf("recorded %t, box %d", ok, harness.ReadComposer(view))
	}
	if got := setupShown(store.HarnessCodex, view).Now; got != (harness.Setup{Model: "GPT-6.2 Sol", Effort: "ultra"}) {
		t.Errorf("%+v", got)
	}
}

// Only the message box in sight says that the menu is gone.
func TestMenuThatCanStillBeOpen(t *testing.T) {
	for name, menu := range map[string]modelMenuShown{
		"it stays":                  {at: 2, noSession: true, stuck: true},
		"it stays, and is not seen": {at: 2, unclear: "menu", stuck: true},
	} {
		sup, tap, row := choosingFixture(t, &menu)
		got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true)
		wantKeys := maxMenuEscapes
		if menu.unclear != "" {
			wantKeys = 0
		}
		if err != nil || got.Outcome != ModelOpen || len(tap.keys) != wantKeys {
			t.Errorf("%s: %+v, %v; pressed %q", name, got, err, tap.keys)
		}
	}

	// Escape would answer what the agent asks.
	sup, tap, row := choosingFixture(t, &modelMenuShown{})
	tap.onSubmit = func() error { tap.view = permissionShown; return nil }
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelOpen || len(tap.keys) > 0 {
		t.Errorf("another dialog: %+v, %v; pressed %q", got, err, tap.keys)
	}
}

func TestChooseModelFromTwoDevices(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	press, others := tap.onKey, 0
	tap.onKey = func(key string) error {
		others++
		if got, err := sup.ChooseModel(ctx, row.ID, "opus 5.6", "", true); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}) {
			t.Errorf("the other: %+v, %v", got, err)
		}
		return press(key)
	}
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelChanged || others == 0 {
		t.Errorf("%+v, %v", got, err)
	}
}

// A daemon that ends in the middle leaves the menu open. The next one shows it, and types nothing.
func TestMenuLeftOpenByADaemonThatEnded(t *testing.T) {
	menu := modelMenuShown{at: 2, open: true}
	sup, tap, row := choosingFixture(t, &menu)
	tap.view = menu.view()
	if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold == HoldNone || !strings.Contains(got.Text, "Select model") {
		t.Errorf("shown: %+v, %v", got, err)
	}
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelRefused || len(tap.submitted)+len(tap.keys) > 0 {
		t.Errorf("%+v, %v; typed %q, pressed %q", got, err, tap.submitted, tap.keys)
	}
}

// Codex shows eight models at a time, with an arrow at the edge for the others.
func TestMenuThatGoesOnOutOfSight(t *testing.T) {
	screens := recordedScreens(t, "../../harness/testdata/model_screens.txt")
	parts := map[string]bool{}
	for _, name := range []string{"codex-models", "codex-models-near-end", "codex-models-end", "codex-models-100x10", "codex-efforts-30x15"} {
		rows, no := dialogIn(screens[name])
		part := strings.Join(dialogPart(rows), "\n")
		if no != "" || !strings.Contains(part, "Select ") || !strings.Contains(part, "› ") || parts[part] {
			t.Errorf("%s: %q, %q", name, no, part)
		}
		parts[part] = true
	}
}

// Another run of the session can have other models, which are asked for again.
func TestModelsOfAnotherRun(t *testing.T) {
	r, id := asked(t, "read -r question; echo asked >> log; echo '"+modelsAnswer+"'; cat > /dev/null\n")
	if _, err := r.Models(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := r.models.get("another", func() ([]harness.Model, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Models(ctx, id); err != nil || len(got) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
}

// Before there is a session its agent is asked too, once for each build, and outside of any project.
func TestModelsOfAnAgentWithoutASession(t *testing.T) {
	r, _ := asked(t, "read -r question; echo \"$PWD [$HELMYARD_SESSION_ID]\" >> \"${0%/*}/log\"; echo '"+modelsAnswer+"'; cat > /dev/null\n")
	for range 2 {
		if got, err := r.AgentModels(ctx, "plain-claude"); err != nil || len(got) != 1 || got[0].ID != "opus" {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	log, err := os.ReadFile(filepath.Join(r.dir, "bin", "log"))
	if err != nil || strings.Count(string(log), "\n") != 1 || !strings.HasSuffix(string(log), " []\n") || strings.HasPrefix(string(log), filepath.Join(r.dir, "work")) {
		t.Errorf("asked %q, %v", log, err)
	}
	if _, err := r.AgentModels(ctx, "nobody"); err == nil {
		t.Error("an agent that is not configured has models")
	}
}
