package supervisor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

// claudeDialog behaves as the dialog of Claude 2.1.358 does.
type claudeDialog struct {
	questions []chat.Question
	page      int // len(questions) is the one with all answers
	cursor    int // the line, from 1; after the options come the own words and the way on
	chosen    []map[int]bool
	own       []string
	writing   bool
	named     bool // the session has a name, so there is a line below the dialog
	stuck     string
	result    [][]string
	closed    bool
	silent    bool // it writes nothing down
	cols      int  // of the terminal, 80 when it is 0
}

// wrapped breaks a long text into rows between its words, as Claude does.
func (d *claudeDialog) wrapped(text string) string {
	cols := d.cols
	if cols == 0 {
		cols = 80
	}
	var rows []string
	row := ""
	for _, word := range strings.Fields(text) {
		if row != "" && len(row)+1+len(word) > cols-12 {
			rows, row = append(rows, row), ""
		}
		row = strings.TrimSpace(row + " " + word)
	}
	return strings.Join(append(rows, row), "\n         ")
}

func openDialog(questions ...chat.Question) *claudeDialog {
	d := &claudeDialog{questions: questions, cursor: 1, own: make([]string, len(questions))}
	for range questions {
		d.chosen = append(d.chosen, map[int]bool{})
	}
	return d
}

func (d *claudeDialog) turnTo(page int) {
	d.page, d.cursor, d.writing = page, 1, false
	if len(d.questions) == 1 && page == 1 {
		d.finish()
	}
}

func (d *claudeDialog) finish() {
	d.closed = true
	for i, q := range d.questions {
		var answer []string
		for n, o := range q.Options {
			if d.chosen[i][n+1] {
				answer = append(answer, o.Label)
			}
		}
		if d.chosen[i][len(q.Options)+1] {
			answer = append(answer, d.own[i])
		}
		d.result = append(d.result, answer)
	}
}

func (d *claudeDialog) press(key string) {
	if d.closed || key == d.stuck {
		return
	}
	if key == "Escape" {
		d.closed = true
		return
	}
	if d.page == len(d.questions) {
		switch key {
		case "Left":
			d.turnTo(d.page - 1)
		case "1":
			d.finish()
		}
		return
	}
	q := d.questions[d.page]
	ownLine := len(q.Options) + 1
	n, err := strconv.Atoi(key)
	switch {
	case d.writing && key == "C-u":
		d.own[d.page] = ""
	case d.writing && key == "Enter" && q.Multi:
		d.writing, d.cursor = false, ownLine+1
	case d.writing && key == "Enter":
		d.chosen[d.page] = map[int]bool{ownLine: true}
		d.turnTo(d.page + 1)
	case d.writing:
	case err == nil && q.Multi && d.cursor <= ownLine && n <= ownLine:
		d.chosen[d.page][n] = !d.chosen[d.page][n]
	case err == nil && !q.Multi && n < ownLine:
		d.chosen[d.page] = map[int]bool{n: true}
		d.turnTo(d.page + 1)
	case err == nil && !q.Multi && n == ownLine:
		d.cursor, d.writing = n, true
	case key == "Enter" && d.cursor == ownLine+1:
		d.turnTo(d.page + 1)
	case key == "Left" && d.page > 0:
		d.turnTo(d.page - 1)
	case key == "Right" && len(d.questions) > 1:
		d.turnTo(d.page + 1)
	case key == "Right" && q.Multi:
		d.cursor = ownLine + 1
	}
}

func (d *claudeDialog) paste(text string) {
	ownLine := len(d.questions[d.page].Options) + 1
	if d.writing || d.chosen[d.page][ownLine] {
		d.writing, d.cursor = true, ownLine
		d.own[d.page] += text
	}
}

func (d *claudeDialog) view() harness.Screen {
	if d.closed {
		return claudeEmpty
	}
	at := func(line int) string {
		if line == d.cursor {
			return "  ❯ "
		}
		return "    "
	}
	rows := []string{"❯ an earlier message", "", strings.Repeat("─", 80), "  Ask  Colour   Sizes   Submit", ""}
	if d.page == len(d.questions) {
		for i, q := range d.questions {
			parts := []string{}
			for n, o := range q.Options {
				if d.chosen[i][n+1] {
					parts = append(parts, o.Label)
				}
			}
			if d.chosen[i][len(q.Options)+1] {
				own := d.own[i]
				if q.Multi && strings.Contains(own, ",") {
					own = `"` + own + `"`
				}
				parts = append(parts, own)
			}
			rows = append(rows, "  "+q.Header+":  "+d.wrapped(strings.Join(parts, ", ")))
		}
		rows = append(rows, "", at(1)+"1. Submit answers", at(2)+"2. Cancel")
	} else {
		q := d.questions[d.page]
		if words := strings.Fields(q.Text); len(words) > 8 {
			rows = append(rows, "  │ "+strings.Join(words[:8], " "), "  │ "+strings.Join(words[8:], " "))
		} else {
			rows = append(rows, "  "+q.Text)
		}
		mark := func(n int) string {
			switch {
			case q.Multi && d.chosen[d.page][n]:
				return "[✔] "
			case q.Multi:
				return "[ ] "
			}
			return ""
		}
		taken := func(n int) string {
			if !q.Multi && d.chosen[d.page][n] {
				return " ✔"
			}
			return ""
		}
		for n, o := range q.Options {
			rows = append(rows, fmt.Sprintf("%s%d. %s%s%s", at(n+1), n+1, mark(n+1), o.Label, taken(n+1)))
			if o.Description != "" {
				rows = append(rows, "       "+o.Description)
			}
		}
		own := len(q.Options) + 1
		words := d.own[d.page]
		if words == "" {
			words = ownWords
		}
		rows = append(rows, fmt.Sprintf("%s%d. %s%s%s", at(own), own, mark(own), d.wrapped(words), taken(own)))
		if q.Multi {
			way := "Next"
			if len(d.questions) == 1 {
				way = "Submit"
			}
			rows = append(rows, at(own+1)+"   "+way)
		}
	}
	rows = append(rows, "", "  ↑/↓ to navigate · esc to cancel")
	if d.named {
		rows = append(rows, "────────── the name of the session ─")
	}
	return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 2, CursorY: 7}
}

var (
	colour = chat.Question{Text: "Which colour?", Header: "Colour", Options: []chat.Option{{Label: "Red", Description: "As a fire engine"}, {Label: "Blue"}}}
	sizes  = chat.Question{Header: "Sizes", Text: "Which sizes should the shop in the old town offer on a rainy day?", Multi: true,
		Options: []chat.Option{{Label: "Small"}, {Label: "Medium"}, {Label: "Large"}}}
)
