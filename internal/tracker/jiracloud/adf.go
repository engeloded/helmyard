package jiracloud

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// node is a part of a text in Atlassian's document format (ADF).
type node struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Attrs struct {
		Level     int    `json:"level"`
		Language  string `json:"language"`
		Text      string `json:"text"`
		ShortName string `json:"shortName"`
		URL       string `json:"url"`
		State     string `json:"state"`
		Title     string `json:"title"`
		Order     int    `json:"order"`
		Timestamp string `json:"timestamp"` // of a date, in milliseconds
	} `json:"attrs"`
	Marks []struct {
		Type  string `json:"type"`
		Attrs struct {
			Href string `json:"href"`
		} `json:"attrs"`
	} `json:"marks"`
	Content []node `json:"content"`
}

const (
	notShown = "*(not shown here)*"
	// maxDepth bounds the walk of a text that somebody else made.
	maxDepth = 40
)

// markdown turns a text of Jira into Markdown. What has no counterpart is named, not dropped.
func markdown(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var doc node
	if json.Unmarshal(raw, &doc) != nil {
		return notShown
	}
	return tracker.Prose(strings.TrimSpace(blocks(doc.Content, 0)))
}

func blocks(nodes []node, depth int) string {
	var out []string
	for _, n := range nodes {
		if text := block(n, depth+1); text != "" {
			out = append(out, text)
		}
	}
	return strings.Join(out, "\n\n")
}

func block(n node, depth int) string {
	if depth > maxDepth {
		return notShown
	}
	switch n.Type {
	case "paragraph":
		return inline(n.Content)
	case "heading":
		return strings.Repeat("#", min(max(n.Attrs.Level, 1), 6)) + " " + inline(n.Content)
	case "bulletList":
		return list(n, depth, func(int) string { return "- " })
	case "orderedList":
		first := max(n.Attrs.Order, 1)
		return list(n, depth, func(i int) string { return fmt.Sprintf("%d. ", first+i) })
	case "taskList", "decisionList":
		return list(n, depth, func(i int) string {
			if n.Content[i].Attrs.State == "DONE" {
				return "- [x] "
			}
			return "- [ ] "
		})
	case "codeBlock":
		var code strings.Builder
		for _, part := range n.Content {
			code.WriteString(part.Text)
		}
		fence := "```"
		for strings.Contains(code.String(), fence) {
			fence += "`"
		}
		return fence + word(n.Attrs.Language) + "\n" + code.String() + "\n" + fence
	case "blockquote", "panel":
		return indent(blocks(n.Content, depth), "> ", "> ")
	case "expand", "nestedExpand":
		return strings.TrimSpace("**" + escape(n.Attrs.Title) + "**\n\n" + blocks(n.Content, depth))
	case "rule":
		return "---"
	case "table":
		return table(n)
	case "taskItem", "decisionItem", "text", "hardBreak", "mention", "emoji", "inlineCard", "date", "status":
		return inline([]node{n})
	case "blockCard", "embedCard":
		return address(n.Attrs.URL)
	}
	if len(n.Content) > 0 {
		return blocks(n.Content, depth)
	}
	return notShown
}

func list(n node, depth int, mark func(i int) string) string {
	var out []string
	for i, item := range n.Content {
		text := ""
		switch item.Type {
		case "taskItem", "decisionItem":
			text = inline(item.Content)
		default:
			text = blocks(item.Content, depth)
		}
		if strings.HasSuffix(item.Type, "List") { // a list right inside a list
			out = append(out, indent(block(item, depth+1), "  ", "  "))
			continue
		}
		start := mark(i)
		out = append(out, indent(text, start, strings.Repeat(" ", len(start))))
	}
	return strings.Join(out, "\n")
}

func indent(text, first, next string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		before := next
		if i == 0 {
			before = first
		}
		lines[i] = strings.TrimRight(before+line, " ")
	}
	return strings.Join(lines, "\n")
}

func table(n node) string {
	var out []string
	for i, row := range n.Content {
		var cells []string
		for _, cell := range row.Content {
			text := strings.Join(strings.Fields(blocks(cell.Content, maxDepth/2)), " ")
			cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(text, `\|`, "|"), "|", `\|`))
		}
		out = append(out, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			out = append(out, "|"+strings.Repeat(" --- |", len(cells)))
		}
	}
	return strings.Join(out, "\n")
}

