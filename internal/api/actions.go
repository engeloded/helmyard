package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

// maxPromptValue is the longest title or type that a prompt takes.
const maxPromptValue = 200

// matches reports that the action is for the ticket: every condition holds, with one value
// of each list. Of a ticket without details only the project is known, so an action that
// asks for more cannot be told to match.
func matches(m config.Match, key string, issue *jira.Issue) bool {
	of := project(key)
	if issue != nil && issue.Project != "" {
		of = issue.Project
	}
	if len(m.Project) > 0 && !slices.Contains(m.Project, of) {
		return false
	}
	if issue == nil {
		return len(m.Type)+len(m.Label)+len(m.Status) == 0
	}
	oneFold := func(wanted []string, has string) bool {
		return len(wanted) == 0 || slices.ContainsFunc(wanted, func(w string) bool { return strings.EqualFold(w, has) })
	}
	return oneFold(m.Type, issue.Type) && oneFold(m.Status, issue.Status) &&
		(len(m.Label) == 0 || slices.ContainsFunc(m.Label, func(l string) bool { return slices.Contains(issue.Labels, l) }))
}

// choices are the actions for the ticket, in the file's order.
func choices(actions []config.Action, key string, issue *jira.Issue) []actionChoice {
	out := []actionChoice{}
	for _, a := range actions {
		if matches(a.For, key, issue) {
			out = append(out, actionChoice{a.Name, a.Label, a.Agent})
		}
	}
	return out
}

// filled is a template with its placeholders' values put in.
type filled struct {
	Prompt string
	// Uses names the placeholders of the template, Unfilled those that have no value and
	// stay in the text.
	Uses, Unfilled []string
}

// fill replaces the placeholders in one pass, so that one inside a value stays text.
func fill(template string, values [][2]string) filled {
	out := filled{Uses: []string{}, Unfilled: []string{}}
	var pairs []string
	for _, v := range values {
		name, value := v[0], v[1]
		placeholder := "{" + name + "}"
		if !strings.Contains(template, placeholder) {
			continue
		}
		out.Uses = append(out.Uses, name)
		if value == "" {
			out.Unfilled = append(out.Unfilled, name)
			continue
		}
		pairs = append(pairs, placeholder, value)
	}
	out.Prompt = strings.NewReplacer(pairs...).Replace(template)
	return out
}

// actionPrompt fills in an action's template for the user to edit. It starts nothing.
func (s *Server) actionPrompt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TicketKey string `json:"ticket_key"`
		Agent     string `json:"agent"`
	}
	if !readBody(w, r, &body) {
		return
	}
	c := s.cfg.Config
	i := slices.IndexFunc(c.Actions, func(a config.Action) bool { return a.Name == r.PathValue("name") })
	if i < 0 {
		writeError(w, r, store.ErrNotFound)
		return
	}
	action, key := c.Actions[i], body.TicketKey
	// Only a whole key goes into a prompt: other text could steer the agent.
	if !overview.New(nil, s.rules()).IsTicket(key) {
		writeError(w, r, invalidRequest("ticket_key is not a ticket's key"))
		return
	}
	name := body.Agent
	if name == "" {
		name = s.usualAgent(action.Agent)
	}
	agent, ok := c.Agent(name)
	if !ok {
		writeError(w, r, invalidRequest("there is no such agent"))
		return
	}
	issue := s.cfg.Tickets.State().Issues[key]
	of := issue.Project
	if of == "" {
		of = project(key)
	}
	out := fill(action.Prompt[agent.Harness], [][2]string{
		{"key", key}, {"url", overview.TicketURL(c.Tasks.Site, key)},
		// Other people write these.
		{"type", jira.Clean(issue.Type, maxPromptValue)}, {"project", of}, {"title", jira.Clean(issue.Title, maxPromptValue)},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"prompt": out.Prompt, "agent": name, "cwd": s.projectFolder(key), "uses": out.Uses, "unfilled": out.Unfilled,
		// The proposed name of the session never holds the title: a name is passed on to other
		// agents.
		"label": key + " " + action.Label,
	})
}
