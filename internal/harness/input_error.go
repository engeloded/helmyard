package harness

import (
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// NewInputError reads a new error above the same input box. The send path already knows
// whether it submitted the message. The screen is only used to explain what happened.
func NewInputError(kind store.Harness, before, after Screen) string {
	if before.Cols != after.Cols || before.Height != after.Height || before.Side != after.Side || BoxLabel(before) != BoxLabel(after) {
		return ""
	}
	was, now := inputErrors(kind, before), inputErrors(kind, after)
	if was == nil || len(now) == 0 {
		return ""
	}
	last := now[len(now)-1]
	if errorCopies(now, last) <= errorCopies(was, last) {
		return ""
	}
	return last
}

// HasInputError reports whether the output shows an error, without attributing it to this send.
func HasInputError(kind store.Harness, shown Screen) bool {
	return len(inputErrors(kind, shown)) != 0
}

func errorCopies(rows []string, detail string) int {
	count := 0
	for _, row := range rows {
		if row == detail {
			count++
		}
	}
	return count
}

// inputErrors reads error rows from each agent's presentation, without matching particular
// errors. A missing composer means there is no reliable boundary between output and input.
func inputErrors(kind store.Harness, shown Screen) []string {
	box, ok := findComposer(shown)
	if !ok || box.shell || shown.Side != SideNone {
		return nil
	}
	rows, _ := splitDim(shown.Styled)
	errors := []string{}
	for _, row := range rows[:box.top] {
		line := strings.TrimSpace(PlainText(row))
		switch kind {
		case store.HarnessCodex:
			if detail, ok := strings.CutPrefix(line, "■ "); ok {
				errors = append(errors, detail)
			}
		case store.HarnessClaude:
			if detail, ok := strings.CutPrefix(line, "⎿"); ok && strings.HasPrefix(strings.TrimSpace(detail), "Error:") {
				errors = append(errors, strings.TrimSpace(detail))
			}
		}
	}
	return errors
}
