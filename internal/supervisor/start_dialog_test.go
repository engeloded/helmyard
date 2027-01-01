package supervisor

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

const codexTrust = " Folder access\n /work/new\n\n Trust this folder? Codex can read, edit, and run files here.\n\n › 1. Trust and continue\n   2. Back\n\n enter continue · esc back\n"

func claudeTrust(at int) harness.Screen {
	lines := []string{"No, exit", "Yes, I trust this folder"}
	for i := range lines {
		mark := "  "
		if i == at {
			mark = "❯ "
		}
		lines[i] = " " + mark + lines[i]
	}
	return harness.Screen{Styled: "────────\n Trust this folder?\n\n /work/new\n\n" + strings.Join(lines, "\n") + "\n\n enter to confirm · esc to cancel\n", CursorX: 1, CursorY: 5 + at}
}

// A question at the start about what the agent may do is shown and answered in Chat too: once,
// and only on the screen that the user read.
func TestStartQuestionIsAnsweredInChat(t *testing.T) {
	k := newTalk(t)
	seen := func(v harness.Screen) string { return v.Styled[strings.Index(v.Styled, "Trust this folder?"):] }
	read := func(t *testing.T) AgentScreen {
		t.Helper()
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || !got.Start || got.Hold == HoldNone || got.Reading == "" || !strings.Contains(got.Text, "/work/new") {
			t.Fatalf("%+v, %v", got, err)
		}
		return got
	}

	k.in(t, "", "", time.Time{})
	at := 0
	k.view = claudeTrust(at)
	k.onKey = func(key string) error {
		if key == "Down" {
			at++
			k.view = claudeTrust(at)
		}
		return nil
	}
	got := read(t)
	answer := Seen{Text: seen(claudeTrust(0)), Reading: got.Reading}
	if refusal, err := k.ChooseDialogLine(ctx, k.row.ID, "Yes, I trust this folder", answer); refusal != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("%q, %v; pressed %q", refusal, err, k.keys)
	}
	if refusal, err := k.PressDialogKey(ctx, k.row.ID, "Enter", answer); err != nil || refusal == "" || len(k.keys) != 2 {
		t.Fatalf("a second answer: %q, %v; pressed %q", refusal, err, k.keys)
	}

	k.fresh(t)
	k.in(t, "", "", time.Time{})
	k.view = harness.Screen{Styled: codexTrust, CursorX: 1, CursorY: 5}
	k.closesOnEnter()
	got = read(t)
	changed := Seen{Text: strings.Replace(seen(k.view), "Back", "Quit", 1), Reading: got.Reading}
	if refusal, err := k.PressDialogKey(ctx, k.row.ID, "1", changed); err != nil || refusal != store.RefusedQuestion || len(k.keys) > 0 {
		t.Fatalf("another screen than seen: %q, %v; pressed %q", refusal, err, k.keys)
	}
	if refusal, err := k.PressDialogKey(ctx, k.row.ID, "1", Seen{Text: seen(k.view), Reading: got.Reading}); refusal != "" || err != nil || strings.Join(k.keys, " ") != "Enter" {
		t.Fatalf("%q, %v; pressed %q", refusal, err, k.keys)
	}
}

