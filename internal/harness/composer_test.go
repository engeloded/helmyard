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
