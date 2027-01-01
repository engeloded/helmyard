package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Models of Claude. "/model <name>" makes the model the default of all new sessions, and only its
// menu has a key for this session alone.
func claudeModels() Models {
	return Models{
		List: func() *Query[[]Model] {
			return &Query[[]Model]{Argv: claudeQuery, Input: claudeInitialize, Read: readClaudeModels}
		},
		Limit:         claudeLimit,
		InWindow:      claudeInWindow,
		Launched:      claudeLaunched,
		LimitSettings: claudeLimitSettings,
		NextKey:       claudeModelKey,
		Asked:         claudeAsked,
		MenuShown:     claudeModelMenu,
		MenuEffort:    claudeMenuEffort,
		Chosen:        claudeChosen,
		Shown:         claudeShown,
		Key:           claudeModelMenuKey,
		MenuHas:       claudeMenuHas,
	}
}

// claudeMenuKey opens the menu. After it Claude does not ask whether to switch, as it does after the command.
const claudeMenuKey = "M-p"

// claudeKeyRebound finds the key, or what it does, in the user's own key bindings.
var claudeKeyRebound = regexp.MustCompile(`(?i)chat:modelPicker|"(?:alt|opt|option|meta)\+p[" ]`)

func claudeModelMenuKey(configDir string) string {
	bindings, err := os.ReadFile(filepath.Join(configDir, "keybindings.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) || claudeKeyRebound.Match(bindings) {
		return ""
	}
	return claudeMenuKey
}

type claudeAnswer[T any] struct {
	Type     string `json:"type"`
	Response struct {
		RequestID string `json:"request_id"`
		Error     string `json:"error"`
		Response  T      `json:"response"`
	} `json:"response"`
}

func readClaudeModels(line []byte) ([]Model, bool, error) {
	var answer claudeAnswer[struct {
		Models []struct {
			Value         string   `json:"value"`
			ResolvedModel string   `json:"resolvedModel"`
			DisplayName   string   `json:"displayName"`
			Description   string   `json:"description"`
			Efforts       []string `json:"supportedEffortLevels"`
		} `json:"models"`
	}]
	if err := json.Unmarshal(line, &answer); err != nil {
		return nil, false, fmt.Errorf("harness: claude's models: %w", err)
	}
	if answer.Type != "control_response" {
		return nil, false, nil
	}
	if answer.Response.Error != "" {
		return nil, false, fmt.Errorf("harness: claude's models: %s", answer.Response.Error)
	}
	models := []Model{}
	for _, m := range answer.Response.Response.Models {
		models = append(models, Model{ID: m.Value, Name: m.DisplayName, Description: m.Description, Runs: ModelName(m.ResolvedModel), Resolved: m.ResolvedModel, Window: claudeNamed(m.ResolvedModel).Window, Efforts: m.Efforts})
	}
	return models, true, nil
}

const (
	// claudeLimitAsks is how often to ask at most: Claude can learn a moment late that its account has a
	// smaller window than the model.
	claudeLimitAsks = 3
	// claudeSmallWindow is one that no account makes smaller.
	claudeSmallWindow = 200_000
	// claudeOffline has Claude send nothing anywhere: port 1 is closed, and its API would only count the
	// tokens. These settings go before those of the user and of the session's provider.
	claudeOffline = `{"disableAllHooks":true,"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:1","NO_PROXY":"127.0.0.1",` +
		`"ANTHROPIC_API_KEY":"none","CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":"1"}}`
)

// claudeLarger ends the id of a model with its larger window.
const claudeLarger = "[1m]"

func claudeInWindow(modelID string, window Window) string {
	if window == WindowLarger && !strings.HasSuffix(modelID, claudeLarger) {
		return modelID + claudeLarger
	}
	return modelID
}

// claudeNamed reads the name of a model as Claude writes it or was told it. What a narrow screen
// cut off says nothing about the window.
func claudeNamed(name string) Setup {
	name = strings.TrimSpace(name)
	set := Setup{Model: ModelName(name)}
	switch {
	case strings.HasSuffix(name, claudeLarger), strings.HasSuffix(name, " (1M context)"):
		set.Window = WindowLarger
	case !strings.ContainsAny(name, "[(…"):
		set.Window = WindowUsual
	}
	return set
}

// claudeLaunched knows only a whole model id, which a gateway can write without any number: what a
// name such as "sonnet" stands for changes.
func claudeLaunched(argv []string, conversation string) (set Setup) {
	began, effort := false, ""
	for i := 0; i+1 < len(argv) && argv[i] != "--"; i++ {
		switch argv[i] {
		case "--session-id", "--resume":
			began = conversation != "" && argv[i+1] == conversation
		case "--model":
			set = Setup{}
			if id := argv[i+1]; strings.ContainsAny(strings.TrimSuffix(id, claudeLarger), "0123456789-/:") {
				set = claudeNamed(id)
			}
		case "--effort":
			effort = argv[i+1]
		}
	}
	if !began {
		return Setup{}
	}
	set.Effort = effort
	return set
}

// claudeLimit asks without the request "set_model", which would send the model a message.
func claudeLimit(modelID string) *Query[ContextLimit] {
	ask := `{"type":"control_request","request_id":"context","request":{"subtype":"get_context_usage"}}` + "\n"
	argv := append(slices.Clone(claudeAsk), "--settings", claudeOffline, "--tools", "", "--disable-slash-commands", "--model", modelID)
	answers := 0
	hasLarger := func(window int64) bool {
		return window <= claudeSmallWindow && !strings.HasSuffix(modelID, claudeLarger)
	}
	return &Query[ContextLimit]{Argv: argv, Input: claudeInitialize + strings.Repeat(ask, claudeLimitAsks), Read: func(line []byte) (ContextLimit, bool, error) {
		var answer claudeAnswer[struct {
			Max       int64  `json:"maxTokens"`
			Source    string `json:"autocompactSource"`
			Window    int64  `json:"autoWindowAhead"`
			Threshold int64  `json:"autoCompactThreshold"`
			Compacts  bool   `json:"isAutoCompactEnabled"`
		}]
		if err := json.Unmarshal(line, &answer); err != nil {
			return ContextLimit{}, false, fmt.Errorf("harness: claude's context: %w", err)
		}
		if answer.Type != "control_response" {
			return ContextLimit{}, false, nil
		}
		if answer.Response.Error != "" {
			return ContextLimit{}, false, fmt.Errorf("harness: claude's context: %s", answer.Response.Error)
		}
		if answer.Response.RequestID != "context" {
			return ContextLimit{}, false, nil
		}
		answers++
		said := answer.Response.Response
		switch {
		case said.Source == "unknown-model": // a guess of Claude's, as for the models of others
			return ContextLimit{}, true, nil
		case said.Max <= 0:
			return ContextLimit{}, false, errors.New("harness: claude's context: no size")
		case said.Compacts && said.Window == 0 && said.Max > claudeSmallWindow && answers < claudeLimitAsks:
			return ContextLimit{}, false, nil
		case !said.Compacts || said.Threshold <= 0:
			return ContextLimit{Limit: said.Max, HasLarger: hasLarger(said.Max)}, true, nil
		}
		// A session with a screen keeps to the smaller window, and leaves as much room below it.
		if said.Window > 0 && said.Window < said.Max {
			said.Threshold -= said.Max - said.Window
		}
		return ContextLimit{Limit: said.Threshold, Compacts: true, HasLarger: hasLarger(said.Max)}, true, nil
	}}
}

const (
	claudeModelTitle  = "Select model"
	claudeSwitchTitle = "Switch model?"
)

// claudeEffort is the line below the models. Left and Right change it.
var claudeEffort = regexp.MustCompile(`^\s*\S\s+(\w+) effort\b.*←/→`)

func claudeModelMenu(rows []string) bool {
	return below(rows, claudeModelTitle) != nil || below(rows, claudeSwitchTitle) != nil
}

// claudeMenuEffort is the effort that the menu has for the model at the cursor.
func claudeMenuEffort(rows []string, model Model) string {
	effort := ""
	for _, row := range below(rows, claudeModelTitle) {
		if m := claudeEffort.FindStringSubmatch(row); m != nil {
			effort = strings.ToLower(m[1])
		}
	}
	if !slices.Contains(model.Efforts, effort) {
		return ""
	}
	return effort
}

// claudeMenuHas reports that the menu marks the model as the one that runs, with the effort.
func claudeMenuHas(rows []string, want ModelChoice) bool {
	checked := slices.DeleteFunc(menuRows(below(rows, claudeModelTitle)), func(row menuRow) bool { return !row.checked })
	return len(checked) == 1 && isModel(checked[0], want.Model) && (want.Effort == "" || claudeMenuEffort(rows, want.Model) == want.Effort)
}

// claudeToYes is the key that brings the cursor to yes in Claude's question, "" when it is there.
// ok is false when the rows do not have that question.
func claudeToYes(asked []string) (key string, ok bool) {
	isYes := func(row menuRow) bool { return strings.HasPrefix(row.label, "Yes, switch to ") }
	menu := menuRows(asked)
	key, there := toRow(menu, isYes)
	// Without a cursor, or with yes twice, there is no key to it.
	return key, slices.ContainsFunc(menu, isYes) && (there || key != "") && menuSays(asked, "enter to confirm")
}

// claudeAsked is the question that Claude has when going on with another model costs more.
func claudeAsked(rows []string) *ModelQuestion {
	asked := below(rows, claudeSwitchTitle)
	if _, ok := claudeToYes(asked); !ok {
		return nil
	}
	question := &ModelQuestion{Title: claudeSwitchTitle, Text: []string{}}
	paragraph := ""
	for _, row := range asked {
		isChoice := menuLine.MatchString(row)
		if text := strings.TrimSpace(row); text != "" && !isChoice {
			paragraph = strings.TrimSpace(paragraph + " " + text)
			continue
		}
		if paragraph != "" {
			question.Text, paragraph = append(question.Text, paragraph), ""
		}
		if isChoice {
			break
		}
	}
	return question
}

func claudeModelKey(rows []string, want ModelChoice) (key string, chooses bool) {
	if asked := below(rows, claudeSwitchTitle); asked != nil {
		switch key, ok := claudeToYes(asked); {
		case !ok:
			return "", false
		case key == "":
			return "Enter", false
		default:
			return key, false
		}
	}
	page := below(rows, claudeModelTitle)
	menu := menuRows(page)
	key, there := toRow(menu, func(row menuRow) bool { return isModel(row, want.Model) })
	if !there {
		folded := slices.ContainsFunc(menu, func(row menuRow) bool { return row.cursor && row.label == "More models" })
		if key == "Down" && folded && menuSays(page, "enter to expand") {
			return "Enter", false
		}
		return key, false
	}
	if want.Effort != "" {
		shown := slices.Index(want.Model.Efforts, claudeMenuEffort(rows, want.Model))
		wanted := slices.Index(want.Model.Efforts, want.Effort)
		switch {
		case shown < 0 || wanted < 0:
			return "", false
		case shown < wanted:
			return "Right", false
		case shown > wanted:
			return "Left", false
		}
	}
	if menuSays(page, "s to use this session only") {
		return "s", true
	}
	return "", false
}

var (
	// claudeMode is the line below the message box.
	claudeMode = regexp.MustCompile(`^\s*(?:⏵⏵|⏸) (\S.*?) on\b`)
	// claudeEffortNow stands above the box for a while after a change.
	claudeEffortNow = regexp.MustCompile(`^\s*[○◐●◉◈] (\w+) · /effort\s*$`)
	claudeTitle     = regexp.MustCompile(`^[\s▐▛█▜▝▘▀]*Claude Code v\d`)
	// claudeBegan is the row below it: the model, and the effort when it is not the usual one. A
	// name that a narrow screen cut off is none.
	claudeBegan = regexp.MustCompile(`^\s*[▐▛█▜▝▘▀]+\s+([^\s…][^…]*?)(?: with (\w+) effort)?(?: · |\s*$)`)
)

// claudeTitleRows is how far down its title is at most.
const claudeTitleRows = 3

func claudeShown(rows []string) SetupShown {
	now := claudeModelNotice(rows).Setup
	var began Setup
	for _, row := range underBox(rows) {
		if m := claudeMode.FindStringSubmatch(row); m != nil {
			now.Mode = m[1]
		}
	}
	for i, row := range rows {
		if m := claudeEffortNow.FindStringSubmatch(row); m != nil && i+1 < len(rows) && strings.HasPrefix(rows[i+1], "────") {
			now.Effort = m[1]
		}
	}
	// Anywhere else than at the top it is something that the agent shows.
	if i := slices.IndexFunc(rows, claudeTitle.MatchString); i >= 0 && i < claudeTitleRows && i+1 < len(rows) {
		if m := claudeBegan.FindStringSubmatch(rows[i+1]); m != nil {
			began = claudeNamed(m[1])
			began.Effort = m[2]
		}
		// The title stays as it was after a change, which then is on the screen too.
		if set, _ := claudeAnswered(rows[i:]); set.Model != "" {
			if set.Effort == "" && set.Model == began.Model { // newer ones write the title anew
				set.Effort = began.Effort
			}
			began = set
		} else if set.Effort != "" {
			began.Effort = set.Effort
		}
	}
	return SetupShown{Now: now, Began: began}
}

// claudeAnswerRow begins what Claude answers to a command of the user.
var claudeAnswerRow = regexp.MustCompile(`^  ⎿[ \x{a0}]+(\S.*)$`)

// claudeAnswered is what the last command on the screen that chose a model or an effort did.
func claudeAnswered(rows []string) (set Setup, sessionOnly bool) {
	for i, row := range slices.Backward(rows) {
		m := claudeAnswerRow.FindStringSubmatch(row)
		if m == nil {
			continue
		}
		text := m[1]
		// A narrow screen breaks it into more rows, below its text.
		for _, more := range rows[i+1:] {
			if strings.TrimSpace(more) == "" || !strings.HasPrefix(more, "     ") {
				break
			}
			text = strings.TrimSpace(text) + " " + strings.TrimSpace(more)
		}
		if kept := claudeModelKept.FindStringSubmatch(text); kept != nil {
			return claudeNamed(kept[1]), true
		}
		if set = ClaudeCommandSetup(text); set != (Setup{}) {
			return set, strings.Contains(text, "this session only")
		}
	}
	return Setup{}, false
}

type claudeModelReply struct {
	setup       Setup
	sessionOnly bool
	commands    int
}

func claudeModelReplyOf(rows []string) (reply claudeModelReply) {
	last := -1
	for i, row := range rows {
		if strings.TrimRight(row, " ") == "❯ "+ModelMenuCommand {
			last = i
			reply.commands++
		}
	}
	if last >= 0 {
		reply.setup, reply.sessionOnly = claudeAnswered(rows[last+1:])
	}
	return reply
}

// claudeViewportWidth reads the width of the rule below the composer.
func claudeViewportWidth(rows []string) int {
	for _, row := range slices.Backward(rows) {
		if strings.HasPrefix(row, "────") {
			return len(strings.TrimRight(row, " "))
		}
	}
	return 0
}

func claudeChosen(before, rows []string, want ModelChoice) bool {
	matches := func(set Setup) bool {
		return set.Model == want.Model.Runs && (want.Model.Window == "" || set.Window == want.Model.Window) &&
			(want.Effort == "" || set.Effort == want.Effort)
	}
	if live := claudeModelNotice(rows); live.Model != "" {
		isNew := live != claudeModelNotice(before)
		if live.noEffort {
			live.Effort = want.Effort // the menu had it when the key was pressed
		}
		return isNew && matches(live.Setup)
	}
	// Resizing can expose or reflow an older command in scrollback. In that
	// case only the live notice above can prove the selection.
	if len(before) > 0 && (len(rows) != len(before) || claudeViewportWidth(rows) != claudeViewportWidth(before)) {
		return false
	}
	reply, previous := claudeModelReplyOf(rows), claudeModelReplyOf(before)
	fresh := reply.commands > previous.commands || reply.setup != previous.setup || !previous.sessionOnly
	return fresh && reply.sessionOnly && matches(reply.setup)
}

// claudeModes are the names on Claude's screen for the modes in its transcript.
var claudeModes = map[string]string{
	"bypassPermissions": "bypass permissions",
	"acceptEdits":       "accept edits",
	"auto":              "auto mode",
	"plan":              "plan mode",
	"default":           "manual mode",
	"dontAsk":           "don't ask",
}

// ClaudeMode is the readable name of a permission mode, "" for one that is not known.
func ClaudeMode(mode string) string { return claudeModes[mode] }

var (
	claudeModelSet  = regexp.MustCompile("^Set model to `?(.+?)`?( \\(default\\)`?)?(?: for this session only| and saved .*?|$)(?: with `?(\\w+)`? effort)?")
	claudeModelKept = regexp.MustCompile("^Kept model as `?(.+?)`?(?: \\(default\\)`?)?$")
	claudeEffortSet = regexp.MustCompile(`^Set effort level to (\w+)`)
)

// ClaudeChoseUsual reports that the user went back to no model in particular, whose name Claude tells
// all the same.
func ClaudeChoseUsual(output string) bool {
	m := claudeModelSet.FindStringSubmatch(output)
	return m != nil && m[2] != ""
}

// ClaudeCommandSetup reads what Claude answers when the user chose a model or an effort.
func ClaudeCommandSetup(output string) Setup {
	if m := claudeEffortSet.FindStringSubmatch(output); m != nil {
		return Setup{Effort: m[1]}
	}
	m := claudeModelSet.FindStringSubmatch(output)
	if m == nil {
		return Setup{}
	}
	set := claudeNamed(m[1])
	set.Effort = m[3]
	return set
}

// claudeLimitNames are the variables that move the point at which Claude sums up.
var claudeLimitNames = []string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "CLAUDE_CODE_AUTO_COMPACT_WINDOW", "CLAUDE_CODE_DISABLE_1M_CONTEXT",
	"CLAUDE_CODE_MAX_CONTEXT_TOKENS", "DISABLE_AUTO_COMPACT", "DISABLE_COMPACT"}

