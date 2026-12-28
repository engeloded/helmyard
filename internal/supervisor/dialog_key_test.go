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
	"github.com/engeloded/helmyard/internal/tmux"
)

const permissionRows = " Bash command\n touch a\n ❯ 1. Yes\n   2. No\n"

var permissionShown = harness.Screen{Styled: "snow *\n────\n" + permissionRows, CursorX: 1, CursorY: 4}

// claudeSays replaces what the Claude of the fixture says about itself.
func claudeSays(t *testing.T, status, waitingFor string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".claude", "sessions", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%q, %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	said := strings.TrimSuffix(string(raw), "}") + fmt.Sprintf(`,"status":%q,"waitingFor":%q}`, status, waitingFor)
	if err := os.WriteFile(files[0], []byte(said), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAgentScreen(t *testing.T) {
	recorded := recordedScreens(t, "dialog_screens.txt")
	if len(recorded) != 16 {
		t.Fatalf("%d screens", len(recorded))
	}
	scrolled := permissionShown
	scrolled.Scrolled = true
	draft := claudeEmpty
	draft.CursorX += 3
	list := harness.Screen{Styled: "● Done\n────────\n❯ draft\n────────\n  ⏺ main\n❯ ◯ helper\n", CursorX: 0, CursorY: 5}
	unsigned := harness.Screen{Styled: "● Reading\n────\n  All of it\n  is only text\n" + strings.Repeat("\n", tmux.LowRows)}
	quoted := harness.Screen{Styled: " Held message from another session\n────\n" + permissionRows, CursorX: 1, CursorY: 4}
	for _, tc := range []struct {
		name               string
		view               harness.Screen
		status, waitingFor string
		want               Hold
	}{
		{"a permission", permissionShown, "waiting", "permission prompt", HoldRequest},
		{"one that Claude has no name for", permissionShown, "waiting", "", HoldRequest},
		{"one that Claude does not tell of", permissionShown, "busy", "", HoldUnknown},
		{"a held message", recorded["held-80x24"], "waiting", "permission prompt", HoldMessage},
		{"a held message on a phone", recorded["held-45x30"], "waiting", "permission prompt", HoldMessage},
		{"a permission below the words of one", quoted, "waiting", "permission prompt", HoldRequest},
		{"/model", recorded["menu-model-80x24"], "waiting", "dialog open", HoldMenu},
		{"/model on a phone", recorded["menu-model-45x30"], "waiting", "dialog open", HoldMenu},
		{"/effort", recorded["menu-effort-80x24"], "waiting", "dialog open", HoldMenu},
		{"/config", recorded["menu-config-80x24"], "waiting", "dialog open", HoldMenu},
		{"a hostile message", recorded["held-hostile-80x24"], "waiting", "permission prompt", HoldMessage},
		{"one without its beginning", tail(recorded["held-hostile-80x24"], 12), "waiting", "permission prompt", HoldMessage},
		{"/resume", recorded["menu-claude-resume-80x24"], "waiting", "dialog open", HoldMenu},
		{"/permissions of Codex", recorded["menu-codex-permissions-80x24"], "busy", "", HoldUnknown},
		{"/experimental of Codex", recorded["menu-codex-experimental-80x24"], "busy", "", HoldUnknown},
		{"a plan of Claude", recorded["plan-45x15"], "waiting", "permission prompt", HoldPlan},
		{"one with words to it", recorded["plan-own-text"], "waiting", "permission prompt", HoldPlan},
		{"a plan of Codex", recorded["cplan-short"], "busy", "", HoldPlan},
		{"one on a phone", recorded["cplan-45x30"], "busy", "", HoldPlan},
		{"text that asks nothing", unsigned, "busy", "", HoldPage},
		{"a menu that is only text", unsigned, "waiting", "dialog open", HoldPage},
		{"a request that cannot be read", unsigned, "waiting", "permission prompt", HoldRequest},
		{"the message box", claudeEmpty, "idle", "", HoldNone},
		{"a draft", draft, "waiting", "permission prompt", HoldNone},
		{"the list of agents below the message box", list, "idle", "", HoldNone},
		{"a terminal left scrolled up", scrolled, "waiting", "permission prompt", HoldRequest},
		{"nothing", harness.Screen{Styled: "\n\n"}, "busy", "", HoldNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			tap.view = claudeEmpty // it has started
			if _, err := sup.AgentScreen(ctx, row.ID); err != nil {
				t.Fatal(err)
			}
			tap.view = tc.view
			claudeSays(t, tc.status, tc.waitingFor)
			got, err := sup.AgentScreen(ctx, row.ID)
			if err != nil || got.Hold != tc.want || (got.Text == "") != (tc.want == HoldNone || tc.want == HoldPlan) || strings.Contains(got.Text, "\x1b") || len(tap.keys) > 0 {
				t.Fatalf("%q, %v, want %q; pressed %q\n%s", got.Hold, err, tc.want, tap.keys, got.Text)
			}
		})
	}
}

// No dialog may be taken for the message box, or the other way round.
func TestRecordedDialogs(t *testing.T) {
	for _, file := range []string{"screens.txt", "subagent_screens.txt", "dialog_screens.txt", "no_dialog_screens.txt"} {
		for name, view := range recordedScreens(t, file) {
			_, no := dialogIn(view)
			want := harness.ReadComposer(view) == harness.ComposerMissing && name != "main-list-focused" && file != "no_dialog_screens.txt"
			if (no == "") != want {
				t.Errorf("%s: %s: dialog %t, want %t", file, name, no == "", want)
			}
		}
	}
}

// tail is a screen that has only the last rows of that one.
func tail(v harness.Screen, rows int) harness.Screen {
	all := strings.Split(strings.TrimRight(v.Styled, "\n"), "\n")
	cut := len(all) - rows
	return harness.Screen{Styled: strings.Join(all[cut:], "\n"), CursorX: v.CursorX, CursorY: v.CursorY - cut}
}

// Before it has a conversation only the questions of its start and a held message are answered from Chat (see
// start_dialog_test.go). Any other screen is for the terminal.
func TestNoDialogBeforeTheFirstConversation(t *testing.T) {
	k := newTalk(t)
	if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".claude", "sessions")); err != nil {
		t.Fatal(err)
	}
	k.view = permissionShown
	if got, err := k.AgentScreen(ctx, k.row.ID); err != nil || got != (AgentScreen{}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if refused, err := k.PressDialogKey(ctx, k.row.ID, "1", seenNow(k.Supervisor, permissionRows)); err != nil || refused != store.RefusedQuestion || len(k.keys) > 0 {
		t.Fatalf("%q, %v; pressed %q", refused, err, k.keys)
	}
}

