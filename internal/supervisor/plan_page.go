package supervisor

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/harness"
)

// planPage is the dialog that asks for the approval of a plan, as far as it is on the screen. A
// long plan is there only in part, while its choices always are.
type planPage struct {
	// shown are the rows of the plan that are in sight.
	shown []string
	// file is the end of the name of the plan's own file, "" when the screen does not name one.
	file string
	// codex says that it is Codex's, and cut that the start of the plan is out of sight there.
	codex, cut bool
	choices    []planChoice
	// clipped says that the screen has no room for all of the choices.
	clipped bool
	// cursor is the choice that has it, from 1.
	cursor int
	// own is the choice with a line for the user's words, 0 without one, and draft what it holds.
	own   int
	draft string
	// part is all of the dialog that is on the screen.
	part []string
}

type planChoice struct{ label, detail string }

const (
	// ownPlanWords is what the line for the user's own words shows before there are any.
	ownPlanWords = "Tell Claude what to change"
	ownPlanHint  = "shift+tab to approve with this feedback"

	claudePlanAsks = "Would you like to proceed?"
	codexPlanAsks  = "Implement this plan?"
)

var (
	planChoiceRow = regexp.MustCompile(`^ *([❯›↑↓])? *([1-9])\. (.*)$`)
	planFileName  = regexp.MustCompile(`([^\s/…]+\.md)(?:\s|$)`)
	twoColumns    = regexp.MustCompile(` {2,}`)
	codexWorked   = regexp.MustCompile(`^\s*Worked for `)
	// planTop is above Claude's dialog on the normal screen, where the alternate one has blocks.
	planTop = regexp.MustCompile(`^─{20,}$`)

	planMore        = regexp.MustCompile(`^\s*[↑↓] \d+ more lines?\s*$`)
	codexPlanStarts = regexp.MustCompile(`^• Proposed Plan\s*$`)
)

// readPlanPage reads the dialog of either agent. It reports false for any other screen. In a window
// of few rows Claude leaves out choices, which clipped tells; without all of Codex's it is no dialog.
func readPlanPage(v harness.Screen) (planPage, bool) {
	// Without the line with a session's name: below the dialog there is nothing else.
	rows := harness.AboveClosingRule(v.Rows())
	for i := len(rows) - 1; i >= 0; i-- {
		read := claudePlanPage
		switch strings.TrimSpace(rows[i]) {
		case claudePlanAsks:
		case codexPlanAsks:
			read = codexPlanPage
		default:
			continue
		}
		p, ok := read(rows[:i], rows[i+1:])
		p.part = dialogPart(rows)
		return p, ok
	}
	return planPage{}, false
}

func claudePlanPage(above, below []string) (planPage, bool) {
	p, footer, ok := readPlanChoices(below)
	if !ok {
		return planPage{}, false
	}
	for i, c := range p.choices {
		if words, isOwn := strings.CutSuffix(c.label, ownPlanHint); isOwn {
			p.own, p.draft = i+1, strings.TrimSpace(words)
			p.choices[i].label = ownPlanWords
		}
	}
	if p.draft == ownPlanWords {
		p.draft = ""
	}
	// The cursor can stand where the arrow would. The line for the user's words is always the last.
	p.clipped = p.clipped || p.own == 0
	// A rule below it is one of the message box: then the dialog is gone.
	if slices.ContainsFunc(footer, func(row string) bool { return strings.HasPrefix(row, harness.Rule) }) {
		return planPage{}, false
	}
	if !strings.HasPrefix(plain(strings.Join(footer, "")), "ctrl+gtoedit") {
		return planPage{}, false
	}
	for _, row := range footer {
		if m := planFileName.FindStringSubmatch(row); m != nil {
			p.file = m[1]
		}
	}
	rule := len(above) - 1
	for rule >= 0 && !strings.HasPrefix(strings.TrimSpace(above[rule]), harness.Rule) {
		if plain(above[rule]) != "" {
			return planPage{}, false
		}
		rule--
	}
	if rule < 0 {
		return planPage{}, false
	}
	for i := rule - 1; i >= 0; i-- {
		switch text := strings.TrimSpace(strings.TrimRight(above[i], " ↑↓")); {
		case strings.HasPrefix(text, "▔") || planTop.MatchString(text):
			return p, true
		// Both scroll away with the plan.
		case text != "Ready to code?" && text != "Here is Claude's plan:":
			p.shown = append(p.shown, text)
		}
	}
	// On the normal screen the beginning of a long plan is in the scrollback. shows asks for the file
	// that the footer names and for each word in sight, so the dialog is still known by those. With
	// no top, nothing may follow the footer: that would be a dialog that is gone.
	return p, p.file != "" && strings.HasSuffix(plain(strings.Join(footer, "")), "esctocancel")
}

