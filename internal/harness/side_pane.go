package harness

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// sideBar is the line between an agent's own column and its side pane, such as the one for a plan
// in Claude or for a file in Codex.
const sideBar = '│'

// leastColumn is narrower than what either agent leaves for itself beside a pane.
const leastColumn = 20

var (
	// columnRule is a rule across the agent's column. It can hold the name of the session.
	columnRule = regexp.MustCompile(`^(?:─{4}.*─|▔+)$`)
	// ruleToBar is a rule that ends at a line, as it does beside a pane.
	ruleToBar = regexp.MustCompile(`^(?:─{20}.*─|▔{20,})│`)
)

type SideState int

const (
	SideNone SideState = iota
	SideThere
	SideUnsure
	SideFocused // the cursor is in it, and so are the keys
)

// WithoutSidePane leaves only the agent's own column of a screen. When something may be a side pane
// and may as well be what the agent shows, or the cursor is in the pane, the screen is empty and
// says which: no reader finds a message box or a dialog there, and nothing is typed.
func WithoutSidePane(v Screen) Screen {
	rows, _ := splitDim(v.Styled)
	column, end, state := findSidePane(rows)
	if state == SideNone {
		return v
	}
	if state == SideThere && v.CursorY < end && v.CursorX >= column {
		state = SideFocused
	}
	if state != SideThere {
		return Screen{Scrolled: v.Scrolled, Side: state, Cramped: v.Cramped}
	}
	styled := strings.Split(v.Styled, "\n")
	for i, row := range rows[:end] {
		at, _ := barAt(row, column)
		styled[i] = cutStyled(styled[i], at)
	}
	v.Styled = strings.Join(styled, "\n")
	v.Roomy = false // the pane has a part of the room
	return v
}

// findSidePane returns the column of the line beside the agent's own, and how many rows have it. The
// line is in each row from the first one down to the bottom, or to the rule across the whole
// screen above the message box. What an agent shows itself is not so: its own rules cross it, and a
// blank row ends it.
func findSidePane(rows []string) (column, end int, state SideState) {
	var columns []int
	for ; end < len(rows); end++ {
		next := columnsOfBars(rows[end], columns, end == 0)
		if len(next) == 0 {
			break
		}
		columns = next
	}
	toBottom := end == len(rows)
	if end > 0 && (toBottom || strings.HasPrefix(rows[end], Rule)) {
		var sure []int
		for _, c := range columns {
			if hasColumn(rows[:end], c, toBottom) {
				sure = append(sure, c)
			}
		}
		if len(sure) == 1 && isClear(rows[:end], sure[0]) {
			return sure[0], end, SideThere
		}
		if toBottom || len(sure) > 0 {
			return 0, 0, SideUnsure
		}
	}
	for _, row := range rows {
		if ruleToBar.MatchString(row) {
			return 0, 0, SideUnsure
		}
	}
	return 0, 0, SideNone
}

// hasColumn reports that what is left of the line is a column of its own: a rule of the agent's ends
// there, or, above a message box, the row before that is blank but for a hint at its right end.
func hasColumn(rows []string, column int, toBottom bool) bool {
	for _, row := range rows {
		if at, _ := barAt(row, column); columnRule.MatchString(row[:at]) {
			return true
		}
	}
	last := rows[len(rows)-1]
	at, _ := barAt(last, column)
	hint := strings.TrimLeft(last[:at], " ")
	return !toBottom && (hint == "" || at-len(hint) >= leastColumn)
}

func isClear(rows []string, column int) bool {
	for _, row := range rows {
		if _, one := barAt(row, column); !one {
			return false
		}
	}
	return true
}

// columnsOfBars returns the columns that have a bar in this row, too.
func columnsOfBars(row string, known []int, first bool) (columns []int) {
	if first {
		for _, b := range barsOf(row) {
			for c := max(b.least, leastColumn); c <= b.most; c++ {
				known = append(known, c)
			}
		}
	}
	for _, c := range known {
		if at, _ := barAt(row, c); at >= 0 {
			columns = append(columns, c)
		}
	}
	return columns
}

// barAt returns the place of the bar in the row that is in that column, -1 for none, and whether it
// is the only one that can be.
func barAt(row string, column int) (at int, one bool) {
	at = -1
	for _, b := range barsOf(row) {
		if b.least <= column && column <= b.most {
			if at >= 0 {
				return at, false
			}
			at = b.at
		}
	}
	return at, at >= 0
}

// bar is a line in a row: its place in the text, and between which columns it is.
type bar struct{ at, least, most int }

func barsOf(row string) (bars []bar) {
	least, most := 0, 0
	for at, r := range row {
		if r == sideBar {
			bars = append(bars, bar{at, least, most})
		}
		l, m := cellsOf(r)
		least, most = least+l, most+m
	}
	return bars
}

// cellsOf returns how many columns a character takes, at least and at most: terminals do not agree
// about symbols and emoji.
func cellsOf(r rune) (least, most int) {
	switch {
	case r < 0x300:
		return 1, 1
	case r == 0xFE0F: // makes an emoji of the symbol before it
		return 0, 1
	case r == 0x200D: // makes one emoji of two
		return -2, 0
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0, 0
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF && r != 0x303F, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE6F, r >= 0xFF01 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2, 2
	case r >= 0x2300 && r <= 0x23FF, r >= 0x25A0 && r <= 0x27BF, r >= 0x2B00 && r <= 0x2BFF, r >= 0x10000:
		return 1, 2
	}
	return 1, 1
}

// cutStyled keeps the first bytes of the text of a row, without the blanks at its end, and all
// styles: those of what is cut off can go on in the next row.
func cutStyled(row string, keep int) string {
	var text, after strings.Builder
	at := 0
	add := func(s string) {
		n := min(len(s), keep)
		keep -= n
		for s = s[:n]; s != ""; {
			r, size := utf8.DecodeRuneInString(s)
			if r != ' ' {
				text.WriteString(after.String())
				after.Reset()
				text.WriteString(s[:size])
			} else {
				after.WriteByte(' ')
			}
			s = s[size:]
		}
	}
	for _, m := range terminalEscape.FindAllStringIndex(row, -1) {
		add(row[at:m[0]])
		after.WriteString(row[m[0]:m[1]])
		at = m[1]
	}
	add(row[at:])
	// The blanks go, the styles between them stay.
	rest := after.String()
	for _, m := range terminalEscape.FindAllString(rest, -1) {
		text.WriteString(m)
	}
	return text.String()
}