// seenNow is what a page would send for a dialog that it has just read.
func seenNow(sup *Supervisor, text string) Seen {
	return Seen{Text: text, Reading: sup.answered.name(time.Now())}
}

func TestPressDialogKey(t *testing.T) {
	clipped := harness.Screen{Styled: permissionShown.Styled + " ↑ 24 more lines\n"}
	for _, tc := range []struct {
		name      string
		view      harness.Screen
		key, seen string
		want      store.MessageRefusal
	}{
		{"as seen", permissionShown, "1", "Bash command\ntouch a\n❯ 1. Yes\n2. No", ""},
		{"another command by now", permissionShown, "1", "Bash command\ntouch b\n❯ 1. Yes\n2. No", store.RefusedQuestion},
		{"nothing seen", permissionShown, "1", " ", store.RefusedQuestion},
		{"a dialog that is cut off", clipped, "1", "❯ 1. Yes\n2. No\n↑ 24 more lines", store.RefusedQuestion},
		{"closing one that is cut off", clipped, "Escape", "❯ 1. Yes\n2. No\n↑ 24 more lines", ""},
		{"a box that takes text", claudeEmpty, "1", "────", store.RefusedQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			tap.view = tc.view
			tap.closesOnEnter()
			got, err := sup.PressDialogKey(ctx, row.ID, tc.key, seenNow(sup, tc.seen))
			if err != nil || got != tc.want || (len(tap.keys) == 1) != (tc.want == "") {
				t.Fatalf("refused %q, want %q, %v; pressed %q", got, tc.want, err, tap.keys)
			}
		})
	}
}

// Enter comes only on the line that was tapped.
func TestChooseDialogLine(t *testing.T) {
	shorten(t, map[*time.Duration]time.Duration{&dialogWait: 40 * time.Millisecond, &dialogPoll: time.Millisecond})
	const deny, deliver, allow = "Keep it", "Send this message", "Allow all"
	screen := func(at int, lines ...string) harness.Screen {
		text := "● Working… 3s\n────────\n Held message\n\n"
		for i, line := range lines {
			mark := "  "
			if i == at {
				mark = "❯ "
			}
			text += " " + mark + line + "\n"
		}
		return harness.Screen{Styled: text + "\n esc to cancel\n", CursorX: 1, CursorY: 4 + at}
	}
	seen := func(v harness.Screen) string { return v.Styled[strings.Index(v.Styled, " Held"):] }
	for _, tc := range []struct {
		name  string
		from  int
		line  string
		after func(at int) harness.Screen
		keys  []string
		want  store.MessageRefusal
	}{
		{"where the cursor is", 0, deny, nil, []string{"Enter"}, ""},
		{"further down", 0, allow, nil, []string{"Down", "Down", "Enter"}, ""},
		{"further up", 2, deny, nil, []string{"Up", "Up", "Enter"}, ""},
		{"no such line", 0, "Send", nil, nil, store.RefusedQuestion},
		{"the cursor passes it", 0, deliver, func(int) harness.Screen { return screen(2, deny, deliver, allow) }, []string{"Down"}, store.RefusedQuestion},
		{"another dialog meanwhile", 0, deliver, func(int) harness.Screen { return screen(1, "Drop it", deliver, allow) }, []string{"Down"}, store.RefusedQuestion},
		{"the message box is back", 0, deliver, func(int) harness.Screen { return claudeEmpty }, []string{"Down"}, store.RefusedQuestion},
		{"the cursor stays", 0, deliver, func(int) harness.Screen { return screen(0, deny, deliver, allow) }, []string{"Down"}, store.RefusedQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			at := tc.from
			tap.view = screen(at, deny, deliver, allow)
			tap.onKey = func(key string) error {
				switch key {
				case "Down":
					at++
				case "Up":
					at--
				}
				if tap.view = screen(at, deny, deliver, allow); tc.after != nil {
					tap.view = tc.after(at)
				}
				// What the agent draws above the dialog is not part of it.
				tap.view.Styled = strings.Replace(tap.view.Styled, "3s", "4s", 1)
				return nil
			}
			got, err := sup.ChooseDialogLine(ctx, row.ID, tc.line, seenNow(sup, seen(screen(tc.from, deny, deliver, allow))))
			if err != nil || got != tc.want || !slices.Equal(tap.keys, tc.keys) {
				t.Fatalf("refused %q, want %q, %v; pressed %q, want %q", got, tc.want, err, tap.keys, tc.keys)
			}
		})
	}
}

