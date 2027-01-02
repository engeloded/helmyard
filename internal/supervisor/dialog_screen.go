package supervisor

import (
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// Hold is what an agent's screen has in place of the message box.
type Hold string

const (
	// HoldNone is the message box, or a screen that does not tell.
	HoldNone Hold = ""
	// HoldRequest is something that the agent asks.
	HoldRequest Hold = "request"
	// HoldMessage is a message of another session, which the agent has not read.
	HoldMessage Hold = "message"
	// HoldPlan is a plan that the agent wants approved. The rest of it can be out of sight.
	HoldPlan Hold = "plan"
	// HoldMenu is a menu that the user opened, such as /model.
	HoldMenu Hold = "menu"
	// HoldPage is anything else in place of the message box. Chat can show it, walk through it with
	// the arrows and close it.
	HoldPage Hold = "page"
	// HoldUnknown is any of them: not every agent tells.
	HoldUnknown Hold = "unknown"
	// HoldLow is a window too low for the message box: nobody can tell what is there.
	HoldLow Hold = "low"
)

var (
	// boxCutAbove is the rule above a message box that has no room for all of its text.
	boxCutAbove = regexp.MustCompile(`^─+ ↑ \d+ more ─`)
	// acrossRow is a rule across the screen. A notice of Claude over it can leave only its end.
	// edgeRow is what the agent said or did. An arrow there
	// belongs to a menu of Codex that goes on out of sight.
	acrossRow = regexp.MustCompile(`^[─━═▔]{20}|▔$`)
	edgeRow   = regexp.MustCompile(`^[^\s╌❯›»↑↓]`)
	// wordsRule is above and below the words of another session. Those are indented.
	wordsRule = regexp.MustCompile(`^╌{20}`)
	// planAsked is what Claude and Codex ask below a plan.
	planAsked = regexp.MustCompile(`^\s*(?:Would you like to proceed\?|Implement this plan\?)\s*$`)
	namesEsc  = regexp.MustCompile(`(?i)\besc\b`)
	// chosenRow has the cursor on a numbered line.
	chosenRow = regexp.MustCompile(`^\s*[❯›]\s*[1-9]\. `)
)

const (
	denyMessage = "Deny — drop it"
	// endRows is where a dialog says how to leave it, which takes more rows on a narrow screen.
	endRows = 4
)

// dialogIn returns the rows of the screen when a dialog has the place of the main agent's
// message box, and names why not otherwise. A dialog is known by how it is left or chosen in:
// what has neither, such as the transcript view, an editor or a box that is cut off, is none.
func dialogIn(shown harness.Screen) ([]string, store.MessageRefusal) {
	if no := elsewhere(shown); no != "" {
		return nil, no
	}
	rows := shown.Rows()
	if shown.Scrolled || boxShown(shown) || !asksThere(dialogPart(rows)) {
		return nil, store.RefusedQuestion
	}
	return rows, ""
}

// pageIn returns the rows of a screen that has neither the message box nor a dialog, such as an
// editor, nil for any other.
func pageIn(shown harness.Screen) []string {
	if elsewhere(shown) != "" || shown.Side == harness.SideUnsure || shown.Scrolled || boxShown(shown) {
		return nil
	}
	rows := shown.Rows()
	if asksThere(dialogPart(rows)) || harness.Bare(strings.Join(rows, "\n")) == "" {
		return nil
	}
	return rows
}

// dialogPart returns the rows of the dialog: below the last rule across the screen, or below the
// last thing that the agent said or did.
func dialogPart(rows []string) []string {
	rows = harness.AboveClosingRule(rows)
	for _, above := range []*regexp.Regexp{acrossRow, edgeRow} {
		for i := len(rows) - 1; i >= 0; i-- {
			if above.MatchString(rows[i]) {
				return rows[i+1:]
			}
		}
	}
	return rows
}

func asksThere(part []string) bool {
	end := len(part)
	for end > 0 && harness.Bare(part[end-1]) == "" {
		end--
	}
	return slices.ContainsFunc(part, chosenRow.MatchString) || slices.ContainsFunc(part[max(0, end-endRows):end], namesEsc.MatchString)
}

// boxShown reports that the main agent's message box is on the screen.
func boxShown(shown harness.Screen) bool {
	rows := shown.Rows()
	return harness.ReadComposer(shown) != harness.ComposerMissing || boxInSight(rows)
}

// boxInSight reports that the message box is there, also where the cursor is not in its first
// row: while the user goes through Claude's list of agents below it, types a shell command, or
// has written more than there is room for.
func boxInSight(rows []string) bool {
	below := lastRule(rows, len(rows))
	above := lastRule(rows, below)
	if below >= 0 && boxCutAbove.MatchString(rows[below]) || above >= 0 && boxCutAbove.MatchString(rows[above]) {
		return true
	}
	if above < 0 || above+1 == below {
		return false
	}
	first := harness.BoxMark.ReplaceAllString(rows[above+1], "❯")
	return strings.HasPrefix(first, harness.ShellMark) || strings.HasPrefix(first, "❯") && !numberedRow.MatchString(first)
}

// lastRule finds the last rule before that row, -1 for none.
func lastRule(rows []string, before int) int {
	for i := before - 1; i >= 0; i-- {
		if strings.HasPrefix(rows[i], harness.Rule) {
			return i
		}
	}
	return -1
}

// holdOf tells what a dialog is, by the dialog itself or by what the agent says about it. Of an
// agent that says nothing it is a menu only when a command from Chat opened the very one, see
// openedMenus.
func (s *Supervisor) holdOf(id string, rows []string, talks []conversation) (Hold, error) {
	hold, err := toldHold(rows, talks)
	if err != nil || hold != HoldUnknown {
		return hold, err
	}
	over, err := turnsOver(talks)
	switch {
	case err != nil:
	case !over:
		s.menus.close(id)
	case s.menus.is(id, writtenSoFar(talks), rows):
		return HoldMenu, nil
	}
	return hold, err
}

func toldHold(rows []string, talks []conversation) (Hold, error) {
	part := dialogPart(rows)
	// First, since what another session wrote can look like anything.
	if isHeldMessage(part) {
		return HoldMessage, nil
	}
	if slices.ContainsFunc(part, planAsked.MatchString) {
		return HoldPlan, nil
	}
	for _, talk := range talks {
		p, err := talk.process()
		if err != nil {
			return HoldUnknown, err
		}
		switch p.Wait() {
		case harness.ClaudeWaitMenu:
			return HoldMenu, nil
		case harness.ClaudeWaitRequest:
			return HoldRequest, nil
		}
	}
	return HoldUnknown, nil
}

func isTitleOfHeld(row string) bool { return strings.TrimSpace(row) == harness.ClaudeHeldMessage }

// isHeldMessage knows the dialog also when its beginning is out of sight.
func isHeldMessage(part []string) bool {
	unmarked, _ := cursorRow(part)
	return slices.ContainsFunc(unmarked, func(row string) bool {
		return isTitleOfHeld(row) || strings.HasPrefix(strings.TrimSpace(row), denyMessage)
	})
}

// heldChoices returns the rows below the words of another session, where the choices are. There
// are none unless those words are in sight from the title to the last rule: what stands between
// them can look like a choice. The agent itself may have shortened them.
func heldChoices(rows []string) []string {
	part := dialogPart(rows)
	title := slices.IndexFunc(part, func(row string) bool { return harness.Bare(row) != "" })
	first := slices.IndexFunc(part, wordsRule.MatchString)
	last := len(part) - 1
	for last >= 0 && !wordsRule.MatchString(part[last]) {
		last--
	}
	if len(part) == len(rows) || title < 0 || !isTitleOfHeld(part[title]) || last == first {
		return nil
	}
	return part[last+1:]
}
