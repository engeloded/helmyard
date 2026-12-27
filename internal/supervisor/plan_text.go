package supervisor

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

// How Codex 0.180.0 draws a plan: a table gets columns that fit, or one line for each cell; a
// Mermaid diagram becomes a drawing; everything else keeps its letters and digits in their order.
var (
	listNumber    = regexp.MustCompile(`^[\s>]*\d+[.)]\s`)
	taskBox       = regexp.MustCompile(`^([\s>]*(?:[-*+]|\d+[.)])\s+)\[[ xX]\]\s`)
	tableRule     = regexp.MustCompile(`^[\s>]*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$`)
	fence         = regexp.MustCompile("^[\\s>]*(?:[-*+]\\s+|\\d+[.)]\\s+)?(`{3,}|~{3,})\\s*(\\w*)")
	codeSpan      = regexp.MustCompile("`[^`]*`")
	markdownImage = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	linkTitle     = regexp.MustCompile(`(\]\([^)\s]+)\s+(?:"[^"]*"|'[^']*')\)`)
	bareLink      = regexp.MustCompile(`<(https?://[^>\s]+)>`)
)

// planPart is a part of a plan that is drawn in one way.
type planPart struct {
	letters string
	// loose says that its words move around when it is drawn, and drawing that not all of them
	// have to be there, and that no more than those words need to.
	loose, drawing bool
}

// planParts takes a plan apart, leaving out what Codex does not draw.
func planParts(markdown string) []planPart {
	var parts []planPart
	add := func(text string, loose, drawing bool) {
		text = letters(text)
		if n := len(parts); n > 0 && parts[n-1].loose == loose && parts[n-1].drawing == drawing {
			parts[n-1].letters += text
		} else if text != "" {
			parts = append(parts, planPart{text, loose, drawing})
		}
	}
	lines, open, diagram, table := strings.Split(markdown, "\n"), "", false, false
	for i, line := range lines {
		mark := fence.FindStringSubmatch(line)
		switch {
		case open != "" && mark != nil && strings.HasPrefix(mark[1], open) && mark[2] == "":
			open = ""
		case open != "":
			add(withoutNumber(line), diagram, diagram)
		case mark != nil:
			open, diagram, table = mark[1], strings.EqualFold(mark[2], "mermaid"), false
		default:
			starts := strings.Contains(line, "|") && i+1 < len(lines) && strings.Contains(lines[i+1], "|") && tableRule.MatchString(lines[i+1])
			table = starts || table && strings.TrimSpace(line) != ""
			add(drawnLine(line, table), table, false)
		}
	}
	return parts
}

// drawnLine is a line without the markup that has letters.
func drawnLine(line string, table bool) string {
	if !table {
		line = withoutNumber(taskBox.ReplaceAllString(line, "$1"))
	}
	var out strings.Builder
	at := 0
	text := func(s string) {
		s = linkTitle.ReplaceAllString(markdownImage.ReplaceAllString(s, "$1"), "$1)")
		out.WriteString(html.UnescapeString(bareLink.ReplaceAllString(s, "$1 $1")))
	}
	for _, code := range codeSpan.FindAllStringIndex(line, -1) {
		text(line[at:code[0]])
		out.WriteString(line[code[0]:code[1]])
		at = code[1]
	}
	text(line[at:])
	return out.String()
}

// withoutNumber leaves out the number of a list's line: the agent counts anew.
func withoutNumber(row string) string { return listNumber.ReplaceAllString(row, "") }

// certainRows is how many rows with words have to be there when the plan's start is out of sight.
const certainRows = 3

// endsAs reports that the rows are the end of the plan as Codex draws it, without a word more or
// less. Unless cut, they begin with its first one.
func endsAs(markdown string, rows []string, cut bool) bool {
	parts, words := planParts(markdown), []string{}
	for _, row := range rows {
		if letters(row) != "" {
			words = append(words, row)
		}
	}
	m := planMatch{parts: parts, rows: words, cut: cut && len(words) >= certainRows, seen: map[[3]int]bool{}}
	if len(parts) == 0 {
		return len(words) == 0
	}
	return m.upTo(len(words), len(parts)-1, len(parts[len(parts)-1].letters))
}

// planMatch compares from the end. A row can begin with a number that is not of a list, and a
// loose part has no clear start, so there is more than one way to try.
type planMatch struct {
	parts []planPart
	rows  []string
	cut   bool
	seen  map[[3]int]bool // tried without success
}

// upTo compares the first rows with the parts up to this one, of which so many bytes are left.
func (m planMatch) upTo(rows, part, left int) (same bool) {
	for left == 0 {
		if part--; part < 0 {
			return rows == 0
		}
		left = len(m.parts[part].letters)
	}
	if rows == 0 {
		return m.cut
	}
	key := [3]int{rows, part, left}
	if m.seen[key] {
		return false
	}
	defer func() { m.seen[key] = !same }()
	if m.parts[part].loose {
		return m.loose(rows, part)
	}
	rest, row := m.parts[part].letters[:left], m.rows[rows-1]
	for _, words := range []string{letters(row), letters(withoutNumber(row))} {
		if strings.HasSuffix(rest, words) && m.upTo(rows-1, part, left-len(words)) {
			return true
		}
	}
	return false
}

// loose takes as many rows as have nothing but words of the part, and all of its letters.
func (m planMatch) loose(rows, part int) bool {
	p, missing := m.parts[part], map[rune]int{}
	for _, r := range p.letters {
		missing[r]++
	}
	need := len([]rune(p.letters))
	for ; ; rows-- {
		if (need == 0 || p.drawing) && m.upTo(rows, part, 0) {
			return true
		}
		if rows == 0 {
			return m.cut
		}
		for _, word := range strings.FieldsFunc(m.rows[rows-1], unicode.IsSpace) {
			word = letters(word)
			if !strings.Contains(p.letters, word) {
				return false
			}
			for _, r := range word {
				if missing[r]--; missing[r] >= 0 {
					need--
				}
			}
		}
	}
}