// The last rows of Claude's /config, which name its keys, are others on some lines and in its tabs.
// The value that the arrows change has marks while the cursor is on its line.
func TestChooseASetting(t *testing.T) {
	shorten(t, map[*time.Duration]time.Duration{&dialogWait: 40 * time.Millisecond, &dialogPoll: time.Millisecond})
	names := []string{"Auto-compact                      on", "Auto-compact window               auto (400k tokens) ›", "Idle compaction                   on", "Default mode                      Auto"}
	const (
		tabs   = "  ↓ to navigate · ↑ to switch tabs · esc to go back"
		toggle = "  ↑/↓ to navigate · space to toggle · / to search · esc to close"
		opens  = "  ↑/↓ to navigate · / to search · enter to open · esc to close"
		// In 45 columns.
		narrowTabs, narrowToggle, narrowOpens = "  ↑ to switch tabs · esc to go back", "  space to toggle · / to search · esc to\n  close", "  / to search · enter to open · esc to\n  close"
	)
	const inTabs = -1
	screen := func(at int, narrow bool, title string) harness.Screen {
		hint, gap := toggle, ""
		switch {
		case at == inTabs:
			hint = tabs
		case at == 1:
			hint = opens
		}
		if narrow {
			hint = map[string]string{tabs: narrowTabs, toggle: narrowToggle, opens: narrowOpens}[hint]
			if at == inTabs {
				gap = "\n"
			}
		}
		text := "● ok\n────────────────────\n  " + title + "\n\n  ⌕ Search settings…\n\n"
		for i, name := range names {
			mark := "  "
			if i == max(at, 0) {
				mark = "❯ "
				name = strings.Replace(name, "  Auto", "  ‹ Auto ›", 1)
			}
			text += "  " + mark + name + "\n"
		}
		return harness.Screen{Styled: text + gap + "    ↓ 33 more\n\n" + hint + "\n", CursorX: 2, CursorY: 6 + max(at, 0)}
	}
	const settings = "Settings  Status   Config"
	for _, tc := range []struct {
		name     string
		from, to int
		narrow   bool
		after    string // the title once a key was pressed
		stuck    bool
		keys     []string
		want     store.MessageRefusal
	}{
		{"past a line with other hints", 0, 2, false, settings, false, []string{"Down", "Down", "Enter"}, ""},
		{"up past it", 2, 0, false, settings, false, []string{"Up", "Up", "Enter"}, ""},
		{"to one with marks", 0, 3, false, settings, false, []string{"Down", "Down", "Down", "Enter"}, ""},
		{"the one with marks", 3, 3, false, settings, false, []string{"Enter"}, ""},
		{"away from it", 3, 2, false, settings, false, []string{"Up", "Enter"}, ""},
		{"to it", 0, 1, false, settings, false, []string{"Down", "Enter"}, ""},
		{"right after it was opened", inTabs, 2, false, settings, false, []string{"Down", "Down", "Down", "Enter"}, ""},
		{"the first right after that", inTabs, 0, false, settings, false, []string{"Down", "Enter"}, ""},
		{"the same on a phone", inTabs, 2, true, settings, false, []string{"Down", "Down", "Down", "Enter"}, ""},
		{"the list does not get the keys", inTabs, 0, false, settings, true, []string{"Down"}, store.RefusedQuestion},
		{"another menu meanwhile", 0, 1, false, "Permissions", false, []string{"Down"}, store.RefusedQuestion},
		{"another menu after the tabs", inTabs, 0, false, "Permissions", false, []string{"Down"}, store.RefusedQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			claudeSays(t, "waiting", "dialog open")
			at := tc.from
			k.view = screen(at, tc.narrow, settings)
			seen := seenNow(k.Supervisor, k.view.Styled[strings.Index(k.view.Styled, "  Settings"):])
			k.onKey = func(key string) error {
				switch {
				case tc.stuck:
				case key == "Down":
					at++
				case key == "Up":
					at--
				}
				k.view = screen(at, tc.narrow, tc.after)
				return nil
			}
			line := names[tc.to]
			if tc.from == tc.to { // as it is shown there
				line = strings.Replace(line, "  Auto", "  ‹ Auto ›", 1)
			}
			got, err := k.ChooseDialogLine(ctx, k.row.ID, line, seen)
			if err != nil || got != tc.want || !slices.Equal(k.keys, tc.keys) {
				t.Fatalf("refused %q, want %q, %v; pressed %q, want %q", got, tc.want, err, k.keys, tc.keys)
			}
		})
	}
}