func TestGenericStartupChoiceUsesEntireScreen(t *testing.T) {
	k := newTalk(t)
	k.in(t, "", "", time.Time{})
	const question = "Trust this repository?\n\n /work/new\n\n Files here can run code without asking. Learn more\n\n ❯ No, exit\n   Yes, I trust this repository\n\n enter to confirm · esc to cancel"
	k.view = harness.Screen{Styled: question + "\n\n", CursorX: 1, CursorY: 6}
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || !got.Start || got.Cut || !strings.Contains(got.Text, "Trust this repository?") {
		t.Fatalf("question in Chat: %+v, %v", got, err)
	}
	seen := Seen{got.Text, got.Reading}
	k.view.Styled = " Another checkout is affected.\n" + k.view.Styled
	if why, err := k.ChooseDialogLine(ctx, k.row.ID, "Yes, I trust this repository", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("changed scope: %q, %v; pressed %q", why, err, k.keys)
	}
	k.view.Styled = question + "\n\n"
	k.view.Roomy = true
	k.view.Styled = strings.Replace(question, "Files here can run code without asking. Learn more", "More details…", 1) + "\n\n"
	if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.Start {
		t.Fatalf("truncated question is actionable: %+v, %v", screen, err)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seenNow(k.Supervisor, k.view.Styled)); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("truncated prompt: %q, %v; pressed %q", why, err, k.keys)
	}
	k.view.Styled = question + "\n\n"
	k.view.CursorY = 11
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("printed output: %q, %v; pressed %q", why, err, k.keys)
	}
	k.view.CursorY = 6
	if why, err := k.ChooseDialogLine(ctx, k.row.ID, "/work/new", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("non-option: %q, %v; pressed %q", why, err, k.keys)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "y", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("unadvertised key: %q, %v; pressed %q", why, err, k.keys)
	}
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.NewReplacer("❯ No", "  No", "  Yes", "❯ Yes").Replace(k.view.Styled)
			k.view.CursorY = 7
		}
		return nil
	}
	if why, err := k.ChooseDialogLine(ctx, k.row.ID, "Yes, I trust this repository", seen); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("choose: %q, %v; pressed %q", why, err, k.keys)
	}
	after := Seen{k.view.Styled, got.Reading}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Enter", after); why != store.RefusedAnswered || err != nil || len(k.keys) != 2 {
		t.Fatalf("repeated answer: %q, %v; pressed %q", why, err, k.keys)
	}
}

// A login, and what is not known, stay with the terminal.
func TestStartQuestionsForTheTerminal(t *testing.T) {
	k := newTalk(t)
	for name, screen := range map[string]string{
		"a login":     " Select login method:\n ❯ 1. Claude account with subscription\n   2. Anthropic Console account\n\n esc to cancel",
		"first setup": " Choose the text style\n ❯ 1. Auto\n\n enter to continue · esc to cancel",
		"a new one":   " May I?\n ❯ 1. Yes\n\n enter to confirm · esc to cancel",
	} {
		k.fresh(t)
		k.in(t, "", "", time.Time{})
		k.view = harness.Screen{Styled: screen, CursorX: 1, CursorY: 1}
		got, err := k.AgentScreen(ctx, k.row.ID)
		refusal, keyErr := k.PressDialogKey(ctx, k.row.ID, "1", seenNow(k.Supervisor, screen))
		if err != nil || got != (AgentScreen{}) || keyErr != nil || refusal != store.RefusedQuestion || len(k.keys) > 0 {
			t.Errorf("%s: %+v %v, %q %v; pressed %q", name, got, err, refusal, keyErr, k.keys)
		}
	}
}

// Ready is what the page holds a message for: the message box, with nothing asked.
func TestAgentReady(t *testing.T) {
	k := newTalk(t)
	want := func(name string, ready bool) {
		t.Helper()
		if got, err := k.AgentReady(ctx, k.row.ID); got != ready || err != nil {
			t.Errorf("%s: %v, %v, want %v", name, got, err, ready)
		}
	}
	// A conversation from before this run, as one that is resumed.
	old := func() {
		t.Helper()
		before := k.run(k.row.ID).StartedAt.Add(-time.Hour)
		if err := os.Chtimes(k.path, before, before); err != nil {
			t.Fatal(err)
		}
	}
	old()
	k.view = harness.Screen{Styled: "\n\n"}
	want("nothing drawn yet", false)
	k.view = claudeTrust(0)
	want("a question", false)
	k.view = harness.Screen{Styled: "────\n❯\u00a0\n────\n  Not logged in · run /login", CursorX: 2, CursorY: 1}
	want("logged out", false)
	k.view = claudeEmpty
	want("the box", true)
	k.view = permissionShown
	want("a dialog later", true)

	k = newTalk(t)
	k.view = permissionShown
	want("it has written in this run, such as before a restart of the daemon", true)
}

