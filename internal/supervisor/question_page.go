package supervisor

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

// ownWords is what the line for the user's own words shows before there are any.
const ownWords = "Type something else"

// questionPage is one page of a dialog of questions as it is on the screen, whole.
type questionPage struct {
	// text is the question without blanks. On the last page it is all the answers.
	text  string
	lines []pageLine
	// cursor is the line that has it, from 1. The way on comes after the numbered lines.
	cursor int
	// way says that there is a line below the numbered ones that leads on.
	way bool
}

// pageLine is one numbered line, with the rows it takes. mark is "" where only one can be
// chosen, else "✔" or " ".
type pageLine struct {
	mark string
	rows []string
}

func (l pageLine) text() string { return plain(strings.Join(l.rows, "")) }

var (
	numberedRow = regexp.MustCompile(`^( *(❯)? *)([1-9])\. (?:\[(✔| )\] )?(.*)$`)
	wayRow      = regexp.MustCompile(`^ *(❯)? +(?:Next|Submit) *$`)
	// clippedRow is what a dialog says when it is taller than the screen.
	// leftOutRow is a row of a dialog where the agent wrote less than there is, see LEFT_OUT in
	// chatDialog.ts.
	leftOutRow = regexp.MustCompile(`(?i)…|\[\.\.\.|^\s*[↑↓]\s*(?:\d+ more|$)|\b\d+ (?:more|hidden|omitted|truncated) (?:lines?|rows?|chars?|characters?)\b|\+\s?\d+ lines?\b`)
	clippedRow = regexp.MustCompile(`^\s*[↑↓] \d+ more lines?\s*$`)
)

// readQuestionPage reads the dialog at the bottom of the screen. It reports false for all it
// does not know in full: a part of one, one with anything below it, or a pane that was scrolled.
func readQuestionPage(v harness.Screen) (questionPage, bool) {
	rows := dialogRows(v)
	name, rest := untilBlank(rows)
	if len(name) == 0 || !strings.HasPrefix(strings.TrimSpace(name[0]), "Ask") {
		return questionPage{}, false
	}
	first := 0
	for first < len(rest) && !numberedRow.MatchString(rest[first]) {
		first++
	}
	p := questionPage{text: plain(strings.Join(rest[:first], ""))}
	list, footer := untilBlank(rest[first:])
	column := -1
	for _, row := range list {
		at := numberedRow.FindStringSubmatchIndex(row)
		if at != nil {
			m := numberedRow.FindStringSubmatch(row)
			indent := len([]rune(m[1]))
			if column < 0 {
				column = indent
			}
			if indent == column && m[3] == strconv.Itoa(len(p.lines)+1) {
				p.lines = append(p.lines, pageLine{mark: m[4], rows: []string{m[5]}})
				if m[2] != "" {
					p.cursor = len(p.lines)
				}
				continue
			}
		}
		if len(p.lines) == 0 {
			return questionPage{}, false
		}
		last := &p.lines[len(p.lines)-1]
		last.rows = append(last.rows, row)
	}
	if len(p.lines) == 0 {
		return questionPage{}, false
	}
	if last := &p.lines[len(p.lines)-1]; last.mark != "" && len(last.rows) > 1 {
		if m := wayRow.FindStringSubmatch(last.rows[len(last.rows)-1]); m != nil {
			p.way, last.rows = true, last.rows[:len(last.rows)-1]
			if m[1] != "" {
				p.cursor = len(p.lines) + 1
			}
		}
	}
	for _, line := range p.lines {
		for i, row := range line.rows {
			if line.mark == "" { // the one that was chosen before
				line.rows[i] = strings.TrimSuffix(strings.TrimRight(row, " "), " ✔")
			}
		}
	}
	// Below a dialog that is over there would be something else.
	return p, strings.HasSuffix(plain(strings.Join(footer, "")), "esctocancel")
}

// dialogRows are the rows below the last rule across the screen, none when the dialog is not
// there as a whole. Claude draws another rule below it once the session has a name.
func dialogRows(v harness.Screen) []string {
	if v.Scrolled {
		return nil
	}
	rows := v.Rows()
	end := len(rows)
	for i := len(rows) - 1; i >= 0; i-- {
		switch {
		case clippedRow.MatchString(rows[i]):
			return nil
		case strings.HasPrefix(rows[i], harness.Rule):
			if plain(strings.Join(rows[i+1:end], "")) != "" {
				return rows[i+1 : end]
			}
			end = i
		}
	}
	return nil
}

// untilBlank cuts the first rows up to a blank one. Blank ones around them are dropped.
func untilBlank(rows []string) (part, rest []string) {
	for len(rows) > 0 && plain(rows[0]) == "" {
		rows = rows[1:]
	}
	for i, row := range rows {
		if plain(row) == "" {
			return rows[:i], rows[i+1:]
		}
	}
	return rows, nil
}

// asks reports that the page is that of the question: its text, each of its options and no
// other, and a line for the user's own words.
func (p questionPage) asks(q chat.Question) bool {
	if p.text != plain(q.Text) || len(p.lines) != len(q.Options)+1 || p.way != q.Multi || p.cursor == 0 {
		return false
	}
	for i, line := range p.lines {
		if (line.mark != "") != q.Multi || i < len(q.Options) && !line.shows(q.Options[i]) {
			return false
		}
	}
	return true
}

// shows reports that the line is the option: its label, and its description on rows of its own.
func (l pageLine) shows(o chat.Option) bool {
	for n := 1; n <= len(l.rows); n++ {
		if plain(strings.Join(l.rows[:n], "")) == plain(o.Label) {
			return plain(strings.Join(l.rows[n:], "")) == plain(o.Description)
		}
	}
	return false
}

// holds reports that the marks and the user's own words on a page of several are the answer.
func (p questionPage) holds(q chat.Question, a QuestionAnswer) bool {
	for i, line := range p.lines {
		own := i == len(q.Options)
		if (line.mark == "✔") != (own && a.Own != "" || !own && a.chooses(i)) {
			return false
		}
		if own && line.text() != plain(orDefault(a.Own, ownWords)) {
			return false
		}
	}
	return true
}

// sums reports that the page is the last one, with these answers to these questions.
func (p questionPage) sums(questions []chat.Question, answers []QuestionAnswer) bool {
	if !p.isLast() {
		return false
	}
	rest := p.text
	for i, q := range questions {
		var ok bool
		for _, text := range answers[i].written(q) {
			if after, found := strings.CutPrefix(rest, plain(q.Header+":"+text)); found {
				rest, ok = after, true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return rest == ""
}

func (p questionPage) isLast() bool {
	return len(p.lines) == 2 && p.lines[0].text() == "Submitanswers" && p.lines[1].text() == "Cancel"
}

// plain is a text without blanks, which a row can end with or not. A question of several rows
// has a bar beside it.
func plain(text string) string { return harness.Bare(strings.ReplaceAll(text, "│", "")) }

func orDefault(text, otherwise string) string {
	if text == "" {
		return otherwise
	}
	return text
}
