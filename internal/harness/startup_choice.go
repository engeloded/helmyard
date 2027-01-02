package harness

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const StartupChoiceKind = "choice"

var (
	choiceFrame    = regexp.MustCompile(`^(?:▔+ (.+)| (.+…)) ▔+ *$`)
	startConfirm   = regexp.MustCompile(`(?i)(?:^|[·•|])(?:press)?enter(?:to)?(?:confirm|continue|select|choose|accept)(?:$|[·•|])`)
	startEscape    = regexp.MustCompile(`(?i)(?:^|[·•|])(?:press)?esc(?:ape)?`)
	startHintLead  = regexp.MustCompile(`(?i)^\s*(?:(?:press\s+)?(?:enter|esc(?:ape)?)\b|[↑↓])`)
	startCancel    = regexp.MustCompile(`(?i)(?:^|[·•|])(?:press)?esc(?:ape)?(?:to)?(?:cancel|exit|close|back|goback|skip)(?:$|[·•|])`)
	startCursor    = regexp.MustCompile(`^ *[❯›] +`)
	startNumber    = regexp.MustCompile(`^[1-9]\.\s+`)
	startHintRow   = regexp.MustCompile(`(?i)\n[ \t]*((?:press[ \t]+)?(?:enter\b|esc(?:ape)?\b)|[↑↓])`)
	startHighlight = regexp.MustCompile(`\x1b\[(?:[0-9]+;)*7(?:;[0-9]+)*m`)
	startClipped   = regexp.MustCompile(`(?i)…|\.\.\.|^\s*[↑↓](?:\s*\d+\s+more)?\s*$|\b\d+ (?:more|hidden|omitted|truncated) (?:lines?|rows?|chars?|characters?)\b|\+\s?\d+ lines?\b`)
)

// StartupOptions describes the choice block of a terminal selector.
type StartupOptions struct {
	First          int    `json:"first"`
	End            int    `json:"end"`
	Cancel         bool   `json:"cancel"`
	Caption        string `json:"caption,omitempty"`
	StartupOnly    bool   `json:"-"`
	cursor, column int
	footerEnd      int
}

// ReadStartupOptions recognizes the shape of a startup choice without using the question's
// wording. The question, options and key hints must each occupy their own block, with one
// selection cursor and a footer that explicitly says what Enter does.
func ReadStartupOptions(rows []string) (StartupOptions, bool) {
	caption := ""
	if len(rows) > 0 {
		if found := choiceFrame.FindStringSubmatch(rows[0]); found != nil {
			caption = found[1] + found[2]
		}
	}
	cursor := slices.IndexFunc(rows, startCursor.MatchString)
	if cursor < 0 {
		return StartupOptions{}, false
	}
	column := startCursor.FindStringIndex(rows[cursor])[1] - (len("❯") - 1)
	footer, end, hints := startupFooter(rows, cursor+1, column, caption != "" || plainChoiceRule(rows[0]))
	if footer < 0 {
		return StartupOptions{}, false
	}
	content := rows[:end]
	if caption != "" {
		content = content[1:]
	}
	if slices.ContainsFunc(content, startClipped.MatchString) {
		return StartupOptions{}, false
	}
	if slices.ContainsFunc(rows[cursor+1:], startCursor.MatchString) {
		return StartupOptions{}, false
	}
	listEnd := footer
	for listEnd > 0 && strings.TrimSpace(rows[listEnd-1]) == "" {
		listEnd--
	}
	first := startupListStart(rows, cursor, column)
	question := rows[:first]
	if caption != "" && len(question) > 0 {
		question = question[1:]
	}
	if !slices.ContainsFunc(question, func(row string) bool {
		return strings.Trim(row, " ─━═▔╌") != ""
	}) || !startupList(rows[first:listEnd], column) {
		return StartupOptions{}, false
	}
	return StartupOptions{First: first, End: listEnd, Cancel: startCancel.MatchString(hints), Caption: caption, cursor: cursor, column: column, footerEnd: end}, true
}

// startupFooter looks for explicit key hints below the selected row. A framed
// dialog can have outer status text closer to the edge than its key hints.
func startupFooter(rows []string, start, column int, framed bool) (first, end int, hints string) {
	end = len(rows)
	for end > 0 && strings.TrimSpace(rows[end-1]) == "" {
		end--
	}
	for first = start; first < end; first++ {
		if choiceIndent(rows[first]) > column || !startHintLead.MatchString(rows[first]) {
			continue
		}
		if last, hints := startupHintBlock(rows[first:end], framed); last > 0 {
			return first, first + last, hints
		}
	}
	return -1, 0, ""
}

// Keep the smallest validated footer that still contains all advertised hints.
// The visible terminal can put its status at the same edge as those hints.
func startupHintBlock(rows []string, framed bool) (int, string) {
	indent := choiceIndent(rows[0])
	var lastHint int
	var matched string
	for end := len(rows); end > 0; end-- {
		hints := Bare(startHintRow.ReplaceAllString(strings.Join(rows[:end], "\n"), "·$1"))
		if startConfirm.MatchString(hints) && (!startEscape.MatchString(hints) || startCancel.MatchString(hints)) {
			lastHint, matched = end, hints
		}
		last := rows[end-1]
		outside := strings.TrimSpace(last) == "" || choiceIndent(last) == 0 || choiceIndent(last) < indent
		if !framed || startHintLead.MatchString(last) || !outside {
			break
		}
	}
	return lastHint, matched
}

