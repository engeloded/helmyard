package harness

import (
	"regexp"
	"slices"
	"strings"
)

const StartupChoiceKind = "choice"

var (
	choiceFrame    = regexp.MustCompile(`^(?:▔+ (.+)| (.+…)) ▔+ *$`)
	startConfirm   = regexp.MustCompile(`(?i)(?:^|[·•|])(?:press)?enter(?:to)?(?:confirm|continue|select|choose|accept)(?:$|[·•|])`)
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
	cursor, column int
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
	blank := func(row string) bool { return strings.TrimSpace(row) == "" }
	end := len(rows)
	for end > 0 && blank(rows[end-1]) {
		end--
	}
	footer := end - 1
	for footer >= 0 && !blank(rows[footer]) {
		footer--
	}
	hints := Bare(startHintRow.ReplaceAllString(strings.Join(rows[footer+1:end], "\n"), "·$1"))
	// At small widths a status caption can be shortened while the full question and
	// its choices still fit. Its visible text stays attached to every answer.
	content := rows[:end]
	if caption != "" {
		content = content[1:]
	}
	if footer < 0 || !startConfirm.MatchString(hints) || slices.ContainsFunc(content, startClipped.MatchString) {
		return StartupOptions{}, false
	}
	first := footer
	for first > 0 && !blank(rows[first-1]) {
		first--
	}
	question := rows[:first]
	if caption != "" {
		question = question[min(1, len(question)):]
	}
	if !slices.ContainsFunc(question, func(row string) bool { return !blank(row) && strings.Trim(row, " ─━═▔") != "" }) {
		return StartupOptions{}, false
	}
	cursor := slices.IndexFunc(rows[:end], startCursor.MatchString)
	if cursor < first || cursor >= footer || slices.ContainsFunc(rows[cursor+1:end], startCursor.MatchString) {
		return StartupOptions{}, false
	}
	column := startCursor.FindStringIndex(rows[cursor])[1] - (len("❯") - 1)
	if !startupList(rows[first:footer], column) {
		return StartupOptions{}, false
	}
	return StartupOptions{First: first, End: footer, Cancel: startCancel.MatchString(hints), Caption: caption, cursor: cursor, column: column}, true
}

// ReadScreenChoice recognizes a selector. An opening rail with a caption marks a distinct
// dialog whose question and choices can be read apart from the conversation above it.
func ReadScreenChoice(v Screen) (rows []string, options StartupOptions, framed bool, ok bool) {
	return readScreenChoice(v, true)
}

// ReadActiveScreenChoice needs the cursor or its highlight to identify a frameless choice
// during a conversation, where earlier output can also contain printed cursor markers.
func ReadActiveScreenChoice(v Screen) (rows []string, options StartupOptions, ok bool) {
	rows, options, _, ok = readScreenChoice(v, false)
	return rows, options, ok
}

func readScreenChoice(v Screen, atStart bool) (rows []string, options StartupOptions, framed bool, ok bool) {
	if v.Side != SideNone || v.Scrolled {
		return nil, StartupOptions{}, false, false
	}
	rows = v.Rows()
	start := 0
	for i := len(rows) - 1; i >= 0; i-- {
		if choiceFrame.MatchString(rows[i]) {
			start, framed = i, true
			break
		}
	}
	options, ok = ReadStartupOptions(rows[start:])
	if !ok || !framed && startupEdgeCut(v, rows) {
		return nil, StartupOptions{}, false, false
	}
	cursor := start + options.cursor
	hiddenInDialog := v.CursorHidden && (atStart || framed)
	cursorOnOption := !v.CursorHidden && v.CursorY == cursor && v.CursorX <= options.column
	if !hiddenInDialog && !cursorOnOption {
		styled := strings.Split(v.Styled, "\n")
		if cursor >= len(styled) || !startHighlight.MatchString(styled[cursor]) {
			return nil, StartupOptions{}, false, false
		}
	}
	return rows[start:], options, framed, true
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
	count, numbered := 0, false
	for _, row := range rows {
		row = startCursor.ReplaceAllString(row, strings.Repeat(" ", column))
		text := strings.TrimLeft(row, " ")
		indent := len(row) - len(text)
		if count > 0 && indent > column && text != "" {
			continue // a label can continue underneath the option text
		}
		if text == "" || indent != column {
			return false
		}
		hasNumber := startNumber.MatchString(text)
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
