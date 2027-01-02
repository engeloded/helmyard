package harness

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Screen is what a pane shows at one moment.
type Screen struct {
	// Styled is the visible text with its SGR sequences, one line per row.
	Styled           string
	CursorX, CursorY int
	Cols, Height     int // dimensions at capture, zero for a synthetic view
	// CursorHidden says the application has hidden the terminal cursor.
	CursorHidden bool
	// History says that the pane has scrolled text out of its current view.
	History bool
	// Alternate says the current display has its own screen without normal scrollback.
	Alternate bool
	// Scrolled reports a pane in a tmux mode, where keys do not reach the agent.
	Scrolled bool
	// Side is SideUnsure or SideFocused when there is no text because of a side pane.
	Side SideState
	// Cramped reports that the agent could draw more in the room that Chat can give it.
	Cramped bool
	// Roomy reports that it has all of that room. What it still leaves out is nowhere to be read.
	Roomy bool
}

// ComposerState is what the agent's input box holds.
type ComposerState int

const (
	ComposerMissing ComposerState = iota // no input box: a dialog, a pager, a shell
	ComposerDraft
	ComposerEmpty
	ComposerElsewhere // the keys go to a subagent or a side pane, whom no message is for
)

// Rule starts the line that Claude and Codex both draw under their input box.
const Rule = "─"

// closingRule is the line below a dialog of Claude in a session that has a name: a rule that ends
// with that name, which a narrow screen cuts off, down to no rule before it at all.
var closingRule = regexp.MustCompile(`^─* [^ ].* ─$`)

// AboveClosingRule returns the rows above that line, and all of them when the screen does not end
// with it. Whoever looks for the rule above a dialog from below would take this one for it.
func AboveClosingRule(rows []string) []string {
	for i := len(rows) - 1; i >= 0; i-- {
		if row := strings.TrimRight(rows[i], " "); row != "" {
			if closingRule.MatchString(row) {
				return rows[:i:i]
			}
			break
		}
	}
	return rows
}

// BoxMark begins the first row of an input box.
var BoxMark = regexp.MustCompile(`^[❯›»]`)

// ReadComposer tells whether the main agent's input box, with the cursor in it, is empty.
func ReadComposer(v Screen) ComposerState {
	if v.Side == SideFocused || SubagentShown(v) {
		return ComposerElsewhere
	}
	box, ok := findComposer(v)
	if !ok {
		return ComposerMissing
	}
	// The cursor stands right after the marker and its space unless something was typed,
	// even if that is only spaces or line breaks. Shell mode is a draft, also without a text.
	if box.shell || strings.TrimSpace(box.text) != "" || v.CursorY != box.top || v.CursorX != 2 {
		return ComposerDraft
	}
	return ComposerEmpty
}

// collapsedPaste is what an agent shows in the input box in place of a long paste. Claude
// tells its line breaks, if any, and Codex its length: all there is to compare.
var collapsedPaste = regexp.MustCompile(`^\[Pasted(?:text#\d+(?:\+(\d+)lines?)?|Content(\d+)chars)\]$`)

// ComposerHolds reports that the input box holds that many photos, then the text and nothing
// else.
func ComposerHolds(v Screen, text string, photos int) bool {
	box, ok := findComposer(v)
	if !ok || box.shell {
		return false // a message is never sent from shell mode
	}
	if IsCommand(text) && hasHint(box.text, text) {
		return photos == 0
	}
	shown, ok := WithoutPhotos(Bare(box.text), photos)
	if m := collapsedPaste.FindStringSubmatch(shown); ok && m != nil {
		if m[2] != "" {
			return m[2] == strconv.Itoa(utf8.RuneCountInString(text))
		}
		breaks := strings.Count(text, "\n")
		return m[1] == strconv.Itoa(breaks) || m[1] == "" && breaks == 0
	}
	want := Bare(text)
	if shown == want {
		return ok // all of the text is in sight, and the photos stand before it
	}
	return showsEnd(v, box) && shown != "" && strings.HasSuffix(want, shown)
}

