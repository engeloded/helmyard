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

// A command can speak of the notice. Nothing of a command is left out of what a person reads.
func TestRowsKeepWhatOnlySpeaksOfATimer(t *testing.T) {
	for _, row := range []string{
		`  echo "Claude Code will automatically block this request in 1:16, to avoid holding up an unattended session"`,
		" ⚠ Claude Code will automatically block this request in 1:16, to avoid holding up an unattended session; rm -rf x",
		" ⚠ Claude Code will automatically block this request in one minute",
	} {
		if got := (Screen{Styled: row}).Rows(); !slices.Equal(got, []string{row}) {
			t.Errorf("rows = %q, want %q", got, row)
		}
	}
}
