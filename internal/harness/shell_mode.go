package harness

import (
	"regexp"
	"strings"
)

// ShellMark begins a line that an agent runs in a shell. It is there in place of the mark of the
// input box when that stands in shell mode: what is in it then runs.
const ShellMark = "!"

// AsMessage keeps an agent from running a text in a shell.
func AsMessage(text string) string {
	if strings.HasPrefix(text, ShellMark) {
		return " " + text
	}
	return text
}

// InShellMode reports that what is in the input box would run.
func InShellMode(v Screen) bool {
	box, ok := findComposer(v)
	return ok && box.shell
}

// ShellHolds reports that the input box stands in shell mode with the whole of that line in sight
// and nothing else. What the agent shows only in part, or as "[Pasted text]", is not enough: nobody
// could tell what would run.
func ShellHolds(v Screen, line string) bool {
	box, ok := findComposer(v)
	return ok && box.shell && Bare(ShellMark+box.text) == Bare(line)
}

// RunsWith reports that the text is part of what would run.
func RunsWith(v Screen, text string) bool {
	box, ok := findComposer(v)
	return ok && box.shell && Bare(text) != "" && strings.Contains(Bare(ShellMark+box.text), Bare(text))
}

// GivenBack reports that the box holds the message that the agent put back there, in whatever mode:
// it does so without the space that was typed before a "!".
func GivenBack(v Screen, text string, photos int) bool {
	return ComposerHolds(v, text, photos) || photos == 0 && ShellHolds(v, text)
}

// ShowsEnd reports that the input box may show only the end of its text.
func ShowsEnd(v Screen) bool {
	box, ok := findComposer(v)
	return ok && showsEnd(v, box)
}

// ShowsNothingRuns reports that the rows below the message box are there, and tell of no work. With a
// text in the box they never do.
func (r ShellRules) ShowsNothingRuns(shown Screen) bool {
	if r.Runs == nil {
		return false
	}
	shown.Scrolled = false // what the agent shows is all there
	box, ok := findComposer(shown)
	if !ok || strings.TrimSpace(box.text) != "" {
		return false
	}
	runs, known := r.Runs(shown.PlacedRows()[box.bottom+1:])
	return known && !runs
}

// shownInPart is a line of which the agent does not show all, without its white space.
var shownInPart = regexp.MustCompile(`…$|\[Pastedtext`)

// LineCameBack reports that the line stands in shell mode in the input box. Any does when the line is
// "", or when one of the two is not shown whole, since nobody can compare them then.
func LineCameBack(shown Screen, line string) bool {
	box, ok := findComposer(shown)
	if !ok || !box.shell || Bare(box.text) == "" {
		return false
	}
	return line == "" || shownInPart.MatchString(Bare(line)) || shownInPart.MatchString(Bare(box.text)) || ShellHolds(shown, line)
}

// lineRunning is what Claude shows below a shell line that runs.
var lineRunning = regexp.MustCompile(`^\s+⎿[\s\x{a0}]+Running…`)

// RunningLine reads the shell line that runs above the message box, "" when it is not in sight.
func RunningLine(v Screen) string {
	rows := v.Rows()
	last := len(rows) - 1
	for last >= 0 && !lineRunning.MatchString(rows[last]) {
		last--
	}
	for first := last - 1; first >= 0; first-- {
		if strings.HasPrefix(rows[first], ShellMark) {
			return strings.Join(rows[first:last], "\n")
		}
		if !strings.HasPrefix(rows[first], "  ") { // its further rows are indented
			break
		}
	}
	return ""
}
