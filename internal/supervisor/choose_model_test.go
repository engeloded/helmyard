package supervisor

import (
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

// modelMenuShown is Claude's /model, as it draws it and by what its keys do.
type modelMenuShown struct {
	at, effort        int
	open, asks, extra bool
	// said is what Claude writes below the command.
	said string
	// noSession leaves out the hint for this session only, and strange shows another menu.
	noSession, strange bool
	// quiet takes a choice without asking anything about it.
	quiet bool
	// atNo is the cursor of the question, moved to no.
	atNo         bool
	keepsDefault bool // whether a key made something the default
	// unclear is the page from which on a small screen shows neither the title nor a choice, and
	// stuck a menu that takes no Escape.
	unclear string
	stuck   bool
	// silent has Claude not say on its screen what was chosen, and has is what runs then.
	silent bool
	has    string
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
		rows = append(rows, "  Switch model?", "  "+m.names()[m.at]+" reads the history again", "", "  "+mark(!m.atNo)+" 1. Yes, switch to "+m.names()[m.at], "  "+mark(m.atNo)+" 2. No, go back", "", "  enter to confirm · esc to cancel")
	default:
		rows = append(rows, "  Select model", "")
		for i, name := range m.names() {
			if name == m.has {
				name += " ✔"
			}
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
	defer func() {
		if m.silent {
			m.said = "ok"
		}
	}()
	switch {
	case key == "M-p" && !m.open:
		m.open = true
	case m.asks && key == "Up":
		m.atNo = false
	case key == "Escape" && m.stuck:
	case key == "Escape" && m.asks:
		m.asks = false
	case key == "Escape":
		m.open, m.said = false, "Kept model as Haiku 4"
	case m.asks && key == "Enter":
		m.asks, m.has = false, m.names()[m.at]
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
		m.has = m.names()[m.at]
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

// chooseYes chooses as a person does who says yes to what the agent asks.
func chooseYes(sup *Supervisor, id, model, effort string) (ModelResult, error) {
	got, err := sup.ChooseModel(ctx, id, model, effort)
	if err != nil || got.Outcome != ModelAsks {
		return got, err
	}
	return sup.AnswerModelQuestion(ctx, id, model, effort, true)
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
			got, err := chooseYes(sup, row.ID, tc.model, tc.effort)
			if err != nil || got.Outcome != tc.want || (tc.want != ModelOpen && menu.open) || menu.keepsDefault {
				t.Fatalf("%+v, %v; pressed %q; %+v", got, err, tap.keys, menu)
			}
			if tc.keys != nil && !slices.Equal(tap.keys, tc.keys) {
				t.Errorf("pressed %q, want %q", tap.keys, tc.keys)
			}
		})
	}
}

// What the agent asks is answered by the user, never by sessionbay on its own, on the question that
// it asked: choosing a second time would have it note more in the conversation.
func TestChooseModelLeavesTheQuestionToTheUser(t *testing.T) {
	for _, tc := range []struct {
		yes  bool
		want ModelResult
		keys []string
	}{
		{true, ModelResult{Outcome: ModelChanged, Effort: "medium"}, []string{"s", "Enter"}},
		{false, ModelResult{Outcome: ModelKept}, []string{"s", "Escape", "Escape"}},
	} {
		menu := modelMenuShown{at: 2, effort: 1}
		sup, tap, row := choosingFixture(t, &menu)
		got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "")
		if err != nil || got.Outcome != ModelAsks || got.Question == nil || got.Question.Title != "Switch model?" {
			t.Fatalf("%+v, %v", got, err)
		}
		if !menu.open || !menu.asks || !slices.Equal(tap.keys, []string{"s"}) {
			t.Fatalf("the question does not stay: %q; %+v", tap.keys, menu)
		}
		got, err = sup.AnswerModelQuestion(ctx, row.ID, "haiku 5.5", "", tc.yes)
		if err != nil || got != tc.want || menu.open || menu.keepsDefault || !slices.Equal(tap.keys, tc.keys) || len(tap.submitted) != 1 {
			t.Errorf("%t: %+v, %v; typed %q, pressed %q", tc.yes, got, err, tap.submitted, tap.keys)
		}
		if got, err = sup.AnswerModelQuestion(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelGone {
			t.Errorf("answered twice: %+v, %v", got, err)
		}
	}
}

// The question is shown with the models, never as a dialog that a key could go to.
func TestModelQuestionIsNoDialog(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelAsks {
		t.Fatalf("%+v, %v", got, err)
	}
	for range 2 {
		got, err := sup.AgentScreen(ctx, row.ID)
		if err != nil || got.Hold != HoldNone || got.Text != "" || got.Reading != "" || got.ModelQuestion == nil ||
			got.ModelQuestion.Model != "haiku 5.5" || got.ModelQuestion.Title != "Switch model?" {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	// Answered in Terminal.
	menu.open, menu.asks = false, false
	tap.view = menu.view()
	if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.ModelQuestion != nil {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := sup.AnswerModelQuestion(ctx, row.ID, "haiku 5.5", "", true); err != nil || got.Outcome != ModelGone || len(tap.keys) != 1 {
		t.Errorf("%+v, %v; pressed %q", got, err, tap.keys)
	}
}

// Someone can answer in Terminal, and the agent can ask something else by then.
func TestAnswerToAQuestionThatIsGone(t *testing.T) {
	for name, change := range map[string]func(*modelMenuShown){
		"answered there":   func(m *modelMenuShown) { m.open, m.asks = false, false },
		"back in the menu": func(m *modelMenuShown) { m.asks = false },
		"of another model": func(m *modelMenuShown) { m.at = 1 },
	} {
		menu := modelMenuShown{at: 2}
		sup, tap, row := choosingFixture(t, &menu)
		got, err := onFakeClock(t, func() (ModelResult, error) { return sup.ChooseModel(ctx, row.ID, "haiku 5.5", "") })
		if err != nil || got.Outcome != ModelAsks {
			t.Fatalf("%+v, %v", got, err)
		}
		change(&menu)
		tap.view = menu.view()
		got, err = onFakeClock(t, func() (ModelResult, error) { return sup.AnswerModelQuestion(ctx, row.ID, "haiku 5.5", "", true) })
		if err != nil || got.Outcome != ModelGone || len(tap.keys) != 1 {
			t.Errorf("%s: %+v, %v; pressed %q", name, got, err, tap.keys)
		}
	}
}

// What someone does in Terminal without answering does not take the question from Chat.
func TestAnswerAfterTheTerminalWasTouched(t *testing.T) {
	for name, tc := range map[string]struct {
		atNo, scrolled bool
		keys           []string
	}{
		"the cursor moved to no": {true, false, []string{"s", "Up", "Enter"}},
		"scrolled up":            {false, true, []string{"s", "Enter"}},
	} {
		menu := modelMenuShown{at: 2}
		sup, tap, row := choosingFixture(t, &menu)
		if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelAsks {
			t.Fatalf("%+v, %v", got, err)
		}
		menu.atNo = tc.atNo
		tap.view = menu.view()
		tap.view.Scrolled = tc.scrolled
		if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.ModelQuestion == nil || got.Hold != HoldNone {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		got, err := sup.AnswerModelQuestion(ctx, row.ID, "haiku 5.5", "", true)
		if err != nil || got.Outcome != ModelChanged || !slices.Equal(tap.keys, tc.keys) || tap.view.Scrolled {
			t.Errorf("%s: %+v, %v; pressed %q", name, got, err, tap.keys)
		}
	}
}

func TestAnswerAboutAnotherChoice(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelAsks {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, choice := range [][2]string{{"opus 5.6", ""}, {"haiku 5.5", "low"}} {
		if got, err := sup.AnswerModelQuestion(ctx, row.ID, choice[0], choice[1], true); err != nil || got.Outcome != ModelGone || len(tap.keys) != 1 {
			t.Errorf("%q: %+v, %v; pressed %q", choice, got, err, tap.keys)
		}
	}
}

func TestChooseModelThatAsksNothing(t *testing.T) {
	menu := modelMenuShown{at: 2, quiet: true}
	sup, tap, row := choosingFixture(t, &menu)
	got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "")
	if err != nil || got.Outcome != ModelChanged || got.Question != nil || !slices.Equal(tap.keys, []string{"s"}) {
		t.Errorf("%+v, %v; pressed %q", got, err, tap.keys)
	}
}

// Claude's answer to the choice can leave the effort out, which its menu has.
func TestChooseModelTellsEffort(t *testing.T) {
	for _, tc := range []struct{ effort, want string }{{"", "high"}, {"low", "low"}} {
		menu := modelMenuShown{at: 2, effort: 2}
		sup, _, row := choosingFixture(t, &menu)
		if got, err := chooseYes(sup, row.ID, "haiku 5.5", tc.effort); err != nil || got != (ModelResult{Outcome: ModelChanged, Effort: tc.want}) {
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
	got, err := chooseYes(sup, row.ID, "haiku 5.5", "high")
	if err != nil || got != (ModelResult{Outcome: ModelUnconfirmed}) {
		t.Errorf("old notice confirmed the new effort: %+v, %v", got, err)
	}
}

// The menu is no question to the user while sessionbay goes through it.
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
	if got, err := chooseYes(sup, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelChanged || looks == 0 {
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
	shellLine := harness.Screen{Styled: "● ok\n\n────\n! ls\n────\n  ! for shell mode", CursorX: 4, CursorY: 3}
	for _, tc := range []struct {
		name       string
		view       harness.Screen
		transcript string
		want       store.MessageRefusal
	}{
		{"a shell line", shellLine, claudeFinished, store.RefusedShellMode},
		{"a dialog", permissionShown, claudeFinished, store.RefusedBusy},
		{"a side pane", side, claudeFinished, store.RefusedSidePane},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sup, tap, row := choosingFixture(t, &modelMenuShown{})
			if err := os.WriteFile(transcriptOf(t, sup, row), []byte(tc.transcript), 0o600); err != nil {
				t.Fatal(err)
			}
			tap.view = tc.view
			got, err := chooseYes(sup, row.ID, "haiku 5.5", "")
			if err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: tc.want}) || len(tap.submitted)+len(tap.keys) > 0 {
				t.Errorf("%+v, %v; typed %q, pressed %q", got, err, tap.submitted, tap.keys)
			}
		})
	}
}

// A key opens the menu over a text in the box, which nobody has to send or delete for that.
func TestChooseModelOverADraft(t *testing.T) {
	for name, transcript := range map[string]string{"idle": claudeFinished, "working": claudeStarted} {
		t.Run(name, func(t *testing.T) {
			menu := modelMenuShown{at: 2, quiet: true}
			sup, tap, row := choosingFixture(t, &menu)
			if err := os.WriteFile(transcriptOf(t, sup, row), []byte(transcript), 0o600); err != nil {
				t.Fatal(err)
			}
			tap.view = claudeDraft
			got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "")
			if err != nil || got.Outcome != ModelChanged || len(tap.submitted) > 0 || !slices.Equal(tap.keys, []string{"M-p", "s", "M-p", "Escape"}) {
				t.Errorf("%+v, %v; typed %q, pressed %q", got, err, tap.submitted, tap.keys)
			}
		})
	}
	t.Run("the key has another use", func(t *testing.T) {
		sup, tap, row := choosingFixture(t, &modelMenuShown{at: 2})
		if err := os.WriteFile(filepath.Join(sup.configDir(row), "keybindings.json"), []byte(`{"bindings":[{"context":"Chat","bindings":{"alt+p":"chat:stash"}}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		tap.view = claudeDraft
		got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "")
		if err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedDraft}) || len(tap.keys) > 0 {
			t.Errorf("%+v, %v; pressed %q", got, err, tap.keys)
		}
	})
}

// Claude's answer can be out of sight: behind another notice, cut off, or without the effort it had before.
func TestMenuConfirmsWhatTheScreenDoesNot(t *testing.T) {
	for _, tc := range []struct {
		name string
		runs string
		want ModelOutcome
	}{{"the choice runs", "", ModelChanged}, {"another one runs", "Opus 5.6", ModelUnconfirmed}} {
		t.Run(tc.name, func(t *testing.T) {
			menu := modelMenuShown{at: 2, silent: true}
			sup, tap, row := choosingFixture(t, &menu)
			modelProofWait = time.Second
			press := tap.onKey
			tap.onKey = func(key string) error {
				if key == "M-p" && tc.runs != "" {
					menu.has = tc.runs
				}
				return press(key)
			}
			got, err := chooseYes(sup, row.ID, "haiku 5.5", "")
			if err != nil || got.Outcome != tc.want || menu.open || !slices.Equal(tap.keys, []string{"s", "Enter", "M-p", "Escape"}) {
				t.Errorf("%+v, %v; pressed %q", got, err, tap.keys)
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
		{"unrecognized slash command", false, false, ModelUnopened, nil},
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
			got, err := chooseYes(sup, row.ID, "haiku 5.5", "")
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
	got, err := chooseYes(sup, row.ID, "haiku 5.5", "")
	if err != nil || got.Outcome != ModelTyped || tap.submitKey != "" || !slices.Equal(tap.keys, []string{"C-u"}) {
		t.Errorf("%+v, %v; submitted with %q; pressed %q", got, err, tap.submitKey, tap.keys)
	}
}

func TestChooseModelThatIsNotOffered(t *testing.T) {
	sup, tap, row := choosingFixture(t, &modelMenuShown{})
	for _, choice := range [][2]string{{"gpt", ""}, {"haiku 5.5", "ultra"}, {"sonnet", "low"}} {
		if _, err := sup.ChooseModel(ctx, row.ID, choice[0], choice[1]); err != ErrNoModel {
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
	r, id := asked(t, "read -r question; echo \"$ANTHROPIC_BASE_URL [$SESSIONBAY_SESSION_ID]\" >> log; echo '"+modelsAnswer+"'; cat > /dev/null\n")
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
		got, err := chooseYes(sup, row.ID, "haiku 5.5", "")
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
	if got, err := chooseYes(sup, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelOpen || len(tap.keys) > 0 {
		t.Errorf("another dialog: %+v, %v; pressed %q", got, err, tap.keys)
	}
}

func TestChooseModelFromTwoDevices(t *testing.T) {
	menu := modelMenuShown{at: 2}
	sup, tap, row := choosingFixture(t, &menu)
	press, others := tap.onKey, 0
	tap.onKey = func(key string) error {
		others++
		if got, err := chooseYes(sup, row.ID, "opus 5.6", ""); err != nil || got != (ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}) {
			t.Errorf("the other: %+v, %v", got, err)
		}
		return press(key)
	}
	if got, err := chooseYes(sup, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelChanged || others == 0 {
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
	if got, err := chooseYes(sup, row.ID, "haiku 5.5", ""); err != nil || got.Outcome != ModelRefused || len(tap.submitted)+len(tap.keys) > 0 {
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
	r, _ := asked(t, "read -r question; echo \"$PWD [$SESSIONBAY_SESSION_ID]\" >> \"${0%/*}/log\"; echo '"+modelsAnswer+"'; cat > /dev/null\n")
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