func inline(nodes []node) string {
	var out strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			out.WriteString(marked(n))
		case "hardBreak":
			out.WriteString("  \n")
		case "mention":
			out.WriteString("**" + escape(n.Attrs.Text) + "**")
		case "emoji":
			if n.Attrs.Text != "" {
				out.WriteString(n.Attrs.Text)
			} else {
				out.WriteString(escape(n.Attrs.ShortName))
			}
		case "date":
			out.WriteString(day(n.Attrs.Timestamp))
		case "status":
			out.WriteString("`" + word(n.Attrs.Text) + "`")
		case "inlineCard":
			out.WriteString(address(n.Attrs.URL))
		default:
			if text := inline(n.Content); text != "" {
				out.WriteString(text)
			} else {
				out.WriteString(notShown)
			}
		}
	}
	return lineStarts(out.String())
}

// What begins a line of Markdown as a list, a rule or the underline of a heading.
var (
	bullet = regexp.MustCompile(`(?m)^([ \t]*)([-+])([ \t]|$)`)
	number = regexp.MustCompile(`(?m)^([ \t]*[0-9]{1,9})([.)])([ \t]|$)`)
	rule   = regexp.MustCompile(`(?m)^([ \t]*)(-[- \t]*|=[= \t]*)$`)
)

// lineStarts keeps lines that somebody typed from becoming a list, a rule or a heading.
func lineStarts(text string) string {
	text = bullet.ReplaceAllString(text, `$1\$2$3`)
	text = number.ReplaceAllString(text, `$1\$2$3`)
	return rule.ReplaceAllString(text, `$1\$2`)
}

// day is the date of a date node, which is a day in UTC.
func day(timestamp string) string {
	ms, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return notShown
	}
	return time.UnixMilli(ms).UTC().Format(time.DateOnly)
}

func marked(n node) string {
	text := n.Text
	if strings.TrimSpace(text) == "" {
		return text
	}
	href, code := "", false
	for _, mark := range n.Marks {
		switch mark.Type {
		case "code":
			code = true
		case "link":
			href = mark.Attrs.Href
		}
	}
	if code {
		text = "`" + strings.ReplaceAll(text, "`", "'") + "`"
	} else {
		text = escape(text)
		// Marks go around the words: Markdown knows none beside a space.
		body := strings.TrimSpace(text)
		before, after, _ := strings.Cut(text, body)
		for _, mark := range n.Marks {
			switch mark.Type {
			case "strong":
				body = "**" + body + "**"
			case "em":
				body = "*" + body + "*"
			case "strike":
				body = "~~" + body + "~~"
			}
		}
		text = before + body + after
	}
	if href != "" && isWeb(href) {
		return "[" + text + "](<" + href + ">)"
	}
	return text
}

func isWeb(address string) bool {
	return (strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")) && !strings.ContainsAny(address, "<> \n")
}

func address(url string) string {
	if !isWeb(url) {
		return notShown
	}
	return "<" + url + ">"
}

func word(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '`' || r == '\n' {
			return -1
		}
		return r
	}, text)
}

var special = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`, "~", `\~`)

// entity is what Markdown would show as another character.
var entity = regexp.MustCompile(`&([a-zA-Z][a-zA-Z0-9]*;)`)

// escape keeps what somebody typed from being Markdown.
func escape(text string) string { return entity.ReplaceAllString(special.Replace(text), `\&$1`) }

// document is a comment as Jira wants it: each paragraph of the text, as it was typed.
func document(text string) any {
	type m = map[string]any
	content := []any{}
	for paragraph := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		parts := []any{}
		for i, line := range strings.Split(strings.Trim(paragraph, "\n"), "\n") {
			if i > 0 {
				parts = append(parts, m{"type": "hardBreak"})
			}
			if line != "" {
				parts = append(parts, m{"type": "text", "text": line})
			}
		}
		content = append(content, m{"type": "paragraph", "content": parts})
	}
	return m{"type": "doc", "version": 1, "content": content}
}

// same reports that Jira has a document as it was sent, to the last space.
func same(stored json.RawMessage, sent any) bool {
	raw, err := json.Marshal(sent)
	var here, there node
	return err == nil && json.Unmarshal(raw, &here) == nil && json.Unmarshal(stored, &there) == nil && slices.Equal(typed(here), typed(there))
}

// typed is the text of each block as somebody typed it. Jira can split a line into pieces or mark
// an address in it, and that is no other text.
func typed(doc node) []string {
	var out []string
	for _, n := range doc.Content {
		if n.Type != "paragraph" {
			out = append(out, n.Type+": "+block(n, 1))
			continue
		}
		var text strings.Builder
		for _, part := range n.Content {
			switch part.Type {
			case "text":
				text.WriteString(part.Text)
			case "hardBreak":
				text.WriteString("\n")
			default:
				text.WriteString(inline([]node{part}))
			}
		}
		out = append(out, text.String())
	}
	return out
}
