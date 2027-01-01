package tmux

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"
)

// capture-pane says either what each row holds, to its last cell, or with -J which rows
// wrapped, but from tmux 3.4 on it then leaves out the blank cells that have a background.
// So a snapshot draws the rows, and reads from the joined lines only where they wrapped.

// styling is what capture-pane -e puts between the characters.
var styling = regexp.MustCompile(`\x1b\[[0-9;:]*m|\x1b\]8;[^\x07\x1b]*(?:\x07|\x1b\\)|[\x0e\x0f]`)

// wrapped tells for each row whether the next one goes on from it. A row that left its last
// column empty, for a wide character that had no room there, comes back without that column.
func wrapped(rows, joined [][]byte) (cut [][]byte, goesOn []bool) {
	cut, goesOn = make([][]byte, len(rows)), make([]bool, len(rows))
	line, rest := 0, ""
	if len(joined) > 0 {
		rest = string(joined[0])
	}
	for i, row := range rows {
		cut[i] = row
		text := string(styling.ReplaceAll(row, nil))
		if len(rest) > len(text) && text != "" && strings.HasPrefix(rest, text) {
			goesOn[i], rest = true, rest[len(text):]
			continue
		}
		if short, ok := strings.CutSuffix(text, " "); ok && len(rest) > len(short) && short != "" &&
			strings.HasPrefix(rest, short) && wide(rest[len(short):]) && bytes.HasSuffix(row, []byte(" ")) {
			cut[i], goesOn[i], rest = row[:len(row)-1], true, rest[len(short):]
			continue
		}
		line++
		rest = ""
		if line < len(joined) {
			rest = string(joined[line])
		}
	}
	return cut, goesOn
}

// wide tells whether s begins with a character of two columns, as far as this matters: the
// blocks of East Asian scripts and of emoji.
func wide(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r >= 0x1100 && r <= 0x115f || r >= 0x2e80 && r <= 0xa4cf || r >= 0xac00 && r <= 0xd7a3 ||
		r >= 0xf900 && r <= 0xfaff || r >= 0xfe30 && r <= 0xfe4f || r >= 0xff00 && r <= 0xff60 ||
		r >= 0xffe0 && r <= 0xffe6 || r >= 0x2300 && r <= 0x2bff || r >= 0x1f300 && r <= 0x1faff ||
		r >= 0x20000 && r <= 0x3fffd
}
