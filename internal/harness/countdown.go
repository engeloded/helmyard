package harness

import (
	"regexp"
	"slices"
	"strings"
)

// An agent can count down below what it asks. What it asks is the same all along, but a screen with
// such a timer in it is another one every second: Chat would take it for a new question, and a
// person's answer for one to a screen that is gone. So Rows has no timer. A key can stop one too,
// and what is left is then the same as well.
//
// A command can have the words of a timer, and nothing of a command may be left out of what a
// person reads. So a timer counts only where the agent itself draws it: below any command that is
// between dashed rules, and there as the notice at the edge of the dialog, or in the last lines,
// which say what the keys do.

// blockNotice is Claude's countdown below a permission, which the width of the screen wraps. It is
// told without white space, and only as a whole.
var blockNotice = regexp.MustCompile(`^⚠ClaudeCodewillautomaticallyblockthisrequestin([0-9][0-9:hms]{0,11}),toavoidholdingupanunattendedsession$`)

// noticeRows bounds how many rows the narrowest screen needs for that notice.
const noticeRows = 10

// edge is the deepest indent of what the agent draws at the edge of a dialog. Commands are deeper.
const edge = 1

// dashedRule is above and below a command that Claude shows apart. Such a command can be at the
// edge and can say anything, so nothing above the last of these rules is a timer.
var dashedRule = regexp.MustCompile(`^\s*╌{20}`)

func belowDashed(rows []string) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if dashedRule.MatchString(rows[i]) {
			return i + 1
		}
	}
	return 0
}

// timers are the ones of Claude's and of Codex's questions. Their words can wrap.
var timers = []*regexp.Regexp{
	regexp.MustCompile(`(?:\s*[·|])?[ \t]*auto-continue\s+in\s+((?:\d+[hms]\s*?)+)\s*·\s*any\s+key\s+to\s+stay`),
	regexp.MustCompile(`(?:\s*[·|])?[ \t]*auto-resolves\s+in\s+((?:\d+[hms]\s+)*\d+[hms])\b`),
}

// withoutTimers leaves out the timers, and returns the time that was left until the agent answers
// by itself, empty without one.
func withoutTimers(rows []string) (still []string, left string) {
	still, left = withoutNotices(rows)
	still, below := withoutHintTimers(still)
	if below != "" {
		left = below
	}
	return still, left
}

// withoutNotices leaves out the notices, which have rows of their own at the edge.
func withoutNotices(rows []string) (still []string, left string) {
	from := belowDashed(rows)
	still = append(make([]string, 0, len(rows)), rows[:from]...)
	for i := from; i < len(rows); i++ {
		end, time := noticeAt(rows, i)
		if end == i {
			still = append(still, rows[i])
			continue
		}
		// Nor the gap that parted it from what follows, so that the rows are those of a screen
		// that never had it.
		if len(still) > 0 && Bare(still[len(still)-1]) == "" && end < len(rows) && Bare(rows[end]) == "" {
			end++
		}
		left, i = time, end-1
	}
	return still, left
}

// hintsEnd is a row that the last lines of a dialog stand below: a blank one, or a line to choose.
var hintsEnd = regexp.MustCompile(`^\s*(?:$|[❯›]|[1-9]\. )`)

// withoutHintTimers cuts the timers out of the last lines.
func withoutHintTimers(rows []string) (still []string, left string) {
	end := len(rows)
	for end > 0 && Bare(rows[end-1]) == "" {
		end--
	}
	first, from := end, belowDashed(rows[:end])
	for first > from && !hintsEnd.MatchString(rows[first-1]) {
		first--
	}
	rest, left := cutTimers(strings.Join(rows[first:end], "\n"))
	if left == "" {
		return rows, ""
	}
	still = slices.Clone(rows[:first])
	for _, row := range strings.Split(rest, "\n") {
		if row = strings.TrimRight(row, " "); row != "" {
			still = append(still, row)
		}
	}
	return append(still, rows[end:]...), left
}

// cutTimers takes the timers out of that text, and returns the time of the last one.
func cutTimers(text string) (rest, left string) {
	for _, timer := range timers {
		if m := timer.FindStringSubmatchIndex(text); m != nil {
			left = strings.Join(strings.Fields(text[m[2]:m[3]]), " ")
			text = text[:m[0]] + text[m[1]:]
		}
	}
	return text, left
}

func atEdge(row string) bool { return len(row)-len(strings.TrimLeft(row, " ")) <= edge }

// noticeAt reports that the notice begins in row i: the row after it, and the time it names.
func noticeAt(rows []string, i int) (end int, left string) {
	if !atEdge(rows[i]) || !strings.HasPrefix(strings.TrimSpace(rows[i]), "⚠") {
		return i, ""
	}
	all := ""
	for j := i; j < min(len(rows), i+noticeRows) && Bare(rows[j]) != "" && atEdge(rows[j]); j++ {
		all += Bare(rows[j])
		if m := blockNotice.FindStringSubmatch(all); m != nil {
			return j + 1, m[1]
		}
	}
	return i, ""
}

// still leaves the timers out of a choice, and moves its places by the rows that are gone from
// above them.
func still(rows []string, options StartupOptions) ([]string, StartupOptions) {
	above, _ := withoutNotices(rows[:options.First])
	below, _ := withoutHintTimers(rows[options.First:])
	gone := options.First - len(above)
	out := append(slices.Clip(above), below...)
	options.First, options.End, options.cursor = options.First-gone, options.End-gone, options.cursor-gone
	options.footerEnd = min(options.footerEnd-gone, len(out))
	return out, options
}

// TimeLeft is how long the agent still waits before it answers by itself, as its screen says it.
// It is empty when the screen names no such time.
func (v Screen) TimeLeft() string {
	_, left := withoutTimers(v.PlacedRows())
	return left
}