// With a conversation no screen is a question of the start, whatever words it has: what is cut off
// there must not count as whole.
func TestNoStartQuestionWithAConversation(t *testing.T) {
	k := newTalk(t)
	k.view = harness.Screen{Styled: " echo 'hooks need review'\n ❯ 1. Yes\n   2. No\n\n enter to confirm · esc to cancel\n", CursorX: 1, CursorY: 1}
	if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got.Start || got.Text == "" {
		t.Fatalf("%+v, %v", got, err)
	}
}

// Without its first line nobody has seen all that is asked: that is for the terminal.
func TestStartQuestionWithoutItsFirstLine(t *testing.T) {
	k := newTalk(t)
	k.in(t, "", "", time.Time{})
	const cut = "   2 hooks are new or changed.\n Hooks need review\n › 1. Review hooks\n   2. Trust all and continue\n enter confirm · esc skip"
	k.view = harness.Screen{Styled: cut, CursorX: 1, CursorY: 2}
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || got.Start || !got.Cut {
		t.Fatalf("%+v, %v", got, err)
	}
	refusal, err := k.PressDialogKey(ctx, k.row.ID, "2", Seen{Text: cut, Reading: got.Reading})
	if err != nil || refusal != store.RefusedQuestion || len(k.keys) > 0 {
		t.Fatalf("%q, %v; pressed %q", refusal, err, k.keys)
	}
}

// newSession is one whose agent is past its start and has no conversation yet.
func newSession(t *testing.T) *talk {
	t.Helper()
	k := newTalk(t)
	k.write(t, "")
	return k
}

// A menu that a command from Chat opened is one also before the first message: it can be used and
// closed. The setup of the agent is known then too.
func TestMenuInANewSession(t *testing.T) {
	screens := recordedScreens(t, "new_session_screens.txt")
	for name, tc := range map[string]struct {
		key  string
		want Hold
	}{
		"claude-status": {"Down", HoldPage}, "claude-permissions": {"Right", HoldMenu}, "claude-config-list": {"Space", HoldMenu},
		"codex-hooks": {"Enter", HoldMenu}, "codex-plugins": {"Down", HoldMenu},
	} {
		t.Run(name, func(t *testing.T) {
			key := tc.key
			k := newSession(t)
			k.view = claudeEmpty // it has started
			if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
				t.Fatal(err)
			}
			k.view = screens[name]
			if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got.Hold != HoldNone || got.Text != "" {
				t.Fatalf("before anybody opened it: %+v, %v", got, err)
			}
			seen := seenNow(k.Supervisor, k.view.Styled)
			if why, err := k.PressDialogKey(ctx, k.row.ID, key, seen); err != nil || why != store.RefusedQuestion || len(k.keys) > 0 {
				t.Fatalf("before anybody opened it: %q, %v; pressed %q", why, err, k.keys)
			}
			opensMenu(t, k.Supervisor, k.row.ID, k.view)
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil || got.Hold != tc.want || got.Text == "" || got.Cut || got.Start {
				t.Fatalf("%+v, %v", got, err)
			}
			if why, err := k.PressDialogKey(ctx, k.row.ID, key, Seen{got.Text, got.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != key {
				t.Fatalf("%q, %v; pressed %q", why, err, k.keys)
			}
		})
	}
	k := newSession(t)
	k.view = harness.Screen{Styled: " ▐▛███▛█   Claude Code v2.1.358\n▝▜██████▀  Opus 5.6 · API Usage Billing\n\n  ◐ medium · /effort\n────────\n❯\u00a0\n────────\n  ⏸ manual mode on · ? for shortcuts", CursorX: 2, CursorY: 5}
	if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got.Hold != HoldNone || got.Now.Effort != "medium" || got.Began.Model != "Opus 5.6" {
		t.Fatalf("the message box: %+v, %v", got, err)
	}
}

// What asks in the place of that menu later is no menu, so nobody can approve it from Chat.
func TestAnotherDialogInANewSession(t *testing.T) {
	shorten(t, map[*time.Duration]time.Duration{&menuDraws: 0})
	screens := recordedScreens(t, "new_session_screens.txt")
	asks := " Allow this?\n\n › 1. Yes\n   2. No\n\n enter confirm · esc cancel\n"
	for name, now := range map[string]string{
		"claude-permissions": strings.Repeat("▔", 80) + "\n" + asks,
		"codex-hooks":        above(screens["codex-hooks"], "  Hooks\n") + asks,
		"codex-plugins":      above(screens["codex-plugins"], "  Plugins\n") + strings.Replace(asks, "\n\n ›", "\n\n\n ›", 1),
	} {
		k := newSession(t)
		opensMenu(t, k.Supervisor, k.row.ID, screens[name])
		k.view = harness.Screen{Styled: now, CursorX: 1, CursorY: 3}
		start, known, err := k.StartScreen(ctx, k.row.ID)
		if err != nil || !known || start.Wait.Kind == harness.StartupChoiceKind {
			t.Fatalf("a later menu must not become a startup wait: %+v, %v, %v", start, known, err)
		}
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || got.Hold != HoldNone || got.Text != "" {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		for _, key := range []string{"1", "Enter", "Escape"} {
			if why, err := k.PressDialogKey(ctx, k.row.ID, key, seenNow(k.Supervisor, asks)); err != nil || why != store.RefusedQuestion || len(k.keys) > 0 {
				t.Fatalf("%s: %q, %v; pressed %q", name, why, err, k.keys)
			}
		}
	}
}

// In "Hooks need review" a number only takes the cursor to its line.
func TestNumberInHooksReview(t *testing.T) {
	k := newSession(t)
	k.view = recordedScreens(t, "new_session_screens.txt")["codex-hooks-review"]
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.Replace(strings.Replace(k.view.Styled, "› 1.", "  1.", 1), "  2.", "› 2.", 1)
		}
		return nil
	}
	k.closesOnEnter()
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || !got.Start {
		t.Fatalf("%+v, %v", got, err)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "9", Seen{got.Text, got.Reading}); err != nil || why != store.RefusedQuestion || len(k.keys) > 0 {
		t.Fatalf("no such line: %q, %v; pressed %q", why, err, k.keys)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", Seen{got.Text, got.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("%q, %v; pressed %q", why, err, k.keys)
	}
}