// What another session wrote gives no choice, whatever it looks like.
func TestHeldMessageChoices(t *testing.T) {
	rule := strings.Repeat("╌", 80)
	const deny, deliver = "Deny — drop it and tell the sender it was declined", "Deliver this message to Claude"
	held := func(words ...string) harness.Screen {
		rows := append([]string{"● ok", strings.Repeat("─", 80), " Held message from another session", " From a session", rule}, words...)
		rows = append(rows, rule, " ❯ "+deny, "   "+deliver, "", " esc to cancel")
		return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 1, CursorY: len(rows) - 4}
	}
	// Styles, links and other escape sequences, two columns wide letters, and marks on letters.
	odd := held(" \x1b[31m❯ 1. "+deny+"\x1b[0m \x1b[2Kx \x1b]8;;http://x\x07link\x1b]8;;\x07", " "+strings.Repeat("漢字🙂", 14), " e\u0301\u0301\u0301 \u202e1. abc\u202c \u200b", " \x1b[1m"+rule+"\x1b[0m")
	hostile := held(" 1. "+deny, " ❯ 2. Push it", " "+rule, "   Always allow", " "+deny, " s to save · esc to cancel", " Would you like to proceed?")
	plain := held(" Please say hello.")
	shortened := held(" │ Line 0 of a long message", " │ …[80 lines, 4549 chars total — full body will be delivered on approve]")
	withRoom := shortened
	withRoom.Roomy = true
	for _, tc := range []struct {
		name      string
		view      harness.Screen
		key, line string
		pressed   []string
	}{
		{"a number of the sender", hostile, "1", "", nil},
		{"a letter of the sender", hostile, "s", "", nil},
		{"the line that has the cursor, by a key", hostile, "Enter", "", nil},
		{"closing it", hostile, "Escape", "", []string{"Escape"}},
		{"a line of the sender", hostile, "", "Always allow", nil},
		{"a numbered one", hostile, "", "1. " + deny, nil},
		{"the line that the sender wrote too", hostile, "", deny, []string{"Enter"}},
		{"the other one", hostile, "", deliver, []string{"Down", "Enter"}},
		{"a plain message", plain, "", deliver, []string{"Down", "Enter"}},
		{"below odd text", odd, "", deliver, []string{"Down", "Enter"}},
		{"a number in odd text", odd, "1", "", nil},
		{"one without its beginning", tail(hostile, 9), "", deny, nil},
		{"closing that", tail(hostile, 9), "Escape", "", nil},
		{"one without the last line", tail(hostile, 5), "", deny, nil},
		{"one that Claude cut short", withRoom, "", deliver, []string{"Down", "Enter"}},
		{"one cut short for want of room", shortened, "", deliver, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			claudeSays(t, "waiting", "permission prompt")
			tap.view = tc.view
			tap.onKey = func(key string) error {
				if key == "Down" {
					tap.view.Styled = strings.Replace(strings.Replace(tap.view.Styled, "\n ❯ "+deny, "\n   "+deny, 1), "\n   "+deliver, "\n ❯ "+deliver, 1)
				}
				return nil
			}
			rows := tc.view.Rows()
			seen := strings.Join(dialogPart(rows), "\n")
			act := func() (store.MessageRefusal, error) {
				return sup.PressDialogKey(ctx, row.ID, tc.key, seenNow(sup, seen))
			}
			if tc.line != "" {
				act = func() (store.MessageRefusal, error) {
					return sup.ChooseDialogLine(ctx, row.ID, tc.line, seenNow(sup, seen))
				}
			}
			if refused, err := act(); err != nil || (refused == "") != (tc.pressed != nil) || !slices.Equal(tap.keys, tc.pressed) {
				t.Fatalf("refused %q, %v; pressed %q, want %q", refused, err, tap.keys, tc.pressed)
			}
		})
	}
}

// A session that nobody has written to yet can get a message from another one too.
func TestHeldMessageBeforeTheFirstConversation(t *testing.T) {
	rule := strings.Repeat("╌", 80)
	whole := harness.Screen{Styled: strings.Join([]string{"● ok", strings.Repeat("─", 80), " Held message from another session", rule, " 1. Yes", rule,
		" ❯ Deny — drop it and tell the sender it was declined", "   Deliver this message to Claude", "", " esc to cancel"}, "\n"), CursorX: 1, CursorY: 6}
	for _, tc := range []struct {
		name      string
		view      harness.Screen
		key, line string
		pressed   []string
	}{
		{"a line", whole, "", "Deny — drop it and tell the sender it was declined", []string{"Enter"}},
		{"closing it", whole, "Escape", "", []string{"Escape"}},
		{"a number of the sender", whole, "1", "", nil},
		{"one without its beginning", tail(whole, 7), "", "Deny — drop it and tell the sender it was declined", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			if err := os.RemoveAll(filepath.Join(os.Getenv("HOME"), ".claude", "sessions")); err != nil {
				t.Fatal(err)
			}
			k.view = tc.view
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil || got.Hold != HoldMessage || got.Cut {
				t.Fatalf("%+v, %v", got, err)
			}
			seen := seenNow(k.Supervisor, strings.Join(dialogPart(tc.view.Rows()), "\n"))
			var refused store.MessageRefusal
			if tc.line != "" {
				refused, err = k.ChooseDialogLine(ctx, k.row.ID, tc.line, seen)
			} else {
				refused, err = k.PressDialogKey(ctx, k.row.ID, tc.key, seen)
			}
			if err != nil || (refused == "") != (tc.pressed != nil) || !slices.Equal(k.keys, tc.pressed) {
				t.Fatalf("refused %q, %v; pressed %q, want %q", refused, err, k.keys, tc.pressed)
			}
		})
	}
}

// Nobody approves a plan by its end.
func TestPlanTakesNoKey(t *testing.T) {
	k := newTalk(t)
	sup, tap, row := k.Supervisor, k.tap, k.row
	tap.view = recordedScreens(t, "dialog_screens.txt")["plan-45x15"]
	for _, key := range []string{"1", "Enter", "Escape"} {
		if refused, err := sup.PressDialogKey(ctx, row.ID, key, seenNow(sup, "esc to cancel")); err != nil || refused != store.RefusedQuestion || len(tap.keys) > 0 {
			t.Errorf("%s: %q, %v; pressed %q", key, refused, err, tap.keys)
		}
	}
}

