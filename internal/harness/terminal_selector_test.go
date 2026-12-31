package harness

import (
	"strings"
	"testing"
)

func TestInlineTerminalSelectorBelowFullWidthRule(t *testing.T) {
	rule := strings.Repeat("─", 80)
	header := "  Choose what to do with this report"
	options := "  ❯ 1. Keep waiting\n    2. Continue now\n    3. Return to editing"
	hints := "  enter to confirm · esc to cancel"
	for name, tail := range map[string]string{
		"at the bottom of scrollback": "\n",
		"with an outer status line":   "\nThe helper is still working in the background\n",
		"with wrapped outer status":   "\nThe helper is still working in the backgrou\nnd\n",
	} {
		t.Run(name, func(t *testing.T) {
			view := Screen{
				Styled: strings.Join([]string{"Earlier output said select login method…", "❯ Previous request", "", rule, header, "", options, "", hints}, "\n") + tail,
				Cols:   80, CursorX: 2, CursorY: 6, CursorHidden: true, History: true,
			}
			start := ReadStart(view)
			rows, choice, framed, ok := ReadScreenChoice(view)
			if start.Wait.Kind != StartupChoiceKind || !ok || !framed || choice.End-choice.First != 3 || !choice.Cancel || rows[0] != rule {
				t.Fatalf("choice not recognized: wait=%+v choice=%+v framed=%t ok=%t", start.Wait, choice, framed, ok)
			}
			if _, _, _, active := ReadActiveScreenChoice(view); !active {
				t.Fatal("the choice was not recognized during a conversation")
			}
			outside := view
			outside.CursorY++
			if _, _, _, ok := ReadScreenChoice(outside); ok {
				t.Fatal("hidden cursor away from the marked row accepted an ordinary separator as an opening frame")
			}
			short := view
			short.Styled = strings.Replace(short.Styled, "Continue now", "Continue…", 1)
			if _, _, _, ok := ReadScreenChoice(short); ok {
				t.Fatal("a shortened answer was accepted")
			}
			short = view
			short.Styled = strings.Replace(short.Styled, rule, rule+" caption", 1)
			if _, _, _, ok := ReadScreenChoice(short); ok {
				t.Fatal("a non-frame rule was accepted")
			}
			if tail != "\n" {
				notice := view
				notice.Styled = strings.Replace(notice.Styled, "The helper", "  The helper", 1)
				if _, _, _, ok := ReadScreenChoice(notice); ok {
					t.Fatal("an indented row within the dialog was treated as an outer status line")
				}
			}
		})
	}
}

func TestInlineFrameKeepsReservedStartupQuestionsInTerminal(t *testing.T) {
	view := Screen{
		Styled: "Update available\n" + strings.Repeat("─", 80) +
			"\n  Select an action\n\n  › 1. Update now\n    2. Skip until next version\n\n  enter to confirm\n",
		Cols: 80, CursorX: 2, CursorY: 4, CursorHidden: true,
	}
	if got := ReadStart(view); got.Wait.Kind != "update" || got.Wait.InChat() {
		t.Fatalf("update became answerable: %+v", got)
	}
}

func TestInlineTerminalSelectorWithSpacedChoices(t *testing.T) {
	rule := strings.Repeat("━", 40)
	view := Screen{
		Styled: strings.Join([]string{
			"❯ Earlier input", rule, "  Choose how to proceed",
			"    1. A longer choice", "       that wraps", "", "  ❯ 2. Go back",
			"  enter to confirm · esc to cancel",
		}, "\n"),
		Cols: 40, CursorX: 2, CursorY: 6, CursorHidden: true, History: true,
	}
	rows, choices, framed, ok := ReadScreenChoice(view)
	if !ok || !framed || choices.First != 2 || choices.End != 6 || rows[choices.First+1] != "       that wraps" {
		t.Fatalf("spaced choices: %+v, framed=%t ok=%t", choices, framed, ok)
	}
}

func TestInlineFrameKeepsAnEscapeHintAtTheEdge(t *testing.T) {
	for _, footer := range []string{"  enter to confirm\nesc to cancel", "enter to confirm · esc to cancel"} {
		view := Screen{
			Styled: strings.Repeat("─", 40) + "\n  Choose an action\n\n  › 1. Wait\n    2. Leave\n\n" + footer + "\nOutside status",
			Cols:   40, CursorX: 2, CursorY: 3, CursorHidden: true,
		}
		rows, got, _, ok := ReadScreenChoice(view)
		if !ok || !got.Cancel || rows[len(rows)-1] == "Outside status" {
			t.Fatalf("Escape hint at the edge was lost or included outer status: %+v ok=%t", got, ok)
		}
	}
}

func TestSpacedSelectorRejectsAmbiguousParagraph(t *testing.T) {
	view := Screen{
		Styled:  "Choose an action\n\n  › 1. Wait\n\n       This may be separate\n    2. Leave\n\n  enter to confirm",
		CursorX: 2, CursorY: 2,
	}
	if _, _, _, ok := ReadScreenChoice(view); ok {
		t.Fatal("selector accepted a paragraph that would split the clickable list")
	}
}

func TestStandaloneSelectorWithOpeningRuleAndHiddenCursor(t *testing.T) {
	view := Screen{
		Styled: strings.Repeat("─", 80) + "\n  Choose an account\n\n  ❯ Exit\n    Continue\n\n  enter to confirm · esc to exit\n",
		Cols:   80, CursorY: 6, CursorHidden: true,
	}
	if _, _, _, ok := ReadActiveScreenChoice(view); ok {
		t.Fatal("a plain rule alone is insufficient cursor evidence during a conversation")
	}
	if _, _, framed, ok := ReadScreenChoice(view); !ok || framed {
		t.Fatalf("standalone startup choice: framed=%t ok=%t", framed, ok)
	}
	withHistory := view
	withHistory.History = true
	redrawn := withHistory
	redrawn.Styled += "\n\n"
	if _, options, framed, ok := ReadScreenChoice(redrawn); !ok || framed || !options.StartupOnly {
		t.Fatalf("complete redraw above scrollback: framed=%t ok=%t", framed, ok)
	}
	withStatus := view
	withStatus.Styled += "Earlier work is still running"
	for name, incomplete := range map[string]Screen{"scrollback": withHistory, "outside status": withStatus} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, ok := ReadScreenChoice(incomplete); ok {
				t.Fatal("accepted a selector without evidence that it occupies the entire startup screen")
			}
		})
	}
}