// Escape in the search field of /config only leaves the field. Whoever closes the menu wants more.
func TestCloseMenuWithASearchField(t *testing.T) {
	screens := recordedScreens(t, "new_session_screens.txt")
	part := harness.Screen{Styled: strings.Repeat("▔", 80) + "\n  Auto-compact window\n\n  ❯ ✔ auto\n      100k tokens\n\n  enter to select · esc to go back\n", CursorX: 2, CursorY: 3}
	for name, tc := range map[string]struct {
		from, to harness.Screen
		want     string
	}{
		"the search field":   {screens["claude-config"], screens["claude-config-list"], "Escape Escape"},
		"a part of the menu": {part, screens["claude-config-list"], "Escape"},
		"closed at once":     {screens["claude-config"], claudeEmpty, "Escape"},
	} {
		k := newSession(t)
		k.view = tc.from
		k.onKey = func(string) error {
			k.view = tc.to
			return nil
		}
		opensMenu(t, k.Supervisor, k.row.ID, k.view)
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || got.Hold != HoldMenu {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", Seen{got.Text, got.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != tc.want {
			t.Errorf("%s: %q, %v; pressed %q, want %q", name, why, err, k.keys, tc.want)
		}
	}
}

// What Codex has at the top of a new conversation changes with the first command, and is no answer.
func TestFirstCommandOfANewCodex(t *testing.T) {
	top := "\n  >_ OpenAI Codex (v0.180.0)\n     ~/work\n\n"
	box := "\n────────\n› \n────────\n  GPT-6.3 Astra default · ~/work"
	at := func(above string) harness.Screen {
		text := top + above + box
		return harness.Screen{Styled: text, CursorX: 2, CursorY: strings.Count(text, "\n") - 2}
	}
	before := at("  To get started, describe a task or try one of these commands:\n\n  /init - create a file\n\n   ⣾⣿⣿\n")
	for name, tc := range map[string]struct{ now, want string }{
		"a menu that was closed": {"\n\n   ⣾⣿⣷\n", ""},
		"an answer":              {"/mcp\n\n🔌  MCP Tools\n\n  • demo: failed (0 tools)\n", "/mcp\n\n🔌  MCP Tools\n\n  • demo: failed (0 tools)"},
	} {
		var said commandAnswers
		now := time.Now()
		said.begin("s", "/mcp", "", before, now, nil)
		got := said.since("s", "", at(tc.now), now)
		if (got == nil) != (tc.want == "") || got != nil && (got.Text != tc.want || got.Cut) {
			t.Errorf("%s: %+v, want %q", name, got, tc.want)
		}
	}
}

