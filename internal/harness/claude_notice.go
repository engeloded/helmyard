package harness

import (
	"regexp"
	"slices"
	"strings"
)

// claudeNotice is what Claude says beside its message box about a choice for this session only.
type claudeNotice struct {
	Setup
	// noEffort says that the notice has no place for the effort, or was cut off before it.
	noEffort bool
}

var (
	// claudeNoticeStart begins that notice. The first wording answers the command, and the second the key
	// that opens the menu over a text in the box. What else is in the row stands well apart.
	claudeNoticeStart = regexp.MustCompile(`(?:^|\s{2})((?:Set model to|Model set to) .*)$`)
	// claudeNoticeLine is the second wording as a line of the conversation, when nothing ran.
	claudeNoticeLine = regexp.MustCompile(`^\S (Model set to .*)$`)
	// A narrow screen cuts the end off. A choice that is saved for all sessions goes on with "and".
	claudeNoticeCut = regexp.MustCompile("^Set model to `?(.+?)`?(?: \\(default\\)`?)? f(?:or?(?: .*)?)?…$")
	claudeNoticeKey = regexp.MustCompile(`^Model set to .+? \((\S+)\) f(?:or this session only$|(?:or?(?: .*)?)?…$)`)
)

// claudeNoticeRows is how far from the box a notice can be.
const claudeNoticeRows = 10

// claudeModelNotice reads that notice. While Claude works it does not write a command and its answer
// into the conversation: the notice stands right above the box on a full screen, and below it on the
// normal one. After the key it is the last line of the conversation when nothing runs.
func claudeModelNotice(rows []string) claudeNotice {
	top := -1
	for i, row := range slices.Backward(rows) {
		if strings.HasPrefix(row, "────") && i+1 < len(rows) && strings.HasPrefix(rows[i+1], "❯") {
			top = i
			break
		}
	}
	if top < 0 {
		return claudeNotice{}
	}
	apart := false
	for i := top - 1; i >= max(0, top-claudeNoticeRows); i-- {
		if m := claudeNoticeLine.FindStringSubmatch(rows[i]); m != nil {
			return claudeNoticeOf(m[1], rows[i+1:top])
		}
		if strings.TrimSpace(rows[i]) == "" {
			apart = true // from here on an indented line is one of the conversation
			continue
		}
		if !strings.HasPrefix(rows[i], "  ") {
			break
		}
		if m := claudeNoticeStart.FindStringSubmatch(rows[i]); m != nil && !apart {
			return claudeNoticeOf(m[1], rows[i+1:top])
		}
	}
	bottom := top + 1
	for bottom < len(rows) && !strings.HasPrefix(rows[bottom], "────") {
		bottom++
	}
	for i := bottom + 1; i < min(len(rows), bottom+1+claudeNoticeRows); i++ {
		if m := claudeNoticeStart.FindStringSubmatch(rows[i]); m != nil {
			return claudeNoticeOf(m[1], nil)
		}
	}
	return claudeNotice{}
}

// claudeNoticeOf reads a notice that may go on in further rows. It is empty for a choice that is not
// for this session only, and for one whose model was cut off.
func claudeNoticeOf(text string, more []string) claudeNotice {
	for _, row := range more {
		if strings.TrimSpace(row) == "" {
			break
		}
		text += " " + row
	}
	text = strings.Join(strings.Fields(text), " ")
	if m := claudeNoticeKey.FindStringSubmatch(text); m != nil {
		return claudeNotice{Setup: claudeNamed(m[1]), noEffort: true}
	}
	if m := claudeNoticeCut.FindStringSubmatch(text); m != nil {
		return claudeNotice{Setup: claudeNamed(m[1]), noEffort: true}
	}
	if strings.Contains(text, " for this session only") {
		return claudeNotice{Setup: ClaudeCommandSetup(text)}
	}
	return claudeNotice{}
}
