package api

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// maxPromptValue is the longest title or type that a prompt takes.
const maxPromptValue = 200

// matches reports that the action is for the ticket: every condition holds, with one value
// of each list. Of a ticket without details only the project is known, so an action that
// asks for more cannot be told to match. in are the names of its project and its board.
func matches(m config.Match, in []string, key string, t *tracker.Ticket) bool {
	if len(m.Project) > 0 && !slices.Contains(m.Project, project(key)) && !slices.ContainsFunc(in, func(name string) bool { return slices.Contains(m.Project, name) }) {
		return false
	}
	if t == nil {
		return len(m.Type)+len(m.Label)+len(m.Status) == 0
	}
	oneFold := func(wanted []string, has string) bool {
		return len(wanted) == 0 || slices.ContainsFunc(wanted, func(w string) bool { return strings.EqualFold(w, has) })
	}
	return oneFold(m.Type, t.Type) && oneFold(m.Status, t.Status) &&
		(len(m.Label) == 0 || slices.ContainsFunc(m.Label, func(l string) bool { return slices.Contains(t.Labels, l) }))
}

// choices are the actions for the ticket, in the file's order.
func choices(actions []config.Action, in []string, key string, t *tracker.Ticket) []actionChoice {
	out := []actionChoice{}
	for _, a := range actions {
		if matches(a.For, in, key, t) {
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

// promptWait is how long a prompt waits for a ticket that is not known yet.
const promptWait = 15 * time.Second

// promptTicket is what is known of the ticket. With look it is read if it is not known: a prompt
// that wants its title would have a gap there.
func (s *Server) promptTicket(ctx context.Context, p tracker.Project, board, key string, look bool) tracker.Ticket {
	home, _ := p.Home(board, key, "")
	if home.Ticket.Title != "" || !look || board == "" {
		return home.Ticket
	}
	ctx, cancel := context.WithTimeout(ctx, promptWait)
	defer cancel()
	detail, err := p.Tickets().Read(ctx, board, key)
	if err != nil {
		return home.Ticket // the dialog says what has no value
	}
	return detail.Ticket
}

// lastFolder is the folder of the newest session about the ticket, also an ended one, that is still there and still of
// the project, "" for none. A disk that hangs does not hold the answer.
func (s *Server) lastFolder(ctx context.Context, p tracker.Project, board, key string) (string, error) {
	rows, view, err := s.view()
	if err != nil {
		return "", err
	}
	slices.SortStableFunc(rows, func(a, b store.Session) int { return b.CreatedAt.Compare(a.CreatedAt) })
	space := known(ctx, p, board, key).Space
	look, cancel := context.WithTimeout(ctx, choiceWait)
	defer cancel()
	for _, row := range rows {
		// Only what can be about the ticket is looked at.
		if row.LinkedElsewhere(p.Name) || row.TicketKey != key && (row.TicketKey != "" || row.GroupName != key && !strings.Contains(row.Label, key)) {
			continue
		}
		there, _ := s.looks.there.run(row.Cwd, func() bool {
			s.looks.touching(row.Cwd)
			info, err := os.Stat(row.Cwd)
			return err == nil && info.IsDir()
		}).wait(look)
		if !there {
			continue
		}
		if of, ok := s.cfg.Tickets.Of(row.Cwd); !ok || of.Name != p.Name {
			continue
		}
		if about, home := view.About(row); about == key && home.Space == space {
			return row.Cwd, nil
		}
	}
	return "", nil
}

// actionPrompt fills in an action's template for the user to edit. It starts nothing.
func (s *Server) actionPrompt(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TicketKey     string `json:"ticket_key"`
		TicketProject string `json:"ticket_project"`
		TicketBoard   string `json:"ticket_board"`
		Origin        string `json:"origin"`
		Agent         string `json:"agent"`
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
	p, err := s.cfg.Tickets.Named(body.TicketProject)
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	if err := s.startedFrom(r.Context(), p.Name, body.TicketBoard, body.Origin); err != nil {
		writeTrackerError(w, r, err)
		return
	}
	// Only a whole key goes into a prompt: other text could steer the agent.
	if !p.IsKey(key) {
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
	template := action.Prompt[agent.Harness]
	ticket := s.promptTicket(r.Context(), p, body.TicketBoard, key, strings.Contains(template, "{title}") || strings.Contains(template, "{type}"))
	out := fill(template, [][2]string{
		{"key", key}, {"url", ticket.URL},
		// Other people write these.
		{"type", tracker.Clean(ticket.Type, maxPromptValue)}, {"project", project(key)}, {"title", tracker.Clean(ticket.Title, maxPromptValue)},
	})
	// No folder is better than the one of other code.
	cwd := ""
	if ForeignTicket(c, p.Name, key) == "" {
		// Where this ticket was last worked on, else the folder of its board.
		if cwd, err = s.lastFolder(r.Context(), p, body.TicketBoard, key); err != nil {
			writeError(w, r, err)
			return
		}
		if cwd == "" {
			cwd = ticketFolder(r.Context(), p, body.TicketBoard, key)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"prompt": out.Prompt, "agent": name, "cwd": cwd, "uses": out.Uses, "unfilled": out.Unfilled,
		// The proposed name of the session never holds the title: a name is passed on to other
		// agents.
		"label": key + " " + action.Label,
	})
}