// claudeLimitSettings has what the environment and each of Claude's settings files say of that, and
// nothing else of them.
func claudeLimitSettings(dir string, env func(string) string) string {
	pick := func(get func(string) string) map[string]string {
		found := map[string]string{}
		for _, name := range claudeLimitNames {
			if value := get(name); value != "" {
				found[name] = value
			}
		}
		return found
	}
	said := []any{pick(env)}
	config, global := env("CLAUDE_CONFIG_DIR"), filepath.Join(env("CLAUDE_CONFIG_DIR"), ".claude.json")
	if config == "" {
		config, global = filepath.Join(env("HOME"), ".claude"), filepath.Join(env("HOME"), ".claude.json")
	}
	for _, file := range []string{global, filepath.Join(config, "settings.json"), filepath.Join(dir, ".claude", "settings.json"),
		filepath.Join(dir, ".claude", "settings.local.json"), "/etc/claude-code/managed-settings.json"} {
		var settings struct {
			Enabled json.RawMessage            `json:"autoCompactEnabled"`
			Window  json.RawMessage            `json:"autoCompactWindow"`
			Env     map[string]json.RawMessage `json:"env"`
		}
		if raw, err := os.ReadFile(file); err == nil {
			// Claude itself complains about a file that it cannot read.
			_ = json.Unmarshal(raw, &settings)
		}
		said = append(said, string(settings.Enabled), string(settings.Window), pick(func(name string) string { return string(settings.Env[name]) }))
	}
	text, _ := json.Marshal(said) // strings only
	return string(text)
}