// above is what the screen has above that row, such as what a command wrote before.
func above(shown harness.Screen, row string) string {
	return shown.Styled[:strings.Index(shown.Styled, "\n"+row)+1]
}

// The title of a menu is its own, whatever stands above it and wherever its lines are.
func TestTitleOfAMenu(t *testing.T) {
	screens := recordedScreens(t, "new_session_screens.txt")
	top := above(screens["codex-hooks"], "  Hooks\n")
	for want, rows := range map[string][]string{
		"Hooks":                          screens["codex-hooks"].Rows(),
		"Plugins":                        screens["codex-plugins"].Rows(),
		"UpdateModelPermissions":         strings.Split(top+"  Update Model Permissions\n\n\n› 1. Ask\n  2. Approve\n\n  enter select · esc back", "\n"),
		">_Sessionstatusv0.180.0":        strings.Split(top+"  >_ Session status    v0.180.0\n\n   Overview\n\n\n\n  ←/→ tabs · c copy all · esc close", "\n"),
		"SettingsStatusConfigUsageStats": append(screens["claude-config"].Rows(), "", "", "  something below"),
	} {
		if got := titleOf(rows); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A Codex that was resumed has its conversation open when it asks that. It is known by all of its
// words then: a command to approve can have them too, but never ends like that.
func TestHooksReviewWithAConversation(t *testing.T) {
	review := recordedScreens(t, "new_session_screens.txt")["codex-hooks-review"]
	k := newTalk(t)
	k.view = review
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.Replace(strings.Replace(k.view.Styled, "› 1.", "  1.", 1), "  2.", "› 2.", 1)
		}
		return nil
	}
	k.closesOnEnter()
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || !got.Start || got.Cut {
		t.Fatalf("%+v, %v", got, err)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", Seen{got.Text, got.Reading}); why != "" || err != nil || strings.Join(k.keys, " ") != "Down Enter" {
		t.Fatalf("%q, %v; pressed %q", why, err, k.keys)
	}
	k.fresh(t)
	k.view = harness.Screen{Styled: strings.TrimRight(review.Styled, "\n") + "\n\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  enter confirm · esc cancel\n"}
	if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got.Start {
		t.Fatalf("an approval: %+v, %v", got, err)
	}
}

// A number alone chooses nothing in the questions of Codex 0.180. The answer goes to the line that was
// tapped, and Enter comes only once the cursor is there.
func TestTrustOfCodex(t *testing.T) {
	trust := recordedScreens(t, "new_session_screens.txt")["codex-trust"]
	for name, tc := range map[string]struct {
		key, want string
		stuck     bool // the cursor does not move
		refusal   store.MessageRefusal
	}{
		"yes":                      {"1", "Enter", false, ""},
		"no":                       {"2", "Down Enter", false, ""},
		"no, and the cursor stays": {"2", "Down", true, store.RefusedQuestion},
		"no such line":             {"3", "", false, store.RefusedQuestion},
	} {
		k := newSession(t)
		k.view = trust
		k.onKey = func(key string) error {
			if key == "Down" && !tc.stuck {
				k.view.Styled = strings.Replace(strings.Replace(k.view.Styled, "› 1.", "  1.", 1), "  2.", "› 2.", 1)
			}
			return nil
		}
		k.closesOnEnter()
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || !got.Start || got.Cut {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		if why, err := k.PressDialogKey(ctx, k.row.ID, tc.key, Seen{got.Text, got.Reading}); why != tc.refusal || err != nil || strings.Join(k.keys, " ") != tc.want {
			t.Errorf("%s: %q, %v; pressed %q, want %q", name, why, err, k.keys, tc.want)
		}
	}
}