// showsEnd reports that the box may show only the end of its text. Codex does that with one too
// tall for its box, which then takes up much of the pane. A smaller box shows all it holds.
func showsEnd(v Screen, box composerBox) bool {
	return 3*(box.bottom-box.top) >= box.paneRows && v.CursorY == box.bottom-1
}

// boxCutRule is the rule above Claude's input box when that has no room for the first rows of its text.
var boxCutRule = regexp.MustCompile(`^─+ ↑ \d+ more `)

// BoxCut reports that the first rows of the input box the cursor is in are not on the screen: Claude leaves
// them out and says so in the rule above, or, where it does not draw a full screen, has them scroll off at
// the top. What is in sight of the text is not enough to send it, but in a higher window all of it is.
// A dialog can look the same.
func BoxCut(v Screen) bool {
	rows := v.PlacedRows()
	if v.Scrolled || v.CursorY < 0 || v.CursorY >= len(rows) {
		return false
	}
	for y := v.CursorY; y >= 0; y-- {
		row := rows[y]
		switch {
		case strings.HasPrefix(row, Rule):
			return boxCutRule.MatchString(row)
		case strings.TrimSpace(row) == "", strings.HasPrefix(row, "  "), strings.HasPrefix(row, ShellMark), BoxMark.MatchString(row):
		default:
			return false // no text of the box: that is indented
		}
	}
	return slices.ContainsFunc(rows[v.CursorY:], func(row string) bool { return strings.HasPrefix(row, Rule) })
}

// hasHint reports that the box shows the command and then what can follow it. Claude leaves a
// gap before that, which nothing typed after the command would have.
func hasHint(shown, command string) bool {
	for at := range shown {
		if strings.HasPrefix(shown[at:], "  ") && Bare(shown[:at]) == Bare(command) {
			return true
		}
	}
	return false
}

// composerBox is the input box on screen: what was typed into it, its first row, and the
// row of the rule below it.
type composerBox struct {
	text                  string
	top, bottom, paneRows int
	// label is what the rule above it says: the name of the session, or what a subagent does.
	label string
	// shell says that it stands in shell mode.
	shell bool
}

// cursorOnDim is the cursor that Claude draws itself, in inverse colors, on the first letter of its
// suggestion. That letter was not typed either: the rest is dim, after a space at most.
var cursorOnDim = regexp.MustCompile(`\x1b\[7m(.)\x1b\[0(?:;2m|m( ?)\x1b\[2m)`)

// findComposer finds the input box the cursor is in. Claude marks its first row with ❯ and
// Codex with ›, or » at its highest effort; dim text is the agent's own suggestion.
func findComposer(v Screen) (box composerBox, ok bool) {
	all, typed := splitDim(cursorOnDim.ReplaceAllString(v.Styled, "\x1b[2m$1$2"))
	if v.Scrolled || SubagentShown(v) || v.CursorY < 0 || v.CursorY >= len(all) {
		return composerBox{}, false
	}
	top := v.CursorY
	// A draft has no "!" in the first column: its further rows are indented.
	shell := func() bool {
		return strings.HasPrefix(all[top], ShellMark) && top > 0 && strings.HasPrefix(all[top-1], Rule)
	}
	for !BoxMark.MatchString(all[top]) && !shell() {
		if top == 0 || strings.HasPrefix(all[top], Rule) {
			return composerBox{}, false
		}
		top--
	}
	if v.CursorY == top && codexInlineBox(all, top) {
		return composerBox{text: string([]rune(typed[top])[1:]), top: top, bottom: top + 1, paneRows: len(all)}, true
	}
	bottom := top + 1
	for bottom < len(all) && !strings.HasPrefix(all[bottom], Rule) {
		bottom++
	}
	if bottom == len(all) || v.CursorY >= bottom {
		return composerBox{}, false
	}
	text := string([]rune(typed[top])[1:]) + strings.Join(typed[top+1:bottom], "")
	box = composerBox{text: text, top: top, bottom: bottom, paneRows: len(all), shell: shell()}
	if top > 0 && strings.HasPrefix(all[top-1], Rule) {
		box.label = strings.Trim(all[top-1], Rule+" ")
	}
	return box, true
}