func choiceIndent(row string) int {
	return len(row) - len(strings.TrimLeft(row, " "))
}

// A numbered list can advertise its beginning with 1, even if its entries have
// blank rows between them or the heading sits directly above its first entry.
func startupListStart(rows []string, cursor, column int) int {
	selected := rows[cursor][startCursor.FindStringIndex(rows[cursor])[1]:]
	if startNumber.MatchString(selected) {
		for i := cursor; i >= 0; i-- {
			if strings.HasPrefix(unmarkChoice(rows[i], column), strings.Repeat(" ", column)+"1. ") {
				return i
			}
		}
	}
	first := cursor
	for first > 0 && strings.TrimSpace(rows[first-1]) != "" {
		first--
	}
	return first
}

func unmarkChoice(row string, column int) string {
	return startCursor.ReplaceAllString(row, strings.Repeat(" ", column))
}

func plainChoiceRule(row string) bool {
	return strings.Trim(row, "─━═▔╌") == "" && utf8.RuneCountInString(row) >= 20
}

// ReadScreenChoice recognizes a selector. An opening rail with a caption marks a distinct
// dialog whose question and choices can be read apart from the conversation above it.
func ReadScreenChoice(v Screen) (rows []string, options StartupOptions, framed bool, ok bool) {
	return readScreenChoice(v, true)
}

// ReadActiveScreenChoice needs the cursor or its highlight to identify a frameless choice
// during a conversation, where earlier output can also contain printed cursor markers.
func ReadActiveScreenChoice(v Screen) (rows []string, options StartupOptions, framed bool, ok bool) {
	return readScreenChoice(v, false)
}

func readScreenChoice(v Screen, atStart bool) (rows []string, options StartupOptions, framed bool, ok bool) {
	if v.Side != SideNone || v.Scrolled {
		return nil, StartupOptions{}, false, false
	}
	rows = v.PlacedRows()
	start := 0
	plainFrame := false
	for i := len(rows) - 1; i >= 0; i-- {
		plain := plainChoiceRule(rows[i]) && utf8.RuneCountInString(rows[i]) == v.Cols
		if plain || choiceFrame.MatchString(rows[i]) {
			start, framed, plainFrame = i, true, plain
			break
		}
	}
	options, ok = ReadStartupOptions(rows[start:])
	// A rule between a standalone question and its choices is not an opening frame.
	if !ok && plainFrame {
		start, framed, plainFrame = 0, false, false
		options, ok = ReadStartupOptions(rows)
	}
	if !ok || !framed && startupEdgeCut(v, rows) {
		return nil, StartupOptions{}, false, false
	}
	hiddenInDialog := v.CursorHidden && !plainFrame && (atStart || framed)
	if !hiddenInDialog && !choiceCursorShown(v, start+options.cursor, options.column, plainFrame) {
		// A standalone startup prompt can draw a selection marker while leaving its
		// hidden terminal cursor at the footer. A rule above earlier output can
		// have the same shape, so only accept the complete startup screen here.
		if atStart && v.CursorHidden && plainFrame && start == 0 && !startupEdgeCut(v, rows) &&
			Bare(strings.Join(rows[options.footerEnd:], "\n")) == "" {
			options.StartupOnly = true
			rows, options = still(rows, options)
			return rows, options, false, true
		}
		return nil, StartupOptions{}, false, false
	}
	if framed {
		rows, options = still(rows[start:start+options.footerEnd], options)
		return rows, options, true, true
	}
	rows, options = still(rows[start:], options)
	return rows, options, false, true
}

// choiceCursorShown checks for the terminal cursor or inverse styling on the marked option.
func choiceCursorShown(v Screen, row, column int, plainFrame bool) bool {
	if (!v.CursorHidden || plainFrame) && v.CursorY == row && v.CursorX <= column {
		return true
	}
	styled := strings.Split(v.Styled, "\n")
	return row < len(styled) && startHighlight.MatchString(styled[row])
}

// Scrollback can be left by a redraw even when the new frame fits. A screen with scrollback
// and no space below the footer may have lost its beginning. An alternate screen has no useful
// scrollback signal, so require top padding or a visible frame above the question.
func startupEdgeCut(v Screen, rows []string) bool {
	if v.Alternate {
		top := strings.TrimSpace(rows[0])
		return top != "" && strings.Trim(top, "─━═▔") != ""
	}
	if v.History {
		return len(rows) < 2 || strings.TrimSpace(rows[len(rows)-2]) != "" || strings.TrimSpace(rows[len(rows)-1]) != ""
	}
	return false
}

// startupList requires aligned choices and, when numbered, an uninterrupted sequence from 1.
func startupList(rows []string, column int) bool {
	count, numbered, afterBlank := 0, false, false
	for _, row := range rows {
		row = unmarkChoice(row, column)
		text := strings.TrimLeft(row, " ")
		if numbered && strings.TrimSpace(text) == "" {
			afterBlank = true
			continue
		}
		indent := len(row) - len(text)
		hasNumber := startNumber.MatchString(text)
		if afterBlank && (!hasNumber || indent != column) {
			return false
		}
		afterBlank = false
		if count > 0 && indent > column && text != "" {
			continue // a label can continue underneath the option text
		}
		if text == "" || indent != column {
			return false
		}
		if count == 0 {
			numbered = hasNumber
		}
		if numbered && !hasNumber {
			continue // some agents wrap directly beneath the number
		}
		if hasNumber && (!numbered || int(text[0]-'0') != count+1) {
			return false
		}
		count++
	}
	return count >= 2
}