// Two tabs or devices can press before the agent has drawn what the first key did, and an agent
// can ask the same again before anybody saw the first request go.
func TestDialogTakesOneAnswer(t *testing.T) {
	menu := recordedScreens(t, "dialog_screens.txt")["menu-codex-permissions-80x24"]
	menuRows := menu.Rows()
	for _, tc := range []struct {
		name, status, waitingFor string
		view                     harness.Screen
		seen, key                string
		stays                    store.MessageRefusal // what is said of an answer after which it is still there
	}{
		{"a request", "waiting", "permission prompt", permissionShown, permissionRows, "1", store.RefusedUnanswered},
		{"a menu of Claude", "waiting", "dialog open", permissionShown, permissionRows, "s", ""},
		{"a menu of Codex", "busy", "", menu, strings.Join(dialogPart(menuRows), "\n"), "Escape", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shorten(t, map[*time.Duration]time.Duration{&redrawWait: time.Second}) // a busy host has to be faster
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			claudeSays(t, tc.status, tc.waitingFor)
			tap.view = tc.view
			read := func(answered bool) Seen {
				t.Helper()
				screen, err := sup.AgentScreen(ctx, row.ID)
				if err != nil || screen.Reading == "" || screen.Answered != answered {
					t.Fatalf("%+v, %v; want answered %t", screen, err, answered)
				}
				return Seen{Text: tc.seen, Reading: screen.Reading}
			}
			press := func(what, key string, seen Seen, want store.MessageRefusal) {
				t.Helper()
				before := len(tap.keys)
				got, err := sup.PressDialogKey(ctx, row.ID, key, seen)
				if err != nil || got != want || (len(tap.keys) > before) != (want == "" || want == store.RefusedUnanswered) {
					t.Fatalf("%s: %q, want %q, %v; pressed %q", what, got, want, err, tap.keys)
				}
			}
			one, other := read(false), read(false)
			press("a step", "Left", one, "")
			press("the answer", tc.key, one, tc.stays)
			press("the other device", "Escape", other, store.RefusedAnswered)
			press("a step there", "Left", other, store.RefusedAnswered)
			press("a reading before it is drawn", tc.key, read(true), store.RefusedAnswered)

			// Nobody saw it go. It is there again, or the key changed nothing.
			time.Sleep(redrawWait)
			press("the old tap, now that the time is up", tc.key, other, store.RefusedAnswered)
			one, other = read(false), read(false)
			press("the second request", tc.key, one, tc.stays)
			press("the other device again", tc.key, other, store.RefusedAnswered)

			// Somebody saw it go, so nobody has to wait.
			between := read(true)
			tap.view = claudeEmpty
			if screen, err := sup.AgentScreen(ctx, row.ID); err != nil || screen.Hold != HoldNone {
				t.Fatalf("%+v, %v", screen, err)
			}
			tap.view = tc.view
			press("a tap from between", tc.key, between, store.RefusedAnswered)
			press("the third request", tc.key, read(false), tc.stays)

			// Another run of the daemon knows neither the key nor the old readings.
			old := read(true)
			sup.answered = answeredDialogs{}
			press("a reading of the daemon before", tc.key, old, store.RefusedQuestion)
			press("no reading", tc.key, Seen{Text: tc.seen}, store.RefusedQuestion)
			press("after a restart", tc.key, read(false), tc.stays)
		})
	}
}

// What moves the cursor, or is written above it, makes no other dialog.
func TestAnsweredDialogThatMoves(t *testing.T) {
	k := newTalk(t)
	sup, tap, row := k.Supervisor, k.tap, k.row
	tap.view = permissionShown
	if refused, err := sup.PressDialogKey(ctx, row.ID, "1", seenNow(sup, permissionRows)); err != nil || refused != store.RefusedUnanswered {
		t.Fatalf("%q, %v", refused, err)
	}
	tap.view.Styled = strings.NewReplacer("snow", "rain", "❯ 1.", "  1.", "  2.", "❯ 2.").Replace(tap.view.Styled)
	if screen, err := sup.AgentScreen(ctx, row.ID); err != nil || !screen.Answered {
		t.Fatalf("%+v, %v", screen, err)
	}
}

// Chat learns nothing about a request from a screen that shows neither it nor the message box.
func TestDialogScreenOutOfSight(t *testing.T) {
	recorded := recordedScreens(t, "no_dialog_screens.txt")
	for name, want := range map[string]harness.Held{
		"claude-transcript-80x24": harness.HeldUnknown,
		"claude-vim-80x24":        harness.HeldUnknown,
		"claude-box-cut-80x4":     harness.HeldUnknown,
		"claude-bash-80x24":       harness.HeldMessageBox,
		"claude-draft-tall-80x24": harness.HeldMessageBox,
	} {
		k := newTalk(t)
		sup, tap, row := k.Supervisor, k.tap, k.row
		tap.view = recorded[name]
		if got, err := sup.DialogScreen(ctx, row.ID, row.ConversationID); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, want)
		}
	}
}

// An editor keeps the screen, and says so. Nothing but arrows and Escape is ever pressed there.
func TestAPageIsClosed(t *testing.T) {
	page := recordedScreens(t, "command_screens.txt")["claude-page-status"]
	for name, closes := range map[string]bool{"a page": true, "an editor": false} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			tap.view = page
			tap.onKey = func(string) error {
				if closes {
					tap.view = claudeEmpty
				}
				return nil
			}
			if got, err := sup.AgentScreen(ctx, row.ID); got.Hold != HoldNone || err != nil {
				t.Fatalf("what an agent draws while it starts is taken for a page: %+v %v", got, err)
			}
			tap.view = claudeEmpty
			if _, err := sup.AgentScreen(ctx, row.ID); err != nil {
				t.Fatal(err)
			}
			tap.view = page
			look := func() Seen {
				got, err := sup.AgentScreen(ctx, row.ID)
				if err != nil || got.Hold != HoldPage {
					t.Fatalf("%+v %v", got, err)
				}
				return Seen{got.Text, got.Reading}
			}
			seen := look()
			if why, err := sup.PressDialogKey(ctx, row.ID, "Enter", seen); why != store.RefusedQuestion || err != nil || len(tap.keys) > 0 {
				t.Fatalf("Enter: %q %v %q", why, err, tap.keys)
			}
			if why, _ := sup.PressDialogKey(ctx, row.ID, "Escape", Seen{strings.Replace(seen.Text, "Settings", "Other", 1), seen.Reading}); why != store.RefusedQuestion || len(tap.keys) > 0 {
				t.Fatalf("another page: %q %q", why, tap.keys)
			}
			want := store.MessageRefusal("")
			if !closes {
				want = store.RefusedStays
			}
			if why, err := sup.PressDialogKey(ctx, row.ID, "Escape", seen); why != want || err != nil || len(tap.keys) != 1 {
				t.Fatalf("Escape: %q %v %q", why, err, tap.keys)
			}
		})
	}
}

