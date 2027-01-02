package harness

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/store"
)

// Model is one that an agent offers.
type Model struct {
	// ID is what the agent's program calls it.
	ID string `json:"id"`
	// Name and Description are those of the agent's own menu.
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Runs is the readable name of the model that answers then, as in Setup.
	Runs string `json:"runs"`
	// Resolved is what the provider calls that model, where the program tells.
	Resolved string `json:"-"`
	// Window is as in Setup.
	Window Window `json:"-"`
	// Efforts are those it can have, the least first.
	Efforts []string `json:"efforts,omitempty"`
	// Unlisted says that the agent's gateway does not serve it. It is not offered, but settings that
	// name it still have to be understood.
	Unlisted bool `json:"-"`
	// Restart says that the menu of a running agent does not have it, so that the agent has to be
	// started again to run with it.
	Restart bool `json:"restart,omitempty"`
}

// Window says which size of context a model has that comes with two. It is empty when that is not
// known.
type Window string

const (
	WindowUsual  Window = "usual"
	WindowLarger Window = "larger"
)

// Setup is what an agent runs with. What is not known is empty.
type Setup struct {
	// Model is its readable name.
	Model string `json:"model,omitempty"`
	// ModelID is what the provider calls it, where the agent tells.
	ModelID string `json:"model_id,omitempty"`
	// Window is only what the agent said or was told: its model id leaves it out.
	Window Window `json:"window,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Mode is in plain words what the agent may do without asking.
	Mode string `json:"mode,omitempty"`
	// Permissions is Mode without the plan that Codex can make within any, "" for another agent.
	Permissions string `json:"-"`
}

// SetupShown is what an agent's screen tells of its setup.
type SetupShown struct {
	Now Setup `json:"now"`
	// Began is what the agent said when it started, or to a command since then.
	Began Setup `json:"began"`
	// Fresh says that a new conversation has nothing in it yet, not even a file.
	Fresh bool `json:"fresh,omitempty"`
}

// ContextLimit is how many tokens a conversation can have before the agent sums it up or, when it
// does not do that by itself, at all.
type ContextLimit struct {
	Limit    int64 `json:"limit"`
	Compacts bool  `json:"compacts"`
	// HasLarger says that a session with the same model id can have a larger window too.
	HasLarger bool `json:"has_larger,omitempty"`
}

// ModelChoice is what a person wants the session to run with.
type ModelChoice struct {
	Model Model
	// Effort is "" for the one that the agent's menu proposes.
	Effort string
	// Confirmed says that the person answered yes to what the agent asks before the choice.
	Confirmed bool
}

// ModelQuestion is what an agent asks before it takes a choice, in its own words.
type ModelQuestion struct {
	Title string `json:"title"`
	// Text are the paragraphs below the title.
	Text []string `json:"text"`
}

// Models is how an agent's program tells its models and changes the one of a session. It is zero
// for a program without any.
type Models struct {
	// List asks for them.
	List func() *Query[[]Model]
	// Limit asks how long a conversation with a model can be, nil when the conversation tells.
	// The answer stays the same for a build of the program and these settings.
	Limit func(modelID string) *Query[ContextLimit]
	// InWindow is the id to ask Limit for when the session has that window.
	InWindow func(modelID string, window Window) string
	// Launched is what the arguments of the agent's program say about the conversation that it
	// began with, and nothing about any other.
	Launched func(argv []string, conversation string) Setup
	// LimitSettings are the settings that Limit depends on, for a session in the directory.
	LimitSettings func(dir string, env func(string) string) string
	// NextKey is the key that leads through the agent's menu to the choice, for this session only.
	// It looks at the rows of the screen, and is "" when they do not prove what a key would do.
	// chooses says that this key makes the choice.
	NextKey func(rows []string, want ModelChoice) (key string, chooses bool)
	// Asked is what the agent asks about a choice before it takes it, nil when the screen does not
	// have that question. It is nil itself for an agent that never asks. NextKey answers it with yes,
	// which only a person may decide.
	Asked func(rows []string) *ModelQuestion
	// MenuShown reports that the menu, or what it asks after a choice, is on the screen.
	MenuShown func(rows []string) bool
	// MenuEffort is the effort that a choice of the model at the cursor takes along, "" when the menu
	// does not tell. It is nil for an agent whose screen tells the effort after the choice.
	MenuEffort func(rows []string, model Model) string
	// Chosen reports that the agent confirms the session-only choice. The
	// screen from before the menu opened distinguishes earlier confirmations.
	Chosen func(before, rows []string, want ModelChoice) bool
	// Key opens the menu without typing anything: a text in the message box stays as it is, and the
	// conversation gets no note of a menu that is only looked at. It is "" when the user gave the key
	// another use, and nil for an agent without one.
	Key func(configDir string) string
	// MenuHas reports that the menu marks the choice as the one that counts. It is nil for an agent
	// without Key.
	MenuHas func(rows []string, want ModelChoice) bool
	// Shown is what the screen tells while the message box is there.
	Shown func(rows []string) SetupShown
}

// ModelsOf is how the agent's program tells and changes its model.
func ModelsOf(h store.Harness) Models {
	switch h {
	case store.HarnessClaude:
		return claudeModels()
	case store.HarnessCodex:
		return codexModels()
	default:
		return Models{}
	}
}

// ModelMenuCommand opens the menu of every agent that has one.
const ModelMenuCommand = "/model"

// upperNames are parts of a model's name that are short for something.
var upperNames = []string{"gpt"}

var modelIDExtra = regexp.MustCompile(`(?:-\d{8})?(?:\[[^\]]*\]| \(1M context\))?$`)

// ModelName is the readable name of a model, made from its id.
func ModelName(id string) string {
	id = modelIDExtra.ReplaceAllString(strings.TrimSpace(id), "")
	id = strings.TrimPrefix(id, "claude-")
	var name strings.Builder
	last := ""
	for part := range strings.FieldsFuncSeq(id, func(r rune) bool { return r == '-' || r == ' ' }) {
		switch {
		case last == "":
		case isNumber(last) && isNumber(part):
			name.WriteByte('.')
		case strings.EqualFold(last, "gpt"):
			name.WriteByte('-')
		default:
			name.WriteByte(' ')
		}
		if slices.Contains(upperNames, strings.ToLower(part)) {
			part = strings.ToUpper(part)
		}
		first := []rune(part)
		name.WriteString(string(unicode.ToUpper(first[0])) + string(first[1:]))
		last = part
	}
	return name.String()
}

func isNumber(s string) bool { return strings.Trim(s, "0123456789") == "" }

// menuRow is a line of a menu, with what stands beside it.
type menuRow struct {
	label, note string
	cursor      bool
	// checked says that the menu marks it as the one that counts.
	checked bool
}

var (
	menuLine = regexp.MustCompile(`^(\s*[❯›]?\s*(?:\d+\.|[▸▾])\s+)(\S.*)$`)
	menuGap  = regexp.MustCompile(`\s{2,}`)
	menuMark = regexp.MustCompile(`\s+(?:✔|\(current\))`)
	// menuChecked is that mark where the label beside it goes on in the next row.
	menuChecked = regexp.MustCompile(`^✔\s+`)
)

// menuRows reads the numbered lines of a menu. A narrow screen breaks the label and the text
// beside it into rows of their own columns.
func menuRows(rows []string) []menuRow {
	var out []menuRow
	column := 0
	for _, row := range rows {
		if m := menuLine.FindStringSubmatch(row); m != nil {
			column = len([]rune(m[1]))
			label, note := splitMenuRow(m[2])
			out = append(out, menuRow{label: label, note: note, cursor: strings.ContainsAny(m[1], "❯›"), checked: isChecked(m[2])})
			continue
		}
		text := strings.TrimLeft(row, " ")
		indent := len(row) - len(text)
		if len(out) == 0 || text == "" || indent < column {
			column = 1 << 20 // the lines ended, or something else stands between them
			continue
		}
		last := &out[len(out)-1]
		if indent == column {
			label, note := splitMenuRow(text)
			last.label, text = last.label+" "+label, note
		}
		last.note = strings.TrimSpace(last.note + " " + text)
	}
	for i := range out {
		out[i].checked = out[i].checked || menuMark.MatchString(out[i].label)
		out[i].label = menuMark.ReplaceAllString(out[i].label, "")
	}
	return out
}

// isChecked reports the mark where the label beside it goes on in the next row.
func isChecked(text string) bool {
	gap := menuGap.FindStringIndex(text)
	return gap != nil && menuChecked.MatchString(text[gap[1]:])
}

func splitMenuRow(text string) (label, note string) {
	text = strings.TrimRight(text, " ")
	if gap := menuGap.FindStringIndex(text); gap != nil {
		return text[:gap[0]], menuChecked.ReplaceAllString(text[gap[1]:], "")
	}
	return text, ""
}

// below returns the rows after the last title that is this one, nil when there is none. A narrow
// screen breaks it into more rows.
func below(rows []string, title string) []string {
	for i := range slices.Backward(rows) {
		said := ""
		for j, row := range rows[i:] {
			said = strings.TrimSpace(said + " " + strings.TrimSpace(row))
			if said == title {
				return rows[i+j+1:]
			}
			if said == "" || !strings.HasPrefix(title, said) {
				break
			}
		}
	}
	return nil
}

// underBox returns what is below the last rule across the screen, as the lines below the message box.
func underBox(rows []string) []string {
	for i, row := range slices.Backward(rows) {
		if strings.HasPrefix(row, "────") {
			return rows[i+1:]
		}
	}
	return nil
}

// menuSays reports that the last rows of a menu name this key. A narrow screen breaks them.
func menuSays(rows []string, hint string) bool {
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1] // the menu does not reach the end of the screen
	}
	text := strings.Join(strings.Fields(strings.Join(rows[max(0, len(rows)-6):], " ")), " ")
	return strings.Contains(text, hint)
}

// toRow is the key that brings the cursor nearer to the one line that is wanted, "" when it is
// there or when there is more than one. A line out of sight is further down, or comes round.
func toRow(menu []menuRow, wanted func(menuRow) bool) (key string, there bool) {
	target, cursor := -1, -1
	for i, row := range menu {
		if row.cursor {
			cursor = i
		}
		if wanted(row) {
			if target >= 0 {
				return "", false
			}
			target = i
		}
	}
	switch {
	case cursor < 0:
		return "", false
	case cursor == target:
		return "", true
	case target >= 0 && target < cursor:
		return "Up", false
	}
	return "Down", false
}

// sameName compares two names of one thing: a program and its menu write them with other signs.
func sameName(a, b string) bool { return plainName(a) == plainName(b) }

func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// isModel reports that the line is that model's. A menu can have two with one name, and show only
// the beginning of what it says about them.
func isModel(row menuRow, m Model) bool {
	return sameName(row.label, m.Name) && strings.HasPrefix(plainName(m.Description), plainName(row.note))
}