func codexPlanPage(above, below []string) (planPage, bool) {
	p, footer, ok := readPlanChoices(below)
	if !ok || p.clipped || len(p.choices) == 1 || plain(strings.Join(footer, "")) != "enterselect·escback" {
		return planPage{}, false
	}
	for i, c := range p.choices {
		if at := twoColumns.FindStringIndex(c.label); at != nil {
			p.choices[i] = planChoice{c.label[:at[0]], c.label[at[1]:]}
		}
	}
	end := len(above)
	for end > 0 && (plain(above[end-1]) == "" || codexWorked.MatchString(above[end-1])) {
		end--
	}
	// The user's message can stand above, or stay at the top while the plan moves by below it.
	start := end
	for start > 0 && !codexPlanStarts.MatchString(above[start-1]) && !strings.HasPrefix(above[start-1], "›") {
		start--
	}
	p.codex, p.shown = true, above[start:end]
	p.cut = start == 0 || !codexPlanStarts.MatchString(above[start-1])
	return p, true
}

// readPlanChoices reads the numbered lines, each with the rows it takes, and returns what is
// below them. An arrow in place of the cursor says that there are more of them that way.
func readPlanChoices(rows []string) (p planPage, below []string, ok bool) {
	// Claude can count what it could not draw of the plan, where the empty row below the choices is.
	rows = slices.Clone(rows)
	for i, row := range rows {
		if planMore.MatchString(row) {
			rows[i] = ""
		}
	}
	list, below := untilBlank(rows)
	for _, row := range list {
		m := planChoiceRow.FindStringSubmatch(row)
		switch {
		case m != nil && (m[2] == strconv.Itoa(len(p.choices)+1) || len(p.choices) == 0 && m[1] == "↑"):
			p.choices = append(p.choices, planChoice{label: strings.TrimSpace(m[3])})
			switch m[1] {
			case "":
			case "↑", "↓":
				p.clipped = true
			default:
				p.cursor = len(p.choices)
			}
		case len(p.choices) == 0:
			return planPage{}, nil, false
		default:
			p.choices[len(p.choices)-1].label += " " + strings.TrimSpace(row)
		}
	}
	return p, below, p.cursor > 0
}

// shows reports that the dialog is about the plan with this text and file. Claude's names the file,
// and each word in sight has to be the plan's; Codex's has the end of the plan right above it.
func (p planPage) shows(text, file string) bool {
	if p.codex {
		return endsAs(text, p.shown, p.cut)
	}
	if p.file == "" || !strings.HasSuffix(filepath.Base(file), p.file) {
		return false
	}
	return p.wordsAreIn(text)
}

// wordsAreIn reports that each word of the plan in sight is in the text.
func (p planPage) wordsAreIn(text string) bool {
	known := letters(text)
	for _, word := range strings.Fields(strings.Join(p.shown, " ")) {
		word = letters(word)
		// A shorter one is a mark, or the number of a line, which can be drawn as a letter.
		if len([]rune(word)) >= 3 && !strings.Contains(known, word) {
			return false
		}
	}
	return true
}

// letters are the letters and digits of a text.
func letters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}
