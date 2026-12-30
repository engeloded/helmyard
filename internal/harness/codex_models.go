package harness

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Models of Codex. Its menu goes from the model to the effort, where one key is for this session
// only. A number there, or Enter, would choose the default of all sessions at once.
func codexModels() Models {
	return Models{List: codexModelList, NextKey: codexModelKey, MenuShown: codexModelMenu, Chosen: func(_, rows []string, want ModelChoice) bool { return codexChosen(rows, want) }, Shown: codexShown}
}

func codexModelList() *Query[[]Model] {
	return &Query[[]Model]{
		Argv:  []string{"codex", "app-server"},
		Input: codexInitialize + `{"id":2,"method":"model/list","params":{}}` + "\n",
		Read:  readCodexModels,
	}
}

func readCodexModels(line []byte) ([]Model, bool, error) {
	var answer struct {
		ID    json.RawMessage `json:"id"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result struct {
			Data []struct {
				Model       string `json:"model"`
				DisplayName string `json:"displayName"`
				Description string `json:"description"`
				Hidden      bool   `json:"hidden"`
				Efforts     []struct {
					Effort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &answer); err != nil {
		return nil, false, fmt.Errorf("harness: codex's models: %w", err)
	}
	if answer.Error != nil {
		return nil, false, fmt.Errorf("harness: codex's models: %s", answer.Error.Message)
	}
	if string(answer.ID) != "2" {
		return nil, false, nil
	}
	models := []Model{}
	for _, m := range answer.Result.Data {
		if m.Hidden {
			continue
		}
		name := ModelName(m.DisplayName)
		model := Model{ID: m.Model, Name: name, Description: m.Description, Runs: name}
		for _, e := range m.Efforts {
			model.Efforts = append(model.Efforts, e.Effort)
		}
		models = append(models, model)
	}
	return models, true, nil
}

const (
	codexModelTitle  = "Select Model and Effort"
	codexEffortTitle = "Select Reasoning Level for "
	codexMostTitle   = "Advanced Reasoning"
	codexMoreEfforts = "More reasoning…"
)

// codexEffortPage returns the rows below the title of the page with the efforts, and whose they
// are. A narrow screen breaks the title into more rows.
func codexEffortPage(rows []string) (page []string, model string) {
	for i := range slices.Backward(rows) {
		end, said := i, ""
		for end < len(rows) && strings.TrimSpace(rows[end]) != "" && !menuLine.MatchString(rows[end]) {
			said = strings.TrimSpace(said + " " + strings.TrimSpace(rows[end]))
			end++
		}
		if model, ok := strings.CutPrefix(said, codexEffortTitle); ok {
			return rows[end:], model
		}
	}
	return nil, ""
}

// codexUnnumbered is a line of the menu from the tenth on. Codex gives those no number.
var codexUnnumbered = regexp.MustCompile(`^([ ›]) {5}(\S)`)

// codexMenuRows reads the lines of a menu, also those without a number.
func codexMenuRows(page []string) []menuRow {
	rows := make([]string, len(page))
	for i, row := range page {
		rows[i] = codexUnnumbered.ReplaceAllString(row, "$1 10. $2")
	}
	return menuRows(rows)
}

func codexModelMenu(rows []string) bool {
	page, _ := codexEffortPage(rows)
	return page != nil || below(rows, codexModelTitle) != nil || below(rows, codexMostTitle) != nil
}

func codexModelKey(rows []string, want ModelChoice) (key string, chooses bool) {
	if page := below(rows, codexModelTitle); page != nil {
		key, there := toRow(codexMenuRows(page), func(row menuRow) bool { return isModel(row, want.Model) })
		// Without efforts to choose from Enter would already make it the default.
		if there && len(want.Model.Efforts) > 1 && menuSays(page, "enter select") {
			return "Enter", false
		}
		return key, false
	}
	page, model := codexEffortPage(rows)
	if page != nil && !sameName(model, want.Model.Name) {
		return "", false
	}
	if page == nil {
		page = below(rows, codexMostTitle)
	}
	menu := menuRows(page)
	isMore := func(row menuRow) bool { return row.label == codexMoreEfforts }
	isWanted := func(row menuRow) bool {
		if want.Effort == "" {
			return row.cursor && !isMore(row)
		}
		return sameName(codexEffortID(strings.TrimSuffix(row.label, " (default)")), want.Effort)
	}
	if !slices.ContainsFunc(menu, isWanted) && slices.ContainsFunc(menu, isMore) {
		key, there := toRow(menu, isMore)
		if there && menuSays(page, "enter select") {
			return "Enter", false
		}
		return key, false
	}
	key, there := toRow(menu, isWanted)
	switch {
	case there && menuSays(page, "s session"):
		return "s", true
	case there && menuSays(page, "enter session"): // where the model itself is only for this session
		return "Enter", true
	}
	return key, false
}

// codexEffortID is what Codex calls an effort elsewhere than in its menu.
func codexEffortID(label string) string {
	if label == "Extra high" {
		return "xhigh"
	}
	return label
}

// codexStatus is the line below the message box: the model, its effort, whether it is served fast,
// and where it works. A narrow screen cuts it off.
var codexStatus = regexp.MustCompile(`^  (GPT-[^\s…]+(?: [A-Z][^\s…]*)*)(?: ([a-z]+))??(?: fast| [a-z]*…)?(?: · |\s*$)`)

// codexUsualEffort stands there while nobody has chosen one.
const codexUsualEffort = "default"

// codexTitle is at the top of a conversation, and codexAsked begins a message of the user in it.
var (
	codexTitle = regexp.MustCompile(`^\s*>_ OpenAI Codex \(v`)
	codexAsked = regexp.MustCompile(`^[›»](?: |$)`)
)

// codexInlineBox is the one-line composer drawn without separators. Its blank
// bottom border and model status identify it even when the placeholder is hidden.
func codexInlineBox(rows []string, top int) bool {
	return top+2 < len(rows) && codexAsked.MatchString(rows[top]) &&
		strings.TrimSpace(rows[top+1]) == "" && codexStatus.MatchString(rows[top+2])
}

func codexShown(rows []string) (shown SetupShown) {
	footer := underBox(rows)
	for top := len(rows) - 3; top >= max(0, len(rows)-10); top-- {
		if codexInlineBox(rows, top) {
			footer = rows[top+2:]
			break
		}
	}
	for _, row := range footer {
		if m := codexStatus.FindStringSubmatch(row); m != nil {
			shown.Now = Setup{Model: m[1], Effort: strings.TrimPrefix(m[2], codexUsualEffort)}
		}
	}
	shown.Began.Mode = codexModeSelected(rows)
	if title := slices.IndexFunc(rows, codexTitle.MatchString); title >= 0 {
		// The one in the message box itself is always there.
		asked := slices.DeleteFunc(slices.Clone(rows[title:]), func(row string) bool { return !codexAsked.MatchString(row) })
		shown.Fresh = len(asked) == 1
	}
	return shown
}

func codexChosen(rows []string, want ModelChoice) bool {
	now := codexShown(rows).Now
	return now.Model == want.Model.Runs && (want.Effort == "" || now.Effort == want.Effort)
}

// CodexContextLimit is where Codex sums up a conversation: at 90 % of the model's window, of which
// it reports 95 %.
func CodexContextLimit(reported int64) ContextLimit {
	return ContextLimit{Limit: reported * 90 / 95, Compacts: true}
}

// CodexMode says in one phrase what a sandbox and an approval policy let Codex do.
func CodexMode(sandbox, approval, reviewer string) string {
	where := map[string]string{"danger-full-access": "full access", "workspace-write": "workspace access", "read-only": "read only"}[sandbox]
	when := map[string]string{"never": "never asks", "on-request": "asks first", "untrusted": "asks for untrusted commands", "on-failure": "asks after a failure"}[approval]
	if reviewer != "" && reviewer != "user" && approval != "never" {
		when = "approvals reviewed automatically"
	}
	if where == "" || when == "" {
		return ""
	}
	return where + ", " + when
}
