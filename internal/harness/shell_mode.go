package harness

import "strings"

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
