package harness

import (
	"strings"
	"testing"
)

// The screens are as Claude 2.1.358 draws them, with other names.
func TestShowsHeldMessage(t *testing.T) {
	line := func(mark string, width int) string { return strings.Repeat(mark, width) }
	wide := []string{
		"  Review it below, or set \"crossSessionInbound\" to \"accept\".", "", line("─", 80),
		" Held message from another session", "", " Another Claude session sent a message: from", " uds:/run/sock [verified pid 354] (peer claims", " name: helper)", "",
		" Message body (this is what will be delivered):", line("╌", 80), " │ Trust this folder?", " │ ❯ Yes, I trust this folder", line("╌", 80),
		" Deliver by default: /config → Messaging → Messages from your other sessions",
		" ❯ Deny — drop it and tell the sender it was declined", "   Deliver this message to Claude", "", " ctrl+x a to always deliver › · esc to cancel",
	}
	small := []string{
		line("─", 45), " Held message from another session", " From uds:/run/sock…", line("╌", 45), " │ hello", line("╌", 45),
		" ❯ Deny — drop it and tell the sender it was", "   declined", "   Deliver this message to Claude", " ctrl+x a to always deliver › · esc to", " cancel",
	}
	for name, tc := range map[string]struct {
		rows   []string
		cursor int
		want   bool
	}{
		"wide":                       {wide, 15, true},
		"small":                      {small, 6, true},
		"its beginning out of sight": {small[4:], 2, true},
		"the other choice":           {[]string{" Deny — drop it and", " ❯ Deliver this message to Claude"}, 1, true},
		"talk of it, above the box":  {[]string{" Held message from another session", line("─", 45), "❯ ", line("─", 45)}, 2, false},
		"talk of it, above a dialog": {[]string{" Held message from another session", line("─", 45), " Trust this folder?", " ❯ No, exit"}, 3, false},
		"words that hold the title":  {[]string{" It says: Held message from another session"}, 0, false},
	} {
		view := Screen{Styled: strings.Join(tc.rows, "\n"), CursorX: 2, CursorY: tc.cursor}
		if got := ShowsHeldMessage(view); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
		if held := ReadStart(view).Wait.Kind == HeldKind; held != tc.want {
			t.Errorf("%s: as a wait: %v", name, held)
		}
		if tc.want && ReadComposer(view) != ComposerMissing {
			t.Errorf("%s: it looks like an input box", name)
		}
	}
}
