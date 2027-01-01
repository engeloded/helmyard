package supervisor

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestFramedScreenChoiceChecksItsCaption(t *testing.T) {
	k := newTalk(t)
	const caption = "▔▔▔ Current settings apply to this report ▔"
	const question = "\n  What should happen next?\n\n  ❯ 1. Wait\n    2. Change settings\n\n  enter to confirm · esc to cancel\n"
	k.view = harness.Screen{Styled: "❯ Previous prompt\n  Earlier output…\n\n" + caption + question, Alternate: true, CursorHidden: true}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.Start || screen.Cut || screen.Text != strings.TrimSuffix(caption+question, "\n") || screen.StartupOptions == nil {
		t.Fatalf("framed choice: %+v, %v", screen, err)
	}
	seen := Seen{Text: screen.Text, Reading: screen.Reading}
	k.view.Styled = strings.Replace(k.view.Styled, "this report", "all reports", 1)
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("changed caption: %q, %v; pressed %q", why, err, k.keys)
	}
	k.view.Styled = caption + question
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.NewReplacer("❯ 1.", "  1.", "  2.", "❯ 2.", "this report", "all reports").Replace(k.view.Styled)
		}
		return nil
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", seen); why != store.RefusedQuestion || err != nil || strings.Join(k.keys, " ") != "Down" {
		t.Fatalf("caption changed during selection: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestFramedUnnumberedChoiceHoldsTheAgent(t *testing.T) {
	k := newTalk(t)
	k.view = harness.Screen{
		Styled:       "❯ Earlier prompt\n\n▔▔▔ Pick a workspace ▔\n  Where should the report go?\n\n  ❯ Home\n    Work\n\n  enter to confirm",
		CursorHidden: true,
	}
	if held, err := k.DialogScreen(ctx, k.row.ID, k.row.ConversationID); err != nil || held != harness.HeldTaken {
		t.Fatalf("watcher sees %v, %v, want a dialog", held, err)
	}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil || screen.StartupOptions.Cancel {
		t.Fatalf("uncancellable framed choice: %+v, %v", screen, err)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", Seen{Text: screen.Text, Reading: screen.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("unadvertised Escape: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestShortFramedCaptionNeedsAnExplicitChoice(t *testing.T) {
	k := newTalk(t)
	k.view = harness.Screen{
		Styled:       "❯ Earlier prompt\n\n Workspace directory too wide for the capti… ▔\n  Continue?\n\n  ❯ 1. Wait\n    2. Continue\n\n  enter to confirm",
		CursorHidden: true,
	}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil {
		t.Fatalf("short caption: %+v, %v", screen, err)
	}
	seen := Seen{Text: screen.Text, Reading: screen.Reading}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("implicit Enter: %q, %v; pressed %q", why, err, k.keys)
	}
	k.closesOnEnter()
	if why, err := k.PressDialogKey(ctx, k.row.ID, "1", seen); why != "" || err != nil || strings.Join(k.keys, " ") != "Enter" {
		t.Fatalf("explicit choice: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestFramedChoiceAfterComposerBeforeTranscript(t *testing.T) {
	k := newSession(t)
	k.view = claudeEmpty
	if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
		t.Fatal(err)
	}
	k.view = harness.Screen{
		Styled:       "❯ First request\n\n▔▔▔ Limit on this account ▔\n  Continue?\n\n  ❯ 1. Wait\n    2. Continue\n\n  enter to confirm",
		CursorHidden: true,
	}
	start, known, err := k.StartScreen(ctx, k.row.ID)
	if err != nil || !known || !start.Wait.InChat() {
		t.Fatalf("first request: %+v, %v, %v", start, known, err)
	}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil {
		t.Fatalf("first request choice: %+v, %v", screen, err)
	}
	k.closesOnEnter()
	if why, err := k.PressDialogKey(ctx, k.row.ID, "1", Seen{Text: screen.Text, Reading: screen.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != "Enter" {
		t.Fatalf("first request answer: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestActiveFramelessChoiceNeedsCursorEvidence(t *testing.T) {
	k := newTalk(t)
	k.inServers.Store(k.row.ID, serversOpen{pid: k.pid})
	const choice = "\n  Which workspace?\n\n  › Home\n    Work\n\n  enter confirm\n"
	k.view = harness.Screen{Styled: choice, CursorHidden: true}
	if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.StartupOptions != nil {
		t.Fatalf("printed choice: %+v, %v", screen, err)
	}
	k.view.Styled = strings.Replace(choice, "› Home", "\x1b[7m› Home\x1b[27m", 1)
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil || screen.Servers != nil || screen.Unread {
		t.Fatalf("live choice after a menu: %+v, %v", screen, err)
	}
}

func TestScreenChoiceCannotFallBackWhenCursorEvidenceDisappears(t *testing.T) {
	k := newTalk(t)
	const choice = "\n  Which workspace?\n\n  › 1. Home\n    2. Work\n\n  enter confirm · esc back\n"
	k.view = harness.Screen{Styled: strings.Replace(choice, "› 1. Home", "\x1b[7m› 1. Home\x1b[27m", 1), CursorHidden: true}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil {
		t.Fatalf("live choice: %+v, %v", screen, err)
	}
	k.view.Styled = choice
	if why, err := k.PressDialogKey(ctx, k.row.ID, "1", Seen{Text: screen.Text, Reading: screen.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("lost cursor evidence: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestInlineChoiceIgnoresChangingOutsideStatus(t *testing.T) {
	k := newTalk(t)
	rule := strings.Repeat("─", 80)
	k.view = harness.Screen{
		Styled: "❯ Earlier prompt\n\n" + rule + "\n  Which workspace?\n\n  ❯ 1. Home\n    2. Work\n\nenter to confirm · esc to cancel\nOne helper is active",
		Cols:   80, CursorX: 2, CursorY: 5, CursorHidden: true, History: true,
	}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil || strings.Contains(screen.Text, "helper is active") {
		t.Fatalf("inline choice: %+v, %v", screen, err)
	}
	k.view.Styled = strings.Replace(k.view.Styled, "One helper is active", "Two helpers are active", 1)
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.NewReplacer("❯ 1.", "  1.", "  2.", "❯ 2.", "Two helpers are active", "Three helpers are active").Replace(k.view.Styled)
			k.view.CursorY++
		}
		return nil
	}
	k.closesOnEnter()
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", Seen{Text: screen.Text, Reading: screen.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("choice with changing status: %q, %v; pressed %q", why, err, k.keys)
	}
}

func TestInlineUnnumberedChoiceSurvivesStatusAppearingOrDisappearing(t *testing.T) {
	for name, tails := range map[string][2]string{
		"appears":    {"\n\n", "\nOne helper is active"},
		"disappears": {"\nOne helper is active", "\n\n"},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			prefix := "❯ An earlier question\n\n" + strings.Repeat("─", 80) + "\n  Which workspace?\n\n"
			const footer = "\n\n  enter to confirm · esc to cancel"
			k.view = harness.Screen{
				Styled: prefix + "  ❯ Home\n    Work" + footer + tails[0],
				Cols:   80, CursorX: 2, CursorY: 5, CursorHidden: true, History: true,
			}
			screen, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil || screen.StartupOptions == nil {
				t.Fatalf("inline choice: %+v, %v", screen, err)
			}
			k.onKey = func(key string) error {
				if key == "Down" {
					k.view.Styled = prefix + "    Home\n  ❯ Work" + footer + tails[1]
					k.view.CursorY++
				}
				return nil
			}
			k.closesOnEnter()
			if why, err := k.ChooseDialogLine(ctx, k.row.ID, "Work", Seen{Text: screen.Text, Reading: screen.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
				t.Fatalf("choose line as status %s: %q, %v; pressed %q", name, why, err, k.keys)
			}
		})
	}
}

func TestAccountSwitchStartupChoice(t *testing.T) {
	t.Run("before transcript", func(t *testing.T) {
		checkAccountSwitchStartupChoice(t, newSession(t), false)
	})
	t.Run("resumed with transcript", func(t *testing.T) {
		k := newTalk(t)
		k.endByItself(k.started(1), k.row)
		k.reconcile()
		if result, err := k.Resume(ctx, k.row.ID, ""); err != nil || result.AlreadyRunning {
			t.Fatalf("resume: %+v, %v", result, err)
		}
		k.pid = k.started(2).PID
		k.in(t, k.row.ConversationID, "", time.Time{})
		checkAccountSwitchStartupChoice(t, k, true)
	})
	t.Run("opened from history", func(t *testing.T) {
		k := newTalk(t)
		history := k.foreign(store.HarnessClaude, k.work())
		result, err := k.ResumeConversation(ctx, history, k.request("plain-claude"), store.PermissionAsk)
		if err != nil || result.AlreadyRunning {
			t.Fatalf("open history: %+v, %v", result, err)
		}
		k.row, k.pid = result.Session, k.started(2).PID
		k.path, err = harness.Transcript(k.row.Harness, k.configDir(k.row), history)
		if err != nil {
			t.Fatal(err)
		}
		k.in(t, history, "", time.Time{})
		checkAccountSwitchStartupChoice(t, k, true)
	})
}

func checkAccountSwitchStartupChoice(t *testing.T, k *talk, resumed bool) {
	t.Helper()
	const first = "Exit the agent"
	const second = "Copy to another account and continue"
	question := strings.Repeat("─", 80) + "\n  This session belongs to another account\n\n" +
		"  Started as   API key (environment)\n  Using        API key (helper)\n\n" +
		"  To go back, exit, switch accounts, then resume.\n\n"
	const footer = "\n\n  enter to confirm · esc to exit\n\n"
	k.view = harness.Screen{
		Styled: question + "  ❯ " + first + "\n    " + second + footer,
		Cols:   80, CursorY: 12, CursorHidden: true,
	}
	start, known, err := k.StartScreen(ctx, k.row.ID)
	if err != nil || !known || start.Wait.Kind != harness.StartupChoiceKind {
		t.Fatalf("account switch startup: %+v, known=%t, err=%v", start, known, err)
	}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.StartupOptions == nil || screen.Cut {
		t.Fatalf("account switch choice: %+v, %v", screen, err)
	}
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = question + "    " + first + "\n  ❯ " + second + footer
		}
		return nil
	}
	seen := Seen{Text: screen.Text, Reading: screen.Reading}
	if resumed {
		to, _, err := k.dialogRecipient(ctx, k.row.ID)
		if err != nil {
			t.Fatal(err)
		}
		k.steps.note(k.row.ID, to.pane.PID, strings.Split(screen.Text, "\n"))
		held, err := k.DialogScreen(ctx, k.row.ID, k.row.ConversationID)
		if err != nil || held != harness.HeldTaken || !k.steps.waits(k.row.ID, to.pane.PID) {
			t.Fatalf("watcher cleared an arrow step without cursor movement: held=%v, err=%v", held, err)
		}
		k.steps.arrived(k.row.ID)
		info, err := os.Stat(k.path)
		if err != nil {
			t.Fatal(err)
		}
		k.write(t, claudeStarted)
		if why, err := k.ChooseDialogLine(ctx, k.row.ID, second, seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
			t.Fatalf("answer after transcript changed: %q, %v; pressed %q", why, err, k.keys)
		}
		start, _, err = k.StartScreen(ctx, k.row.ID)
		if err != nil || start.Wait.InChat() {
			t.Fatalf("answerable after transcript changed: %+v, %v", start, err)
		}
		restore := func() {
			t.Helper()
			k.write(t, claudeFinished)
			if err := os.Chtimes(k.path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}
		restore()
		move := k.onKey
		k.onKey = func(key string) error {
			if key == "Down" {
				k.write(t, claudeStarted)
			}
			return move(key)
		}
		if why, err := k.ChooseDialogLine(ctx, k.row.ID, second, seen); why != store.RefusedQuestion || err != nil || strings.Join(k.keys, " ") != "Down" {
			t.Fatalf("transcript changed during selection: %q, %v; pressed %q", why, err, k.keys)
		}
		restore()
		// Let the supervisor see that Down arrived before moving back to the first choice.
		if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.StartupOptions == nil {
			t.Fatalf("read after restoring startup: %+v, %v", screen, err)
		}
		k.onKey, k.keys = move, nil
		k.view.Styled = question + "  ❯ " + first + "\n    " + second + footer
		screen, err = k.AgentScreen(ctx, k.row.ID)
		if err != nil || screen.StartupOptions == nil {
			t.Fatalf("read first choice again: %+v, %v", screen, err)
		}
		seen = Seen{Text: screen.Text, Reading: screen.Reading}
	}
	k.closesOnEnter()
	if why, err := k.ChooseDialogLine(ctx, k.row.ID, second, seen); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("account switch answer: %q, %v; pressed %q", why, err, k.keys)
	}
}
