package harness

import (
	"regexp"
	"slices"
	"strings"
)

// HeldMessageTitle is the first line of the dialog in which Claude shows a message from another
// Claude session that it holds back: it has not read it. No hook tells of the dialog.
const HeldMessageTitle = "Held message from another session"

// heldDecline begins its first choice, for when the title is out of sight.
const heldDecline = "Deny — drop it"

// ruleAcross is the rule above a dialog. The words of the other session stand between dashed ones.
var ruleAcross = regexp.MustCompile(`^─{20}`)

// ShowsHeldMessage reports that Claude shows that dialog in the place of its input box.
func ShowsHeldMessage(v Screen) bool {
	if _, box := findComposer(v); box || v.Scrolled {
		return false
	}
	rows := AboveClosingRule(v.Rows())
	for i := len(rows) - 1; i >= 0; i-- {
		if ruleAcross.MatchString(rows[i]) {
			rows = rows[i+1:] // above it is the conversation, which can say anything
			break
		}
	}
	return slices.ContainsFunc(rows, func(row string) bool {
		row = strings.TrimSpace(row)
		return row == HeldMessageTitle || strings.HasPrefix(strings.TrimPrefix(row, "❯ "), heldDecline)
	})
}