// ComposerHasCommand reports that the cursor is immediately after the command
// in the main input box, with no other text there.
func ComposerHasCommand(v Screen, command string) bool {
	_, ok := commandComposer(v, command)
	return ok
}

func commandComposer(v Screen, command string) (composerBox, bool) {
	box, ok := findComposer(v)
	return box, ok && !box.shell && v.Side != SideFocused && v.CursorY == box.top &&
		v.CursorX == 2+len(command) && strings.TrimSpace(box.text) == command
}

// ComposerListsCommand checks the native command picker right beside the input: its highlighted
// entry has to be the command. A matching line in the transcript does not count as a completion.
//
// Claude draws the picker above the input on a full screen, and below it on the normal one. How many
// rows it has depends on the skills and commands that the user has, and on the width: names are cut
// short and descriptions go on in further rows. So all of it is walked through, from the input up or
// down to the highlighted entry.
func ComposerListsCommand(v Screen, command string) bool {
	box, ok := commandComposer(v, command)
	if !ok {
		return false
	}
	rows := v.PlacedRows()
	above := box.top
	if above > 0 && strings.HasPrefix(rows[above-1], Rule) {
		above--
	}
	if strings.HasPrefix(rows[box.top], "❯") {
		picker := commandPicker{rows: rows, selected: rows, marker: "  ❯ ", indent: "    "}
		return picker.highlights(command, above-1, -1) || strings.HasPrefix(rows[box.bottom], Rule) && picker.highlights(command, box.bottom+1, 1)
	}
	// Codex's borderless picker leaves one blank row above the input.
	if above == box.top && above > 0 && strings.TrimSpace(rows[above-1]) == "" {
		above--
	}
	// Only the selected entry is inverse. Transcript lines use the same prompt marker, even when they
	// are close to the input.
	picker := commandPicker{rows: rows, selected: InverseOnly(v.Styled), marker: "› ", indent: "  "}
	return picker.highlights(command, above-1, -1)
}

// commandPicker is how an agent draws its list of commands: marker begins the highlighted entry, which
// is looked for in selected, and indent all other rows.
type commandPicker struct {
	rows, selected []string
	marker, indent string
}

// highlights walks from a row on, a step at a time, to the highlighted entry.
func (p commandPicker) highlights(command string, from, step int) bool {
	for i := from; i >= 0 && i < len(p.rows); i += step {
		if strings.HasPrefix(p.selected[i], p.marker) {
			desc, ok := strings.CutPrefix(p.selected[i], p.marker+command+"  ")
			return ok && strings.TrimSpace(desc) != ""
		}
		// Anything else than another row of the picker ends it.
		if strings.TrimSpace(p.rows[i]) == "" || !strings.HasPrefix(p.rows[i], p.indent) {
			return false
		}
	}
	return false
}

// BoxLabel is what the rule above the input box says. It has to stay the same while a message is
// pasted, or the box is another one.
func BoxLabel(v Screen) string {
	box, _ := findComposer(v)
	return box.label
}

// BoxText is what was typed into the input box, ok false when there is none.
func BoxText(v Screen) (text string, ok bool) {
	box, ok := findComposer(v)
	return box.text, ok
}

var (
	// toSubagent is what Claude shows dim in the empty input box of a subagent.
	toSubagent = regexp.MustCompile(`^❯[ \x{a0}]Message @`)
	// mainNotShown is the main agent in the list under Claude's input box while another is shown.
	mainNotShown = regexp.MustCompile(`^[❯ ] ◯ main\s*$`)
)

// SubagentShown reports that Claude's terminal was left on a subagent. That view has an input box
// too, and Escape there stops the subagent. A pane too low for the list below the box, with a
// draft in it, does not tell: the label of the box has to do then.
func SubagentShown(v Screen) bool {
	all, typed := splitDim(v.Styled)
	for i := len(all) - 1; i > 0; i-- {
		if strings.HasPrefix(all[i], Rule) {
			return slices.ContainsFunc(all[i:], mainNotShown.MatchString) ||
				toSubagent.MatchString(all[i-1]) && !toSubagent.MatchString(typed[i-1])
		}
	}
	return false
}