// Claude leaves out the lower rule of its message box where a window has no room for it. That is no
// page, and Escape there could do anything.
func TestAWindowTooLowForTheMessageBox(t *testing.T) {
	rule := strings.Repeat("─", 80)
	long := "❯ " + strings.Repeat("word ", 15)
	for name, tc := range map[string]struct {
		view harness.Screen
		says string
		want Hold
	}{
		"an empty box":         {harness.Screen{Styled: "▎ rest.\n▎ https://a.example\n▎ modes\n      ctrl+y to paste deleted text\n" + rule + "\n❯\u00a0\x1b[2mTry \"x\"\x1b[0m", CursorX: 2, CursorY: 5}, "", HoldLow},
		"nothing of the box":   {harness.Screen{Styled: "Opus\n\n  a tip", CursorX: 2, CursorY: 2}, "", HoldLow},
		"a longer draft":       {harness.Screen{Styled: strings.Repeat("Opus\n", 7) + rule + "\n" + long + "\n  " + long[4:], CursorX: 9, CursorY: 9}, "", HoldLow},
		"a request without it": {harness.Screen{Styled: "  touch a\n  ↓"}, "permission prompt", HoldLow},
		"a page with room":     {harness.Screen{Styled: strings.Repeat("▔", 80) + "\n  Settings" + strings.Repeat("\n  more", 8), CursorY: 2}, "", HoldPage},
		"all of the box":       {harness.Screen{Styled: rule + "\n❯ \n" + rule, CursorX: 2, CursorY: 1}, "", HoldNone},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			k.view = claudeEmpty // it has started
			if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
				t.Fatal(err)
			}
			if tc.says != "" {
				claudeSays(t, "waiting", tc.says)
			}
			k.view = tc.view
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil || got.Hold != tc.want || tc.want == HoldLow && got.Text != "" {
				t.Fatalf("%+v %v, want %q", got, err, tc.want)
			}
			if tc.want != HoldLow {
				return
			}
			why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", seenNow(k.Supervisor, strings.Join(pageIn(tc.view), "\n")))
			if why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
				t.Fatalf("Escape: %q %v %q", why, err, k.keys)
			}
		})
	}
}

// Escape says no to a request. One that Chat does not recognise is shown, and answered in Terminal.
func TestAnUnreadRequestIsNoPageToClose(t *testing.T) {
	k := newTalk(t)
	k.view = claudeEmpty // it has started
	if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
		t.Fatal(err)
	}
	k.view = harness.Screen{Styled: "● Reading\n────────────────────\n  May it do this new thing?" + strings.Repeat("\n", tmux.LowRows)}
	page, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || page.Hold != HoldPage || page.Unread {
		t.Fatalf("before Claude says so: %+v, %v", page, err)
	}
	claudeSays(t, "waiting", "permission prompt")
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || got.Hold != HoldRequest || !got.Unread || !got.Cut || !strings.Contains(got.Text, "this new thing") {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, seen := range []AgentScreen{page, got} {
		for _, key := range []string{"Escape", "Enter", "1"} {
			if why, err := k.PressDialogKey(ctx, k.row.ID, key, Seen{seen.Text, seen.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
				t.Fatalf("%s: %q, %v; pressed %q", key, why, err, k.keys)
			}
		}
	}
}

// A page can be longer than the screen and draw itself anew while it loads, as Claude's /usage does.
// What the user opened can be walked through and closed all the same, and a request can not.
func TestAMovingPage(t *testing.T) {
	rule := strings.Repeat("▔", 80)
	page := func(rest string) harness.Screen {
		return harness.Screen{Styled: "● ok\n" + rule + "\n  Settings  Usage\n\n  " + rest, CursorY: 4}
	}
	for _, tc := range []struct {
		name               string
		seen, now          harness.Screen
		status, waitingFor string
		opened             bool
		want               map[string]store.MessageRefusal
	}{
		{"its end is out of sight", page("· Scanning ↓"), page("✽ Scanning ↓"), "waiting", "dialog open", true,
			map[string]store.MessageRefusal{"Right": "", "Left": "", "Down": "", "Enter": store.RefusedQuestion, "a": store.RefusedQuestion}},
		{"a menu", page("· Scanning\n\n esc to close"), page("✽ Scanning\n\n esc to close"), "waiting", "dialog open", false,
			map[string]store.MessageRefusal{"Right": "", "Escape": "", "Enter": store.RefusedQuestion}},
		{"a menu of an agent that tells nothing", page("· Scanning\n\n esc close"), page("✽ Scanning\n\n esc close"), "busy", "", true,
			map[string]store.MessageRefusal{"Right": "", "Escape": ""}},
		{"nobody knows what", page("· Scanning\n\n esc close"), page("✽ Scanning\n\n esc close"), "busy", "", false,
			map[string]store.MessageRefusal{"Right": store.RefusedQuestion, "Escape": store.RefusedQuestion}},
		{"a request", page("touch a\n\n esc to cancel"), page("touch b\n\n esc to cancel"), "waiting", "permission prompt", true,
			map[string]store.MessageRefusal{"Right": store.RefusedQuestion, "Escape": store.RefusedQuestion}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for key, want := range tc.want {
				k := newTalk(t)
				sup, tap, row := k.Supervisor, k.tap, k.row
				claudeSays(t, tc.status, tc.waitingFor)
				tap.view = claudeEmpty // it has started
				if _, err := sup.AgentScreen(ctx, row.ID); err != nil {
					t.Fatal(err)
				}
				if tc.opened {
					opensMenu(t, sup, row.ID, tc.seen)
				}
				tap.view = tc.seen
				got, err := sup.AgentScreen(ctx, row.ID)
				if err != nil || got.Text == "" {
					t.Fatalf("%+v %v", got, err)
				}
				tap.view = tc.now
				why, err := sup.PressDialogKey(ctx, row.ID, key, Seen{got.Text, got.Reading})
				if err != nil || why != want || (len(tap.keys) == 1) != (want == "") {
					t.Errorf("%s: %q, want %q, %v; pressed %q", key, why, want, err, tap.keys)
				}
			}
		})
	}
}

