package harness

import (
	"regexp"
	"slices"
	"strings"
)

// An agent can count down below what it asks. What it asks is the same all along, but a screen with
// such a timer in it is another one every second: Chat would take it for a new question, and a
// person's answer for one to a screen that is gone. So no row of a Screen has a timer. A key can
// stop one too, and what is left is then the same as well. So Rows has none of them.

// blockNotice is Claude's countdown below a permission, which the width of the screen wraps. It is
// told without white space, and only as a whole: a command can speak of it.
var blockNotice = regexp.MustCompile(`^⚠ClaudeCodewillautomaticallyblockthisrequestin([0-9][0-9:hms]{0,11}),toavoidholdingupanunattendedsession$`)

// noticeRows bounds how many rows the narrowest screen needs for that notice.
const noticeRows = 10

// rowTimers are timers that fit in a row, beside other words or alone.
var rowTimers = []*regexp.Regexp{
	// Claude's questions.
	regexp.MustCompile(`(?:\s*[·|])?\s*auto-continue in (?:\d+[hms] ?)+\s*· any key to stay`),
	// Codex's questions.
	regexp.MustCompile(`(?:\s*[·|])?\s*auto-resolves in (?:\d+[hms] ?)*\d+[hms]`),
}

// withoutTimers leaves out the timers, and returns the time that was left until the agent answers
// by itself, empty without one.
func withoutTimers(rows []string) (still []string, left string) {
	still = make([]string, 0, len(rows))
	for i := 0; i < len(rows); i++ {
		if end, time := noticeAt(rows, i); end > i {
			// Nor the gap that parted it from what follows, so that the rows are those of a screen
			// that never had it.
			if len(still) > 0 && Bare(still[len(still)-1]) == "" && end < len(rows) && Bare(rows[end]) == "" {
				end++
			}
			left, i = time, end-1
			continue
		}
		row := rows[i]
		for _, timer := range rowTimers {
			if found := timer.FindString(row); found != "" {
				left = timeIn.FindString(found)
				row = strings.TrimRight(strings.Replace(row, found, "", 1), " ")
			}
		}
		if row != "" || rows[i] == "" {
			still = append(still, row)
		}
	}
	return still, strings.TrimSpace(left)
}

var timeIn = regexp.MustCompile(`(?:\d+[hms] ?)+`)

// noticeAt reports that the notice begins in row i: the row after it, and the time it names.
func noticeAt(rows []string, i int) (end int, left string) {
	if !strings.HasPrefix(strings.TrimSpace(rows[i]), "⚠") {
		return i, ""
	}
	last := min(len(rows), i+noticeRows)
	blank := slices.IndexFunc(rows[i:last], func(row string) bool { return Bare(row) == "" })
	if blank >= 0 {
		last = i + blank
	}
	all := ""
	for j := i; j < last; j++ {
		all += Bare(rows[j])
		if m := blockNotice.FindStringSubmatch(all); m != nil {
			return j + 1, m[1]
		}
	}
	return i, ""
}

// TimeLeft is how long the agent still waits before it answers by itself, as its screen says it.
// It is empty when the screen names no such time.
func (v Screen) TimeLeft() string {
	all, _ := splitDim(v.Styled)
	_, left := withoutTimers(all)
	return left
}