// terminalEscape matches one escape sequence: a style with its parameters, any other
// control sequence, a hyperlink, or a short one.
var terminalEscape = regexp.MustCompile(`\x1b(?:\[([0-9;:]*)m|\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[ -/]*[0-~])`)

// splitDim returns the rows without their styles, and the same rows with dim text blanked.
func splitDim(styled string) (all, typed []string) {
	all, _, typed = splitStyle(styled, "2", "22")
	return all, typed
}

// InverseOnly returns the rows with all blanked that is not in inverse colors.
func InverseOnly(styled string) []string {
	_, inverse, _ := splitStyle(styled, "7", "27")
	return inverse
}

// splitStyle returns the rows without their styles, those with only the text that has the style,
// and those with only the rest.
func splitStyle(styled, start, stop string) (all, with, without []string) {
	var a, w, o strings.Builder
	on, at := false, 0
	blank := func(text string) string {
		return strings.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, text)
	}
	add := func(text string) {
		a.WriteString(text)
		if on {
			w.WriteString(text)
			o.WriteString(blank(text))
		} else {
			w.WriteString(blank(text))
			o.WriteString(text)
		}
	}
	for _, m := range terminalEscape.FindAllStringSubmatchIndex(styled, -1) {
		add(styled[at:m[0]])
		if m[2] >= 0 {
			on = styleAfter(on, styled[m[2]:m[3]], start, stop)
		}
		at = m[1]
	}
	add(styled[at:])
	return strings.Split(a.String(), "\n"), strings.Split(w.String(), "\n"), strings.Split(o.String(), "\n")
}

// styleAfter applies one style sequence. The 2 in a color such as 38;2;r;g;b is not dim.
func styleAfter(on bool, params, start, stop string) bool {
	codes := strings.Split(params, ";")
	for i := 0; i < len(codes); i++ {
		switch codes[i] {
		case "", "0", stop:
			on = false
		case start:
			on = true
		case "38", "48", "58":
			if i+1 < len(codes) && codes[i+1] == "2" {
				i += 4
			} else {
				i += 2
			}
		}
	}
	return on
}

// photoMark stands for a photo in the text of a message, without its white space.
var photoMark = regexp.MustCompile(`^\[Image#\d+\]`)

// WithoutPhotos cuts off the marks of that many photos, which come first.
func WithoutPhotos(bareText string, photos int) (rest string, ok bool) {
	for range photos {
		mark := photoMark.FindString(bareText)
		if mark == "" {
			return bareText, false
		}
		bareText = bareText[len(mark):]
	}
	return bareText, true
}

// commandPattern is a command as an agent reads it, unlike a path such as /home/me.
var commandPattern = regexp.MustCompile(`^/[A-Za-z_][\w:-]*(?:\s|$)`)

// IsCommand reports that an agent takes the text for one of its commands.
func IsCommand(text string) bool { return commandPattern.MatchString(text) }

// PlacedRows are the lines a screen shows, without their styles, each in its row: the cursor and the
// message box are found by these.
func (v Screen) PlacedRows() []string {
	all, _ := splitDim(v.Styled)
	return all
}

// Rows are what a screen says, without its styles and without a running timer.
func (v Screen) Rows() []string {
	all, _ := splitDim(v.Styled)
	still, _ := withoutTimers(all)
	return still
}

// Bare is the text without white space, which agents and terminals change.
func Bare(s string) string { return strings.Join(strings.Fields(s), "") }

// Held is what holds an agent, as its screen shows it.
type Held int

const (
	// HeldUnknown is a screen that nobody could read. It says nothing about a dialog.
	HeldUnknown Held = iota
	// HeldTaken has something in place of the agent's message box, such as a dialog.
	HeldTaken
	// HeldMessageBox shows the message box, so no dialog holds the agent.
	HeldMessageBox
)
