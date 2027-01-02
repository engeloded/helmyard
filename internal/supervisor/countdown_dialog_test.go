package supervisor

import (
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
)

// A permission that counts down is the same question all along: it is answered by what was seen a
// few seconds before, also where the cursor has to go there first and that stops the timer.
func TestAPermissionThatCountsDownIsAnswered(t *testing.T) {
	screen := func(at int, left string) harness.Screen {
		text := "● Working\n────────\n Bash command\n\n   rm -rf $S\n\n"
		if left != "" {
			text += " ⚠ Claude Code will automatically block this request in " + left + ", to avoid\n holding up an unattended session\n\n"
		}
		text += " Do you want to proceed?\n"
		for i, line := range []string{"1. Yes", "2. No"} {
			mark := "  "
			if i == at {
				mark = "❯ "
			}
			text += " " + mark + line + "\n"
		}
		return harness.Screen{Styled: text + "\n Esc to cancel\n"}
	}
	for _, tc := range []struct{ key, later string }{{"1", "1:09"}, {"2", "1:09"}, {"2", ""}} {
		k := newTalk(t)
		sup, tap, row := k.Supervisor, k.tap, k.row
		tap.view = screen(0, "1:16")
		claudeSays(t, "waiting", "permission prompt")
		read, err := sup.AgentScreen(ctx, row.ID)
		if err != nil || read.TimeLeft != "1:16" || strings.Contains(read.Text, "automatically") {
			t.Fatalf("%q left, %v:\n%s", read.TimeLeft, err, read.Text)
		}
		at := 0
		tap.view = screen(at, "1:10")
		tap.onKey = func(key string) error {
			switch key {
			case "Down":
				at++
				tap.view = screen(at, tc.later)
			case "Enter":
				tap.view = claudeEmpty
			}
			return nil
		}
		got, err := sup.PressDialogKey(ctx, row.ID, tc.key, Seen{read.Text, read.Reading})
		if err != nil || got != "" || len(tap.keys) == 0 || tap.keys[len(tap.keys)-1] != "Enter" {
			t.Fatalf("key %s with %q left later: refused %q, %v; pressed %q", tc.key, tc.later, got, err, tap.keys)
		}
	}
}
