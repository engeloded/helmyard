package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screens here are those of Claude 2.1.358.

func TestConfirmationOfAModel(t *testing.T) {
	const rule = "────────────────────────"
	haiku := Model{Runs: "Haiku 5.5", Window: WindowUsual}
	above := func(rows string) string {
		return "✶ Working…\n" + rows + "\n" + rule + "\n❯ a draft\n  of two rows\n" + rule + "\n  ⏵⏵ auto mode on"
	}
	below := func(rows string) string {
		return "✶ Working…\n\n" + rule + "\n❯ \n" + rule + "\n" + rows + "\n\n"
	}
	for name, tc := range map[string]struct {
		screen, effort string
		want           bool
	}{
		"below the box":               {below("  ⏵⏵ auto mode on · esc to interrupt\n      Set model to Haiku 5.5 for this session only"), "", true},
		"with its effort":             {below("  ⏵⏵ auto mode on\n      Set model to Haiku 5.5 for this session only with high effort"), "high", true},
		"with another effort":         {below("  ⏵⏵ auto mode on\n      Set model to Haiku 5.5 for this session only with high effort"), "low", false},
		"in the row of the mode":      {below("  ⏵⏵ auto mode on (shift+tab to cycle)          Set model to Haiku 5.5 for this session only"), "", true},
		"cut before the effort":       {below("  ⏵⏵ auto mode on\n  Set model to Haiku 5.5 for this session only with high …"), "high", true},
		"cut, below the box":          {below("  ⏵⏵ auto mode on\n  Set model to Haiku 5.5 for th…"), "low", true},
		"cut, above the box":          {above("  Set model to Haiku 5.5 for this session …"), "", true},
		"cut in the name":             {below("  ⏵⏵ auto mode on\n  Set model to Hai…"), "", false},
		"saved for all sessions, cut": {below("  ⏵⏵ auto mode on\n  Set model to Haiku 5.5 and saved as yo…"), "", false},
		"another model":               {below("  ⏵⏵ auto mode on\n      Set model to Opus 5.6 for this session only"), "", false},
		"after the key":               {below("  ⏵⏵ auto mode on       Model set to haiku (claude-haiku-5-5) for this session only"), "low", true},
		"after the key, cut":          {above("  Model set to haiku (claude-haiku-5-5) fo…"), "low", true},
		"after the key, id cut":       {below("  ⏵⏵ auto mode on\n  Model set to haiku (claude-ha…"), "", false},
		"after the key, idle":         {above("∷ Model set to haiku (claude-haiku-5-5)\n  for this session only\n\n               ctrl+g to edit in Vim"), "", true},
		"in an answer of Claude":      {above("● It said:\n\n  Set model to Haiku 5.5 for this session only\n"), "", false},
	} {
		rows := strings.Split(tc.screen, "\n")
		want := ModelChoice{Model: haiku, Effort: tc.effort}
		if got := claudeChosen(nil, rows, want); got != tc.want {
			t.Errorf("%s: %t", name, got)
		}
		if claudeChosen(rows, rows, want) {
			t.Errorf("%s: the old confirmation was accepted", name)
		}
	}
}

const menuOverBox = `✶ Working… (10s)

────────────────────────────────────────────
  Select model
  Your pick is the default for new
  sessions. For other models, use --model.
    ↑ 2 more
    3. Fable                  Fable 5.2
  ❯ 4. Sonnet ✔               Sonnet 5.6
    ↓ 1 more

  ◐ Medium effort (default) ←/→ to adjust

  s to use this session only · enter to
  save · esc to cancel

────────────────────────────────────────────
❯ 
────────────────────────────────────────────
  ⏵⏵ auto mode on`

func TestMenuOverTheBox(t *testing.T) {
	menu := WithoutIdleBox(Screen{Styled: menuOverBox, CursorX: 2, CursorY: 8})
	if strings.Contains(menu.Styled, "auto mode on") || !strings.HasSuffix(strings.TrimSpace(menu.Styled), "esc to cancel") || ReadComposer(menu) != ComposerMissing {
		t.Errorf("the box is still there:\n%s", menu.Styled)
	}
	for name, v := range map[string]Screen{
		"the cursor in the box":   {Styled: menuOverBox, CursorX: 2, CursorY: 17},
		"the cursor below it":     {Styled: menuOverBox, CursorX: 2, CursorY: 19},
		"no menu above the box":   {Styled: strings.Replace(menuOverBox, "esc to cancel", "and so on", 1), CursorX: 2, CursorY: 8},
		"scrolled up":             {Styled: menuOverBox, CursorX: 2, CursorY: 8, Scrolled: true},
		"no cursor on the screen": {Styled: menuOverBox, CursorY: 90},
		"nothing":                 {},
	} {
		if got := WithoutIdleBox(v); got != v {
			t.Errorf("%s: changed to\n%s", name, got.Styled)
		}
	}
}

func TestMenuMarksTheChoice(t *testing.T) {
	rows := strings.Split(menuOverBox, "\n")
	sonnet := Model{Name: "Sonnet", Description: "Sonnet 5.6 · Most efficient", Efforts: []string{"low", "medium", "high"}}
	for name, tc := range map[string]struct {
		want ModelChoice
		has  bool
	}{
		"the model":      {ModelChoice{Model: sonnet}, true},
		"with effort":    {ModelChoice{Model: sonnet, Effort: "medium"}, true},
		"another effort": {ModelChoice{Model: sonnet, Effort: "high"}, false},
		"another model":  {ModelChoice{Model: Model{Name: "Fable", Description: "Fable 5.2"}}, false},
	} {
		if got := claudeMenuHas(rows, tc.want); got != tc.has {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestKeyOfTheModelMenu(t *testing.T) {
	for bindings, want := range map[string]string{
		"": "M-p",
		`{"bindings":[{"context":"Chat","bindings":{"ctrl+e":"chat:externalEditor"}}]}`: "M-p",
		`{"bindings":[{"context":"Chat","bindings":{"alt+p":null}}]}`:                   "",
		`{"bindings":[{"context":"Chat","bindings":{"ctrl+m":"chat:modelPicker"}}]}`:    "",
	} {
		dir := t.TempDir()
		if bindings != "" {
			if err := os.WriteFile(filepath.Join(dir, "keybindings.json"), []byte(bindings), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := claudeModelMenuKey(dir); got != want {
			t.Errorf("%s: %q", bindings, got)
		}
	}
}

// Claude can draw the cursor itself, on the first letter of what it suggests.
func TestSuggestionUnderTheCursor(t *testing.T) {
	const rule = "────\n"
	for line, want := range map[string]ComposerState{
		"❯ \x1b[7mT\x1b[0;2mry\x1b[0m \x1b[2m\"how\x1b[0m": ComposerEmpty,
		"❯ \x1b[7mI\x1b[0m \x1b[2mthink\x1b[0m":            ComposerEmpty,
		"❯ \x1b[7mT\x1b[0mry it":                           ComposerDraft,
		"❯ \x1b[7mT\x1b[0m":                                ComposerDraft,
	} {
		if got := ReadComposer(Screen{Styled: rule + line + "\n" + rule, CursorX: 2, CursorY: 1}); got != want {
			t.Errorf("%q: %d", line, got)
		}
	}
}
