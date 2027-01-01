package harness

import (
	"strings"
	"testing"
)

func TestReadComposer(t *testing.T) {
	const (
		rule   = "\x1b[38;5;244m────────────\n"
		footer = "\x1b[39m  bypass permissions on\n"
	)
	claude := func(rows string) string {
		return "an answer\n" + rule + "\x1b[39m❯\u00a0" + rows + "\n" + rule + footer
	}
	codex := func(rows string) string {
		return "an answer\n" + rule + "\x1b[1m\x1b[39m›\x1b[0m " + rows + "\n" + rule + footer
	}
	for _, tc := range []struct {
		name     string
		text     string
		x, y     int
		scrolled bool
		want     ComposerState
	}{
		{name: "claude, empty", text: claude(""), x: 2, y: 2, want: ComposerEmpty},
		{name: "claude, a suggestion", text: claude("\x1b[2mrun the tests\x1b[0m"), x: 2, y: 2, want: ComposerEmpty},
		{name: "claude, a suggestion over two rows", text: claude("\x1b[2mrun the\ntests\x1b[0m"), x: 2, y: 2, want: ComposerEmpty},
		{name: "claude, a draft", text: claude("hello"), x: 7, y: 2, want: ComposerDraft},
		{name: "claude, a draft with the cursor at its start", text: claude("hello"), x: 2, y: 2, want: ComposerDraft},
		{name: "claude, a draft of spaces", text: claude("   "), x: 5, y: 2, want: ComposerDraft},
		{name: "claude, a draft on the second row", text: claude("\n  hello"), x: 7, y: 3, want: ComposerDraft},
		{name: "claude, an empty first row, cursor on it", text: claude("\n  hello"), x: 2, y: 2, want: ComposerDraft},
		{name: "claude, a draft in a color with a 2", text: claude("\x1b[38;2;1;2;3mhello"), x: 7, y: 2, want: ComposerDraft},
		{name: "claude, a draft with a link", text: claude("\x1b]8;;http://x\x1b\\hello\x1b]8;;\x1b\\"), x: 7, y: 2, want: ComposerDraft},
		{name: "codex, empty", text: codex("\x1b[2mAsk Codex to do anything\x1b[0m"), x: 2, y: 2, want: ComposerEmpty},
		{name: "codex, a draft", text: codex("hello"), x: 7, y: 2, want: ComposerDraft},
		{name: "a dialog", text: "Do you want to proceed?\n❯ 1. Yes\n  2. No\n", x: 0, y: 3, want: ComposerMissing},
		{name: "a shell", text: "$ \n\n", x: 2, y: 0, want: ComposerMissing},
		{name: "an old message above, the cursor elsewhere", text: "❯ hello\n" + rule + "\n\n", x: 0, y: 3, want: ComposerMissing},
		{name: "scrolled up", text: claude(""), x: 2, y: 2, scrolled: true, want: ComposerMissing},
		{name: "a cursor outside the text", text: claude(""), x: 2, y: 90, want: ComposerMissing},
		{name: "a blank pane", text: strings.Repeat("\n", 5), want: ComposerMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReadComposer(Screen{Styled: tc.text, CursorX: tc.x, CursorY: tc.y, Scrolled: tc.scrolled}); got != tc.want {
				t.Fatalf("composer = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestComposerHolds(t *testing.T) {
	box := func(text string) Screen {
		return Screen{Styled: "────\n❯ " + text + "\n────", CursorX: 3, CursorY: 1}
	}
	const text = "do not λ\n\nsecond\tline that wraps\nthird" // 38 characters, 3 line breaks
	for name, tc := range map[string]struct {
		view Screen
		want bool
	}{
		"all of it":           {box("do not λ\n\n  second  line that\n  wraps\n  third"), true},
		"a part taken out":    {box("λ\n\n  second line that wraps\n  third"), false},
		"more typed":          {box("do not λ\n\n  second line that wraps\n  third too"), false},
		"collapsed by claude": {box("[Pasted text #1 +3 lines]"), true},
		"another claude one":  {box("[Pasted text #2 +4 lines]"), false},
		"no line breaks":      {box("[Pasted text #1]"), false},
		"collapsed by codex":  {box("[Pasted Content 38 chars]"), true},
		"another codex one":   {box("[Pasted Content 1200 chars]"), false},
		"collapsed, more":     {box("[Pasted text #1 +3 lines] wait"), false},
		"collapsed twice":     {box("[Pasted text #1 +3 lines][Pasted text #2 +3 lines]"), false},
		"empty":               {box(""), false},
		"no input box":        {Screen{Styled: text}, false},
	} {
		if got := ComposerHolds(tc.view, text, 0); got != tc.want {
			t.Errorf("%s: holds = %v", name, got)
		}
	}
}

// A box too small for the text shows its end.
func TestComposerHoldsATallText(t *testing.T) {
	const text = "do not deploy\na\nb\nc\nd"
	view := func(shown string, above, cursor int) Screen {
		return Screen{Styled: strings.Repeat("\n", above) + "────\n› " + shown + "\n────\n", CursorX: 3, CursorY: above + 1 + cursor}
	}
	for name, tc := range map[string]struct {
		view Screen
		want bool
	}{
		"its end":               {view("a\n  b\n  c\n  d", 3, 3), true},
		"another end":           {view("a\n  b\n  c\n  e", 3, 3), false},
		"a person moved in it":  {view("a\n  b\n  c\n  d", 3, 1), false},
		"a box with room above": {view("deploy\n  a\n  b\n  c\n  d", 30, 4), false},
	} {
		if got := ComposerHolds(tc.view, text, 0); got != tc.want {
			t.Errorf("%s: holds = %v", name, got)
		}
	}
}

// Claude leaves the first rows of a long text out of a low window, and says so in the rule above it. The
// screens are those of Claude 2.1.358 in windows of 45 columns.
func TestBoxCut(t *testing.T) {
	const (
		rule = "─────────────────────────────────────────────\n"
		cut  = "─── ↑ 14 more ───────────────────────────────\n"
		end  = "  juliet79 echo80 golf81 bravo82 juliet83\n  charlie84 charl\n"
	)
	for name, tc := range map[string]struct {
		view Screen
		want bool
	}{
		"a long text":           {Screen{Styled: "an answer\n" + cut + end + rule, CursorX: 17, CursorY: 3}, true},
		"a very low window":     {Screen{Styled: "an answer\n" + cut + strings.TrimSuffix(end, "\n"), CursorX: 17, CursorY: 3}, true},
		"a shell line":          {Screen{Styled: cut + "!" + end[1:] + rule, CursorX: 17, CursorY: 2}, true},
		"scrolled off":          {Screen{Styled: end + rule + "  auto mode on", CursorX: 17, CursorY: 1}, true},
		"only the rule is off":  {Screen{Styled: "❯" + end[1:] + rule, CursorX: 17, CursorY: 1}, true},
		"a shell":               {Screen{Styled: "$ ls\n  a\n" + rule, CursorX: 2, CursorY: 1}, false},
		"no box":                {Screen{Styled: end, CursorX: 17, CursorY: 1}, false},
		"all of it":             {Screen{Styled: "an answer\n" + rule + "❯" + end[1:] + rule, CursorX: 17, CursorY: 3}, false},
		"it is in the answer":   {Screen{Styled: cut + rule + "❯ hello\n" + rule, CursorX: 7, CursorY: 2}, false},
		"scrolled up":           {Screen{Styled: cut + end + rule, CursorX: 17, CursorY: 2, Scrolled: true}, false},
		"no cursor on the pane": {Screen{Styled: cut + end + rule, CursorY: 90}, false},
		"nothing":               {Screen{}, false},
	} {
		if got := BoxCut(tc.view); got != tc.want {
			t.Errorf("%s: cut = %v", name, got)
		}
		if tc.want && !strings.Contains(tc.view.Styled, "❯") && (ComposerHolds(tc.view, "alpha74 juliet79 echo80 golf81 bravo82 juliet83 charlie84 charl", 0) || ShellHolds(tc.view, "!alpha74 juliet79 echo80 golf81 bravo82 juliet83 charlie84 charl")) {
			t.Errorf("%s: a part of the text passes for all of it", name)
		}
	}
}

func TestCodexComposerWithoutRules(t *testing.T) {
	view := Screen{Styled: "› Previous message\n\n• Working (2s • esc to interrupt)\n\n\n\x1b[1m›\x1b[0m \x1b[2mAsk Codex to do anything\x1b[0m\n\n  GPT-6.2 Sol default · ~/work\n  ← for agents · ? for shortcuts", CursorX: 2, CursorY: 5}
	if got := ReadComposer(view); got != ComposerEmpty {
		t.Errorf("empty composer = %d", got)
	}
	view.Styled = "› Previous message\n\n• Working (2s • esc to interrupt)\n\n\x1b[7m› /permissions  choose what Codex is allowed to do\x1b[0m\n\n› /permissions\n\n  GPT-6.2 Sol default · ~/work"
	view.CursorX, view.CursorY = 14, 6
	if !ComposerListsCommand(view, "/permissions") {
		t.Error("native /permissions completion was not recognized")
	}
	view.CursorY -= 2
	if ComposerListsCommand(view, "/permissions") || ReadComposer(view) != ComposerMissing {
		t.Error("the completion row was mistaken for a composer")
	}
}

func TestSettingsCompletionIsAdjacentToTheComposer(t *testing.T) {
	for _, tc := range []struct {
		name, command, screen string
		cursor                int
		want                  bool
	}{
		{"Codex scrollback", "/permissions", "› /permissions  earlier text\n\n• Working (2s • esc to interrupt)\n\n\n› /permissions\n\n  GPT-6.2 Sol default · ~/work", 5, false},
		{"Codex unselected adjacent row", "/permissions", "› /permissions  prior text\n\n› /permissions\n\n  GPT-6.2 Sol default · ~/work", 2, false},
		{"Codex bordered popup", "/permissions", "\x1b[7m› /permissions  choose what Codex is allowed to do\x1b[0m\n────\n› /permissions\n────", 2, true},
		{"Claude popup with other suggestions", "/model", "❯ A previous message\n  ❯ /model  Switch model (currently Sonnet 5.6)\n    /effort  Set the model's effort level\n────\n❯ /model\n────", 4, true},
		{"Claude on the normal screen", "/model", "✻ Worked for 0s\n\n────\n❯ /model\n────\n  ❯ /model            Switch model\n                      (currently Sonnet 5.…\n    /auto-mode-setup  Teach auto mode abou…\n    /effort           Set the model's effo…\n", 3, true},
		{"Claude on the normal screen, another one highlighted", "/model", "────\n❯ /model\n────\n    /model          Switch model\n  ❯ /model-cost     What a model costs", 1, false},
		{"Claude on the normal screen, no list", "/model", "────\n❯ /model\n────\n  ⏵⏵ auto mode on (shift+tab to cycle)\n  ❯ /model  not of a list", 1, false},
		{"Claude earlier output", "/model", "  ❯ /model  earlier text\nClaude is working…\n────\n❯ /model\n────", 3, false},
		{"Claude long name cut short", "/model", "  ❯ /model            Switch model (currently Opus 5.6)\n    …-orchestration   Choose the model for each agent, compare\n                      the model prices and the limits of every …\n    /effort           Set the model's effort level\n────\n❯ /model\n────", 5, true},
		{"Claude many wrapped suggestions", "/model", "  ❯ /model          Switch model\n    /model-0        Choose the model\n                    of each agent\n    /model-1        Choose the model\n                    of each agent\n    /model-2        Choose the model\n                    of each agent\n    /model-3        Choose the model\n                    of each agent\n    /model-4        Choose the model\n                    of each agent\n────\n❯ /model\n────", 12, true},
		{"Claude another one highlighted", "/model", "    /model          Switch model\n  ❯ /model-cost     What a model costs\n────\n❯ /model\n────", 3, false},
		{"Claude output above a blank row", "/model", "  ❯ /model  earlier text\n\n    indented output\n────\n❯ /model\n────", 4, false},
		{"Claude output that is indented less", "/model", "  ❯ /model  earlier text\n  more of it\n────\n❯ /model\n────", 3, false},
		{"Codex wrapped entry", "/model", "\x1b[1;7m› /model  \x1b[0;7mGPT-6.3 Astra · choose model and\x1b[1m\n          \x1b[0;7mreasoning effort\x1b[1m\n\x1b[0m────\n› /model\n────", 3, true},
		{"Codex with other suggestions", "/model", "\x1b[7m› /model  choose a model\x1b[0m\n  /model-cost  what a model costs\n────\n› /model\n────", 3, true},
		{"Codex output above a popup without the command", "/model", "\x1b[7m› /model  earlier text\x1b[0m\n\n  /mention  mention a file\n────\n› /model\n────", 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := Screen{Styled: tc.screen, CursorX: 2 + len(tc.command), CursorY: tc.cursor}
			if got := ComposerListsCommand(view, tc.command); got != tc.want {
				t.Errorf("native completion = %t, want %t", got, tc.want)
			}
		})
	}
}
