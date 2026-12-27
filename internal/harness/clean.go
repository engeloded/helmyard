package harness

import (
	"regexp"
	"strings"
	"unicode"
)

// escapeSequence matches a whole sequence of a terminal: a control sequence, a string such as a
// title or a link with its end, or a short one. Each may also start with its C1 byte.
var escapeSequence = regexp.MustCompile(`(?:\x1b\[|\x{9b})[0-?]*[ -/]*[@-~]` +
	`|(?:\x1b[\]PX^_]|[\x{90}\x{98}\x{9d}\x{9e}\x{9f}])[^\x07\x1b\x{9c}\n]*(?:\x07|\x1b\\|\x{9c})` +
	`|\x1b[ -/]*[0-~]`)

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// PlainText is a text as it may be typed into a terminal: without escape sequences and control
// characters, except for line breaks and tabs. Any of those could act as a key: the end mark of
// a paste, for one, lets the rest be typed. No control character is left, so nothing that is
// taken out can put a sequence together.
//
// web/src/lib/cleanText.ts does the same, so that the page shows what is typed.
func PlainText(text string) string {
	text = escapeSequence.ReplaceAllString(lineBreaks.Replace(strings.ToValidUTF8(text, "\uFFFD")), "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}

// AsCleaned keeps a text that only cleaning brought to begin with "/" or "!" from running: a
// space goes before it. given is the text as it came, cleaned what is left of it.
func AsCleaned(given, cleaned string) string {
	start := strings.TrimSpace(cleaned)
	for _, mark := range []string{"/", ShellMark} {
		if strings.HasPrefix(start, mark) && !strings.HasPrefix(strings.TrimSpace(given), mark) {
			return " " + cleaned
		}
	}
	return cleaned
}
