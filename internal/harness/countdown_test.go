package harness

import (
	"slices"
	"strings"
	"testing"
)

// permission is a permission of Claude as a narrow screen wraps it, with that notice.
func permission(notice ...string) Screen {
	rows := append([]string{" Bash command", "", " This shell -c script runs rm and", "could not be checked"}, notice...)
	return Screen{Styled: strings.Join(append(rows, "", " Do you want to proceed?", " ❯ 1. Yes", "   2. No", "", " Esc to cancel"), "\n")}
}

func notice(left string) []string {
	return []string{" ⚠ Claude Code will automatically", "block this request in " + left + ", to avoid", "holding", " up an unattended session"}
}

func TestRowsStayTheSameWhileATimerRuns(t *testing.T) {
	without := permission().Rows()
	for _, left := range []string{"10:00", "1:16", "1:15", "9s"} {
		shown := permission(notice(left)...)
		if got := shown.Rows(); !slices.Equal(got, without) {
			t.Errorf("rows with %s left = %q, want %q", left, got, without)
		}
		if got := shown.TimeLeft(); got != left {
			t.Errorf("time left = %q, want %q", got, left)
		}
	}
	if got := permission().TimeLeft(); got != "" {
		t.Errorf("time left without a timer = %q", got)
	}
}

func TestRowsLeaveOutATimerInARow(t *testing.T) {
	for row, want := range map[string]struct{ rows, left string }{
		"Enter to select · auto-continue in 45s · any key to stay": {"Enter to select", "45s"},
		"  tab to add notes · auto-resolves in 1m 00s":             {"  tab to add notes", "1m 00s"},
	} {
		shown := Screen{Styled: row}
		if got := shown.Rows(); !slices.Equal(got, []string{want.rows}) || shown.TimeLeft() != want.left {
			t.Errorf("%q: rows %q, time left %q", row, got, shown.TimeLeft())
		}
	}
}

// A command can have the words of a timer. Nothing of a command is left out of what a person reads.
func TestRowsKeepATimerInACommand(t *testing.T) {
	for _, command := range [][]string{
		{`   echo "Claude Code will automatically block this request in 1:16, to avoid holding up an unattended session"`},
		{"   ⚠ Claude Code will automatically block this request in 1:16, to avoid holding up an unattended session"},
		{"   ./deploy auto-resolves in 5m; rm -rf x"},
		{"   auto-resolves in 5s"},
		{"   auto-continue in 45s · any key to stay"},
		{" ⚠ Claude Code will automatically block this request in 1:16, to avoid holding up an unattended session; rm -rf x"},
	} {
		shown := permission(command...)
		rows := shown.Rows()
		if !slices.Equal(rows, shown.PlacedRows()) || shown.TimeLeft() != "" {
			t.Errorf("rows = %q, time left %q", rows, shown.TimeLeft())
		}
	}
}

func TestRowsLeaveOutAWrappedTimer(t *testing.T) {
	for text, left := range map[string]string{
		"  esc to interrupt · auto-resolves in 1m\n  05s":               "1m 05s",
		"  esc to interrupt · auto-resolves in\n  55s":                  "55s",
		"  Enter to select · auto-continue in 45s ·\n  any key to stay": "45s",
	} {
		shown := Screen{Styled: " 1. Yes\n\n" + text}
		want := strings.SplitN(strings.TrimRight(text[:strings.Index(text, " · auto")], " "), "\n", 2)[0]
		if got := shown.Rows(); !slices.Equal(got, []string{" 1. Yes", "", want}) || shown.TimeLeft() != left {
			t.Errorf("%q: rows %q, time left %q", text, got, shown.TimeLeft())
		}
	}
}

// A structured choice is read by its cursor, and is told without its timer all the same.
func TestAChoiceHasNoTimer(t *testing.T) {
	read := func(notice ...string) ([]string, StartupOptions) {
		rows := append([]string{strings.Repeat("─", 40), " Bash command", "", "   touch a", ""}, notice...)
		rows = append(rows, " Do you want to proceed?", " ❯ 1. Yes", "   2. No", "", " Enter to confirm · Esc to cancel")
		shown, options, _, ok := ReadScreenChoice(Screen{Styled: strings.Join(rows, "\n"), CursorHidden: true, Cols: 80})
		if !ok {
			t.Fatalf("no choice in %q", rows)
		}
		return shown, options
	}
	wantRows, want := read()
	rows, options := read(" ⚠ Claude Code will automatically block this request in 1:16, to avoid", " holding up an unattended session", "")
	if !slices.Equal(rows, wantRows) || options != want {
		t.Errorf("%q %+v, want %q %+v", rows, options, wantRows, want)
	}
}

// Claude also shows a command between dashed rules, no deeper than its own words.
func TestRowsKeepATimerInACommandBetweenDashedRules(t *testing.T) {
	dashed := " " + strings.Repeat("╌", 40)
	for _, command := range []string{
		" ./prepare &&\n auto-resolves in 5s",
		" cat <<EOF\n ⚠ Claude Code will automatically block this request in 1:16, to avoid\n holding up an unattended session\n EOF",
		" auto-continue in 45s · any key to stay",
	} {
		for _, below := range []string{"\n Do you want to proceed?\n ❯ 1. Yes", ""} {
			shown := Screen{Styled: " Bash command\n" + dashed + "\n" + command + "\n" + dashed + below}
			if got := shown.Rows(); !slices.Equal(got, shown.PlacedRows()) || shown.TimeLeft() != "" {
				t.Errorf("rows = %q, time left %q", got, shown.TimeLeft())
			}
		}
	}
}
