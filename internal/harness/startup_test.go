package harness

import (
	"strings"
	"testing"
)

// The screens are as Claude 2.1.358 and Codex 0.180.0 draw them.
func TestReadStart(t *testing.T) {
	rule := strings.Repeat("─", 80)
	box := func(below string) Screen {
		return Screen{Styled: rule + "\n❯ \n" + rule + "\n" + below, CursorX: 2, CursorY: 1}
	}
	dialog := func(rows ...string) Screen { return Screen{Styled: strings.Join(rows, "\n"), CursorX: 1, CursorY: 2} }
	const footer = " enter to confirm · esc to cancel"
	for name, tc := range map[string]struct {
		view Screen
		kind string
		box  bool
	}{
		"claude: trust": {view: dialog(rule, " Trust this folder?", "", " /work/new", "", " Files here can run code without asking. Learn more", "",
			" ❯ No, exit", "   Yes, I trust this folder", "", footer), kind: "trust"},
		"claude: trust, narrow":  {view: dialog(rule[:30], " Trust this", " folder?", " /work/new", " ❯ No, exit", "   Yes, I trust this fol", "   der", " enter to con", " firm · esc to cancel"), kind: "trust"},
		"claude: trust, before":  {view: dialog(" Do you trust the files in this folder?", " ❯ 1. Yes, proceed", "   2. No, exit", " Enter to confirm · Esc to exit"), kind: "trust"},
		"claude: login":          {view: dialog(" Select login method:", "", " ❯ 1. Claude account with subscription", "   2. Anthropic Console account"), kind: "login"},
		"claude: setup":          {view: dialog(" Choose the text style that looks best with your terminal", " ❯ 1. Auto", " ↑/↓ to navigate · enter to continue"), kind: "setup"},
		"claude: logged out":     {view: box("  Not logged in · run /login"), kind: "login", box: true},
		"claude: a key":          {view: dialog(" Detected a custom API key in your environment", " Do you want to use this API key?", "   Yes", " ❯ No (recommended)", footer), kind: "key"},
		"claude: no permissions": {view: dialog(" WARNING: Claude Code running in Bypass Permissions mode", " ❯ No, exit", "   Yes, I accept", footer), kind: "bypass"},
		"claude: ready":          {view: box("  ? for shortcuts"), box: true},
		"codex: login":           {view: dialog("  Welcome to Codex", "> 1. Sign in with ChatGPT", "  2. Sign in with Device Code", "  3. Sign in another way", "  Press enter to continue"), kind: "login"},
		"codex: trust": {view: dialog(" Folder access", " /work/new", " Trust this folder? Codex can read, edit, and run files here,", " › 1. Trust and continue", "   2. Back to Agent Command Center",
			" enter continue · esc back · ^c quit"), kind: "trust"},
		"codex: hooks": {view: dialog(" Hooks need review", " 1 hook is new or changed.", " › 1. Review hooks", "   2. Trust all and continue", " enter confirm · esc skip"), kind: "hooks"},
		"codex: update": {view: Screen{Styled: "  \x1b[1mUpdate available\x1b[0;2m · 0.180.0 → 999.0.0\x1b[0m\n  \x1b[2mRelease notes: https://github.com/openai/codex/releases/latest\x1b[0m\n\n" +
			"\x1b[1;7m› 1. Update now (runs `npm install -g @openai/codex`)\n\x1b[0m  2. Skip\n  3. Skip until next version\n\n  \x1b[1menter\x1b[0;2m continue · \x1b[0;1mesc\x1b[0;2m skip\x1b[0m", CursorX: 1, CursorY: 18}, kind: "update"},
		"repository trust": {view: Screen{Styled: "Trust this repository?\n\n /work/new\n\n Files here can run code without asking. Learn more\n\n ❯ No, exit\n   Yes, I trust this repository\n\n" + footer + "\n", CursorHidden: true}, kind: "choice"},
		"usage limit": {view: dialog("No more requests for now", " Try again after 2 PM.", "", "   1. Keep waiting",
			" \x1b[1;7m› 2. Switch to another account\x1b[0m", "", " ↑/↓ to navigate · enter to select · esc back", ""), kind: "choice"},
		"framed numbered choice over a conversation": {view: Screen{Styled: "\n❯ Check today's report\n  Earlier output was shortened…\n\n" +
			"▔▔▔▔▔▔▔▔▔▔ Review usage settings before continuing ▔\n  How should the run continue?\n\n  ❯ 1. Wait\n    2. Leave\n\n  enter to confirm · esc to cancel\n",
			Alternate: true, CursorHidden: true}, kind: "choice"},

		"update title before plain rule": {view: Screen{Styled: "Update available\n" + rule +
			"\n  Select an option:\n\n  › 1. Update now\n    2. Skip until next version\n\n  enter to confirm · esc to cancel", CursorHidden: true}, kind: "update"},
		"plain rule between question and options": {view: Screen{Styled: "Usage paused\n" + rule +
			"\n\n  › 1. Wait\n    2. Leave\n\n  enter to confirm · esc to cancel", CursorHidden: true}, kind: "choice"},
		"shortened framed caption": {view: Screen{Styled: "\n❯ Previous prompt\n\n" +
			" Workspace settings for a very long directory na… ▔\n  What should happen?\n\n  ❯ 1. Wait\n    2. Leave\n\n  enter to confirm · esc to cancel",
			Alternate: true, CursorHidden: true}, kind: "choice"},

		"clipped choice":   {view: dialog(" ↑ 3 more lines", " No more requests for now", "", " › 1. Keep waiting", "   2. Exit", "", footer), kind: "other"},
		"missing question": {view: dialog(" ❯ 1. Keep waiting", "   2. Exit", "", footer), kind: "other"},

		"wrapped footer": {view: Screen{Styled: "Security options\n\n ❯ Cancel\n   Continue\n\n Enter to con\n firm\n Esc to cancel\n", CursorX: 2, CursorY: 2}, kind: "choice"},
		"omitted detail": {view: Screen{Styled: "Security options\n More details…\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n", CursorX: 2, CursorY: 3, Roomy: true}, kind: "other"},
		"printed choice": {view: Screen{Styled: "Security options\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n", CursorY: 6}, kind: "other"},

		"scrolled away": {view: Screen{Styled: "A remaining part of the question\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n", CursorHidden: true, History: true}, kind: "other"},

		"clipped footer":           {view: Screen{Styled: "Security options\n\n ❯ Cancel\n   Continue\n\n Enter to confirm · Esc to cancel · 3 more lines\n", CursorHidden: true}, kind: "other"},
		"continued numbered label": {view: Screen{Styled: "Security options\n\n   1. Keep waiting until your\n      current limit resets\n › 2. Go back\n\n Enter to confirm\n Esc to cancel\n", CursorHidden: true}, kind: "choice"},

		"cropped alternate screen":  {view: Screen{Styled: "Only the remainder is visible\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n", Alternate: true, CursorHidden: true}, kind: "other"},
		"complete alternate screen": {view: Screen{Styled: "\nSecurity options\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n", Alternate: true, CursorHidden: true}, kind: "choice"},
		"redrawn with scrollback":   {view: Screen{Styled: "Security options\n\n ❯ Cancel\n   Continue\n\n enter to confirm\n\n\n", History: true, CursorHidden: true}, kind: "choice"},

		"one that is new":    {view: dialog(" May I?", " ❯ 1. Yes", footer), kind: "other"},
		"a question it asks": {view: dialog(" Which colour?", " ❯ 1. Red", " Enter to select · ↑/↓ to navigate · Esc to cancel")},
		"nothing yet":        {view: dialog("", "", "")},
		"talk of trust":      {view: dialog(" I asked: Trust this folder?", "", "")},
		"talk above the box": {view: Screen{Styled: "Trust this folder? Yes, I trust this folder\nNot logged in\n" + rule + "\n❯ \n" + rule, CursorX: 2, CursorY: 3}, box: true},
	} {
		if got := ReadStart(tc.view); got.Wait.Kind != tc.kind || got.Box != tc.box || (got.Wait.Says == "") != (tc.kind == "") {
			t.Errorf("%s: %+v, want %q", name, got, tc.kind)
		}
		if want := tc.kind == "trust" || tc.kind == "key" || tc.kind == "bypass" || tc.kind == "hooks" || tc.kind == "choice"; ReadStart(tc.view).Wait.InChat() != want {
			t.Errorf("%s: answered in Chat = %v", name, !want)
		}
		// Nobody but the user answers these, so nothing may take one for an input box.
		if tc.kind != "" && !tc.box && ReadComposer(tc.view) != ComposerMissing {
			t.Errorf("%s: it looks like an input box", name)
		}
	}
}
