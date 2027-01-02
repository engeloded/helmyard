package supervisor

import (
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// What an agent shows without a pane stays as it is, whatever lines are in it.
func TestWithoutSidePaneLosesNothing(t *testing.T) {
	for _, file := range []string{"no_side_pane_screens.txt", "screens.txt", "subagent_screens.txt", "dialog_screens.txt", "no_dialog_screens.txt"} {
		for name, view := range recordedScreens(t, file) {
			if harness.WithoutSidePane(view) != view {
				t.Errorf("%s: %s was cut", file, name)
			}
		}
	}
	box := "────────────────────────────────────────────────────────────\n❯ \n────────────────────────────────────────────────────────────\n  ? for shortcuts"
	dialog := "────────────────────────────────────────────────────────────\n Bash command\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n esc to cancel"
	table := strings.Repeat("  │ 你好                       │ a cell of a table  │\n  ├────────────────────────────┼────────────────────┤\n", 8)
	split := strings.Repeat("  left of a split tmux window  │ right of it\n", 15)
	code := strings.Repeat("      12 +  fmt.Println(\"a very long line of code │ b\")\n", 15)
	for name, text := range map[string]string{
		"a table":                    table + "\n" + box,
		"a table up to the box":      table + box,
		"a table above a dialog":     table + "\n" + dialog,
		"a table up to a dialog":     table + dialog,
		"a split window":             split + "\n" + box,
		"a split window up to a box": split + box,
		"one above a dialog":         split + dialog,
		"code":                       code + "\n" + box,
		"code above a dialog":        code + "\n" + dialog,
		"a line in a dialog":         strings.Replace(dialog, " Bash command\n", " Bash command\n"+split, 1),
	} {
		if view := (harness.Screen{Styled: text, CursorX: 2, CursorY: strings.Count(text, "\n") - 2}); harness.WithoutSidePane(view) != view {
			t.Errorf("%s was cut", name)
		}
	}
}

// When nobody can tell whether it is a pane, there is nothing to choose and nowhere to write.
func TestWithoutSidePaneUnsure(t *testing.T) {
	left := func(rows ...string) string {
		for i, row := range rows {
			rows[i] = row + strings.Repeat(" ", 40-len([]rune(row))) + "│ of the pane"
		}
		return strings.Join(rows, "\n")
	}
	rule := strings.Repeat("─", 40)
	for name, view := range map[string]harness.Screen{
		"not beside the first rows":      {Styled: "● Reading\n" + left("", rule, " Do you want to proceed?", " ❯ 1. Yes", " esc to cancel")},
		"no rule in sight":               {Styled: left(" Do you want to proceed?", " ❯ 1. Yes", " esc to cancel")},
		"two lines from top to bottom":   {Styled: strings.ReplaceAll(left("", rule, " ❯ 1. Yes", " esc to cancel"), "│ of", "│"+strings.Repeat("─", 30)+"│ of")},
		"the line is not in each row":    {Styled: left("", rule, " Do you want to proceed?", " ❯ 1. Yes") + "\n esc to cancel"},
		"the cursor is beside a message": {Styled: left("❯ Hello", "") + "\n" + strings.Repeat("─", 60) + "\n❯ \n" + strings.Repeat("─", 60), CursorX: 44, CursorY: 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := harness.WithoutSidePane(view)
			want := harness.Screen{Side: harness.SideUnsure}
			if name == "the cursor is beside a message" {
				want.Side = harness.SideFocused
			}
			if _, no := dialogIn(got); got != want || no == "" || want.Side == harness.SideUnsure && boxShown(got) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// Each reader finds beside a pane what it finds without one.
func TestReadersBesideASidePane(t *testing.T) {
	screens := recordedScreens(t, "side_pane_screens.txt")
	view := func(name string) harness.Screen {
		v, ok := screens[name]
		if !ok {
			t.Fatalf("no %s", name)
		}
		v.Styled = strings.TrimSuffix(v.Styled, "\n")
		return harness.WithoutSidePane(v)
	}
	for name, want := range map[string]harness.ComposerState{"idle-120": harness.ComposerEmpty, "working-119": harness.ComposerEmpty, "named-120": harness.ComposerEmpty, "draft-200": harness.ComposerDraft, "comment-200": harness.ComposerElsewhere, "codex-focused-200": harness.ComposerElsewhere, "codex-focused-130": harness.ComposerElsewhere, "codex-idle-200": harness.ComposerEmpty, "codex-draft-200": harness.ComposerDraft, "codex-draft-130": harness.ComposerDraft} {
		if got := harness.ReadComposer(view(name)); got != want {
			t.Errorf("%s: message box %d, want %d", name, got, want)
		}
	}
	if !harness.ComposerHolds(view("draft-200"), "hello there", 0) {
		t.Error("the draft is not all of the message box")
	}
	const codexDraft = "a draft that says hello to the people of the shop and goes on for quite a while so that it has to wrap at some point, since the box beside the pane is narrower than one thinks 你好"
	for _, name := range []string{"codex-draft-200", "codex-draft-130"} {
		if !harness.ComposerHolds(view(name), codexDraft, 0) {
			t.Errorf("%s: the draft is not all of the message box", name)
		}
	}

	bare := recordedScreens(t, "no_side_pane_screens.txt")["permission-wide-120"]
	for _, name := range []string{"permission-120", "permission-long-120", "permission-wide-119", "permission-wide-120", "permission-wide-200"} {
		rows, no := dialogIn(view(name))
		if no != "" {
			t.Errorf("%s: no dialog: %s", name, no)
			continue
		}
		var numbered []string
		for _, row := range dialogPart(rows) {
			if numberedRow.MatchString(row) {
				numbered = append(numbered, strings.Trim(row, " ❯"))
			}
		}
		if len(numbered) != 4 || numbered[0] != "1. Yes" || numbered[3] != "4. No" {
			t.Errorf("%s: choices %q", name, numbered)
		}
	}
	if rows, no := dialogIn(bare); no != "" || len(dialogPart(rows)) == 0 {
		t.Errorf("without a pane: %s", no)
	}

	drink := chat.Question{Text: "咖啡还是茶?"}
	for _, name := range []string{"question-long-120", "questions-wide-119", "questions-wide-120", "questions-wide-200"} {
		p, ok := readQuestionPage(view(name))
		if !ok || len(p.lines) != 3 || p.cursor != 1 || p.lines[2].text() != plain(ownWords) {
			t.Errorf("%s: %+v, %t", name, p, ok)
		}
		if strings.HasPrefix(name, "questions") && p.text != plain(drink.Text) {
			t.Errorf("%s asks %q", name, p.text)
		}
	}
}

// Something may hold the agent there, which nobody can choose in from Chat.
func TestAgentScreenUnsure(t *testing.T) {
	k := newTalk(t)
	for name, c := range map[string]struct {
		shown harness.Screen
		want  AgentScreen
	}{
		"unsure":           {harness.Screen{Side: harness.SideUnsure}, AgentScreen{Hold: HoldUnknown}},
		"unsure, scrolled": {harness.Screen{Side: harness.SideUnsure, Scrolled: true}, AgentScreen{Hold: HoldUnknown}},
		"in the pane":      {harness.Screen{Side: harness.SideFocused}, AgentScreen{}},
		"nothing drawn":    {harness.Screen{}, AgentScreen{}},
	} {
		k.view = c.shown
		if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got != c.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		if got, err := k.DialogScreen(ctx, k.row.ID, k.row.ConversationID); err != nil || got != harness.HeldUnknown {
			t.Errorf("%s: dialog %v, %v", name, got, err)
		}
	}
	k.view = harness.Screen{Side: harness.SideUnsure}
	if got, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seenNow(k.Supervisor, "1. Yes")); err != nil || got != store.RefusedQuestion || len(k.keys) > 0 {
		t.Errorf("key: %q, %v, pressed %q", got, err, k.keys)
	}
}

// A side pane has a message box of its own, for comments. No key from Chat may reach it.
func TestSidePaneTakesNoKey(t *testing.T) {
	for _, name := range []string{"comment-200", "codex-focused-200", "codex-focused-130"} {
		view := recordedScreens(t, "side_pane_screens.txt")[name]
		view.Styled = strings.TrimSuffix(view.Styled, "\n")
		k := newTalk(t)
		k.view = harness.WithoutSidePane(view)
		for _, text := range []string{"hello", "/clear"} {
			if sent := k.send(t, UserMessage{Text: text}); sent.Reason != store.RefusedSidePane {
				t.Errorf("%s: %s: %+v", name, text, sent)
			}
		}
		if got, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seenNow(k.Supervisor, "1. Yes")); err != nil || got != store.RefusedSidePane {
			t.Errorf("%s: key: %q, %v", name, got, err)
		}
		k.write(t, claudeWorking)
		if got, err := k.StopAgent(ctx, k.row.ID, nil, true); err != nil || got.Reason != store.RefusedSidePane {
			t.Errorf("%s: stop: %+v, %v", name, got, err)
		}
		if len(k.keys) > 0 {
			t.Errorf("%s: pressed %q", name, k.keys)
		}
	}
}