// opensMenu has a command from Chat open what the screen shows.
func opensMenu(t *testing.T, sup *Supervisor, id string, shown harness.Screen) {
	t.Helper()
	to, _, err := sup.recipientOf(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	sup.menus.open(id, writtenSoFar(to.talks), sup.said.above(id), shown.Rows())
}

// Only the very menu that the user opened is one, for an agent that does not tell. What asks there
// later is a question, whoever saw the menu go.
func TestOpenedMenuIsOver(t *testing.T) {
	shorten(t, map[*time.Duration]time.Duration{&menuDraws: 0})
	rule := strings.Repeat("▔", 80)
	menu := harness.Screen{Styled: "● ok\n" + rule + "\n  Permissions\n\n  ❯ 1. Ask\n    2. All\n\n  esc to close", CursorY: 4}
	approval := harness.Screen{Styled: "● ok\n" + rule + "\n  Run this?\n\n  ❯ 1. Yes\n    2. No\n\n  esc to cancel", CursorY: 4}
	for name, tc := range map[string]struct {
		then func(sup *Supervisor, tap *tap, id, path string)
		now  harness.Screen
		want Hold
	}{
		"still there":   {nil, menu, HoldMenu},
		"another title": {nil, approval, HoldUnknown},
		"another title, and back": {func(sup *Supervisor, tap *tap, id, _ string) {
			tap.view = approval
			_, _ = sup.AgentScreen(ctx, id)
		}, menu, HoldUnknown},
		"the message box was there": {func(sup *Supervisor, tap *tap, id, _ string) {
			tap.view = claudeEmpty
			_, _ = sup.AgentScreen(ctx, id)
		}, menu, HoldUnknown},
		"the conversation went on": {func(_ *Supervisor, _ *tap, _, path string) {
			old, err := os.ReadFile(path)
			if err == nil {
				err = os.WriteFile(path, append(old, old...), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}, menu, HoldUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			claudeSays(t, "busy", "")
			opensMenu(t, sup, row.ID, menu)
			if tc.then != nil {
				tc.then(sup, tap, row.ID, k.path)
			}
			tap.view = tc.now
			if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != tc.want {
				t.Fatalf("%+v, %v; want %s", got, err, tc.want)
			}
		})
	}
}

// Codex draws a menu below the conversation, with nothing between them. What stood above the message
// box when the command was sent is no part of the menu. Any more is shown rather than too little.
func TestMenuWithoutTheConversationAbove(t *testing.T) {
	const (
		menu = "  Hooks\n  Lifecycle hooks from config and enabled plugins.\n\n› PreToolUse            1\n  PermissionRequest     2\n↓\n\n  enter details · esc close"
		said = "› hello\n\n• You ran false\n"
	)
	rule := strings.Repeat("─", 80)
	for name, tc := range map[string]struct{ before, above, want string }{
		"its title as the last words, out of sight": {"  Hooks\n", "OUT", menu},
		"a command of the shell":                    {"  └ (no output)\n\n  Worked for <1s • 9:36 AM\n", "  └ (no output)\n\n  Worked for <1s • 9:36 AM\n\n\n\n", menu},
		"in another width":                          {"  └ one two three\n", "  └ one two\n    three\n\n", menu},
		"the menu's own words":                      {"  Hooks\n", "  Hooks\n\n", menu},
		"nothing indented":                          {"", "", menu},
		"other rows by now":                         {"  Worked for 1s\n", "  Worked for 2s\n\n", "  Worked for 2s\n\n" + menu},
		"the start is not seen":                     {"  └ one\n  Worked for 1s\n", "  Worked for 1s\n\n", "  Worked for 1s\n\n" + menu},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row := k.Supervisor, k.tap, k.row
			claudeSays(t, "busy", "")
			to, _, err := sup.recipientOf(ctx, row.ID)
			if err != nil {
				t.Fatal(err)
			}
			box := harness.Screen{Styled: said + tc.before + "\n" + rule + "\n› \n" + rule + "\n  GPT-6.2 Sol"}
			sup.said.begin(row.ID, "/hooks", writtenSoFar(to.talks), box, time.Now(), nil)
			tap.view = harness.Screen{Styled: said + tc.above + menu, CursorY: 8}
			if tc.above == "OUT" { // of the conversation nothing is left on the screen
				tap.view.Styled = menu
			}
			opensMenu(t, sup, row.ID, tap.view)
			got, err := sup.AgentScreen(ctx, row.ID)
			if part := strings.Join(dialogPart(strings.Split(got.Text, "\n")), "\n"); err != nil || got.Hold != HoldMenu || strings.Trim(part, "\n") != tc.want {
				t.Fatalf("%q, %v\n%s\nwant\n%s", got.Hold, err, part, tc.want)
			}
			// It is still the menu that was seen once the cursor has moved.
			tap.view.Styled = strings.NewReplacer("› Pre", "  Pre", "  PermissionRequest", "› PermissionRequest").Replace(tap.view.Styled)
			for _, key := range []string{"Down", "Enter"} {
				seen := Seen{got.Text, got.Reading}
				if key == "Enter" {
					next, err := sup.AgentScreen(ctx, row.ID)
					if err != nil {
						t.Fatal(err)
					}
					seen = Seen{next.Text, next.Reading}
				}
				if why, err := sup.PressDialogKey(ctx, row.ID, key, seen); why != "" || err != nil {
					t.Fatalf("%s: %q, %v", key, why, err)
				}
			}
			if !slices.Equal(tap.keys, []string{"Down", "Enter"}) {
				t.Fatalf("pressed %q", tap.keys)
			}
		})
	}
}

