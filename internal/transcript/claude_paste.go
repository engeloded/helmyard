package transcript

import (
	"regexp"
	"strings"
)

// pasteTag opens or closes what Claude puts around a long paste in its records.
var pasteTag = regexp.MustCompile(`<(/?)pasted_content(?: id="([^"]*)")?>`)

// WithoutPastes is a text that Claude recorded, as it was before Claude wrapped what was pasted
// into it. A wrapper can stand anywhere, as after the marks of photos. Tags inside a paste are
// part of what was pasted, and so is a tag without its other half.
func WithoutPastes(text string) string {
	tags := pasteTag.FindAllStringSubmatchIndex(text, -1)
	var out strings.Builder
	done := 0
	for i := 0; i < len(tags); i++ {
		open := tags[i]
		if open[0] < done || open[3] > open[2] { // inside the paste before, or an end
			continue
		}
		end := pasteEnd(text, tags, i)
		if end == nil {
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(text[open[1]:end[0]], "\n"), "\n")
		out.WriteString(text[done:open[0]])
		out.WriteString(inner)
		done = end[1]
	}
	out.WriteString(text[done:])
	return out.String()
}

// pasteEnd is the tag that closes the one at tags[from], nil when none does. One with an id is
// closed by the first end with that id. Else the ends without one are counted.
func pasteEnd(text string, tags [][]int, from int) []int {
	id := func(tag []int) string {
		if tag[4] < 0 {
			return ""
		}
		return text[tag[4]:tag[5]]
	}
	want, depth := id(tags[from]), 0
	for _, tag := range tags[from+1:] {
		closes := tag[3] > tag[2]
		switch {
		case want != "" && closes && id(tag) == want:
			return tag
		case !closes:
			depth++
		case id(tag) == "" && depth > 0:
			depth--
		case id(tag) == "":
			return tag
		}
	}
	return nil
}
