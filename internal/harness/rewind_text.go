package harness

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

// startsOrIs compares two bare texts. An "…" at the end of the shown one stands for the rest.
func startsOrIs(shown, text string) bool {
	if start, cut := strings.CutSuffix(shown, "…"); cut {
		return strings.HasPrefix(text, start)
	}
	return shown == text
}

var elementStart = regexp.MustCompile(`<([a-z][\w-]*)(?:\s[^>]*)?>`)

// claudeShows: the list leaves out each element with its content, unless nothing else is there.
// The page after it has all of the message.
func claudeShows(shown, message string) bool {
	shown = Bare(shown)
	if startsOrIs(shown, Bare(message)) {
		return true
	}
	rest := Bare(withoutElements(message))
	return rest != "" && startsOrIs(shown, rest)
}

func withoutElements(text string) string {
	var out strings.Builder
	for {
		m := elementStart.FindStringSubmatchIndex(text)
		if m == nil {
			return out.String() + text
		}
		end := "</" + text[m[2]:m[3]] + ">"
		length := strings.Index(text[m[1]:], end)
		if length < 0 {
			out.WriteString(text[:m[1]])
			text = text[m[1]:]
			continue
		}
		out.WriteString(text[:m[0]])
		text = text[m[1]+length+len(end):]
	}
}

var (
	markdown = regexp.MustCompile("[*_`~#>|\\\\\\[\\]&]|(?m)^\\s*([-+]|\\d+[.)])\\s")
	fence    = regexp.MustCompile("(?m)^\\s*(```+|~~~+).*$")
	picture  = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	listMark = regexp.MustCompile(`(?m)^\s*\d+[.)]\s`)
)

// codexShows: Codex draws Markdown, so of a message with that only the letters and digits can be
// compared, without the language of a block of code, the numbers of a list and the file of a picture.
func codexShows(shown, message string) bool {
	if startsOrIs(Bare(shown), Bare(message)) {
		return true
	}
	if !markdown.MatchString(message) {
		return false
	}
	drawn := html.UnescapeString(message)
	drawn = fence.ReplaceAllString(drawn, "")
	drawn = Letters(listMark.ReplaceAllString(picture.ReplaceAllString(drawn, "$1"), ""))
	_, cut := strings.CutSuffix(Bare(shown), "…")
	shown = Letters(shown)
	return shown != "" && (shown == drawn || cut && strings.HasPrefix(drawn, shown))
}

// Letters leaves out all but the letters and digits.
func Letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return -1
	}, s)
}