// Codex at work, with a list that the user sent and a draft in its message box, asks for nothing:
// a "1" would land in the draft.
func TestWorkingWithADraftIsNoDialog(t *testing.T) {
	rule := strings.Repeat("─", 80)
	k := newTalk(t)
	sup, tap, row := k.Supervisor, k.tap, k.row
	claudeSays(t, "busy", "")
	tap.view = harness.Screen{Styled: "› 1. Fix the test\n  2. Run it\n\n• Working (3s · esc to interrupt)\n\n" + rule + "\n› and then\n" + rule + "\n  GPT-6.2 Sol", CursorX: 10, CursorY: 6}
	if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != HoldNone {
		t.Fatalf("%+v, %v", got, err)
	}
	if why, _ := sup.PressDialogKey(ctx, row.ID, "1", seenNow(sup, "› 1. Fix the test")); why == "" || len(tap.keys) > 0 {
		t.Fatalf("%q, pressed %q", why, tap.keys)
	}
}

// Chat reads a request from a terminal that has room for it.
func TestAgentScreenHasRoom(t *testing.T) {
	k := newTalk(t)
	sup, tap, row := k.Supervisor, k.tap, k.row
	claudeSays(t, "waiting", "permission prompt")
	tap.view = harness.Screen{Styled: "   2. No\n ↑ 24 more lines\n esc to cancel"}
	tap.roomy = permissionShown
	got, err := sup.AgentScreen(ctx, row.ID)
	if err != nil || got.Hold != HoldRequest || !strings.Contains(got.Text, "touch a") {
		t.Fatalf("%+v, %v", got, err)
	}
	// With room enough a look takes no lock, which would refuse a key or a message at that moment.
	asked := tap.roomAsked
	if _, err := sup.AgentScreen(ctx, row.ID); err != nil || tap.roomAsked != asked {
		t.Fatalf("asked for room %d times more, %v", tap.roomAsked-asked, err)
	}
	// While a message is typed nothing is resized.
	release, ok := sup.holdKeys(row.ID)
	if !ok {
		t.Fatal("somebody types")
	}
	defer release()
	tap.roomy = claudeEmpty
	if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != HoldRequest {
		t.Fatalf("%+v, %v", got, err)
	}
}

// What the agent left out may be in sight once it has room. Until then only Terminal has an answer.
func TestShortenedRequestNeedsRoom(t *testing.T) {
	k := newTalk(t)
	claudeSays(t, "waiting", "permission prompt")
	short := permissionShown
	short.Styled = strings.Replace(short.Styled, "touch a", "touch a\n   … +12 lines", 1)
	for _, roomy := range []bool{false, true} {
		k.view, k.keys = short, nil
		k.closesOnEnter()
		k.view.Roomy = roomy
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || got.Hold != HoldRequest || got.Cut == roomy {
			t.Fatalf("room %t: %+v, %v", roomy, got, err)
		}
		seen := Seen{Text: got.Text, Reading: got.Reading}
		want := store.RefusedQuestion
		if roomy {
			want = ""
		} else if why, err := k.ChooseDialogLine(ctx, k.row.ID, "1. Yes", seen); why != want || err != nil || len(k.keys) > 0 {
			t.Fatalf("a line without room: %q, %v, pressed %q", why, err, k.keys)
		}
		if why, err := k.PressDialogKey(ctx, k.row.ID, "1", seen); why != want || err != nil || (len(k.keys) > 0) != roomy {
			t.Fatalf("room %t: %q, %v, pressed %q", roomy, why, err, k.keys)
		}
	}
}

// While the agent draws its screen anew, the keys are free.
func TestKeyWhileTheAgentDraws(t *testing.T) {
	k := newTalk(t)
	claudeSays(t, "waiting", "permission prompt")
	k.view = permissionShown
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	shorten(t, map[*time.Duration]time.Duration{&roomDrawn: 300 * time.Millisecond})
	k.roomy = permissionShown
	given, looked := make(chan time.Time, 1), make(chan error, 1)
	k.onRoom = func() { given <- time.Now() }
	go func() {
		_, err := k.AgentScreen(ctx, k.row.ID)
		looked <- err
	}()
	began := <-given
	time.Sleep(50 * time.Millisecond)                                                                                                               // the lock is only for the change itself
	if why, err := k.PressDialogKey(ctx, k.row.ID, "1", Seen{Text: got.Text, Reading: got.Reading}); why != store.RefusedUnanswered || err != nil { // it stays there
		t.Errorf("%q, %v", why, err)
	}
	if waited := time.Since(began); waited < roomDrawn {
		t.Errorf("the key came after %s, before the screen was drawn", waited)
	}
	if err := <-looked; err != nil {
		t.Error(err)
	}
}

// The regular look at all sessions holds each of them for a moment. That takes no key away.
func TestKeyWhileTheSessionIsLookedAt(t *testing.T) {
	k := newTalk(t)
	claudeSays(t, "waiting", "permission prompt")
	k.view = permissionShown
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	k.closesOnEnter()
	release, ok := k.runs.tryAcquire(k.row.ID)
	if !ok {
		t.Fatal("the session is held")
	}
	time.AfterFunc(20*time.Millisecond, release)
	if why, err := k.PressDialogKey(ctx, k.row.ID, "1", Seen{Text: got.Text, Reading: got.Reading}); why != "" || err != nil {
		t.Fatalf("%q, %v", why, err)
	}
}
