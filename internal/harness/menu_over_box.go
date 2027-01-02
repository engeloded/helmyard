package harness

import "strings"

// WithoutIdleBox cuts off Claude's message box, and what is below it, where a menu stands above it and
// has the cursor. That is how Claude draws a menu on the normal screen while it works; anywhere else the
// menu takes the place of the box. The box takes no keys then, and must not pass for one that does.
func WithoutIdleBox(v Screen) Screen {
	rows := v.PlacedRows()
	if v.Scrolled || v.CursorY < 0 || v.CursorY >= len(rows) {
		return v
	}
	isRule := func(row string) bool { return strings.HasPrefix(row, Rule) }
	above, box := v.CursorY, v.CursorY
	for above >= 0 && !isRule(rows[above]) {
		above--
	}
	for box < len(rows) && !isRule(rows[box]) {
		box++
	}
	// Two rules with the cursor between them are the message box itself, unless another one follows.
	if above < 0 || above == v.CursorY || box+1 >= len(rows) || !strings.HasPrefix(rows[box+1], "❯") ||
		!menuSays(rows[above+1:box], "esc to cancel") {
		return v
	}
	v.Styled = strings.Join(strings.Split(v.Styled, "\n")[:box], "\n")
	return v
}
