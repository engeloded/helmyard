package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

// staleAfter is the age from which the tickets are shown as old.
const staleAfter = 10 * time.Minute

// Tickets is what the API needs of jira.Cache. No method waits for Jira.
type Tickets interface {
	State() jira.State
	// Open says that the user looks at the tickets.
	Open()
	// Retry asks for a refresh now.
	Retry()
}

type ticket struct {
	Key            string         `json:"key"`
	URL            string         `json:"url,omitempty"`
	Project        string         `json:"project"`
	Title          string         `json:"title,omitempty"`
	Type           string         `json:"type,omitempty"`
	Status         string         `json:"status,omitempty"`
	StatusCategory string         `json:"status_category,omitempty"`
	Labels         []string       `json:"labels"`
	EpicKey        string         `json:"epic_key,omitempty"`
	IsEpic         bool           `json:"is_epic"`
	Mine           bool           `json:"mine"`
	Missing        bool           `json:"missing"`
	Sessions       []string       `json:"session_ids"`
	Actions        []actionChoice `json:"actions"`
}

type ticketList struct {
	Mode       string        `json:"mode"`
	Items      []*ticket     `json:"items"`
	FetchedAt  *time.Time    `json:"fetched_at,omitempty"`
	Stale      bool          `json:"stale"`
	Refreshing bool          `json:"refreshing"`
	Truncated  bool          `json:"truncated"`
	Hidden     int           `json:"hidden"` // of my tickets, those that ticket_pattern does not match
	Error      *jira.Problem `json:"error,omitempty"`
}

func (s *Server) tickets(w http.ResponseWriter, r *http.Request) {
	s.cfg.Tickets.Open()
	s.writeTickets(w, r, http.StatusOK)
}

func (s *Server) refreshTickets(w http.ResponseWriter, r *http.Request) {
	s.cfg.Tickets.Retry()
	s.writeTickets(w, r, http.StatusAccepted)
}

func (s *Server) writeTickets(w http.ResponseWriter, r *http.Request, status int) {
	rows, view, err := s.view()
	if err != nil {
		writeError(w, r, err)
		return
	}
	state := s.cfg.Tickets.State()
	out := s.listTickets(state, rows, view)
	writeJSON(w, status, out)
}

// listTickets is my tickets, those of sessions that have not ended, and the epics of both.
func (s *Server) listTickets(state jira.State, rows []store.Session, view *overview.View) ticketList {
	c := s.cfg.Config
	out := ticketList{Mode: c.Tasks.Mode, Items: []*ticket{}, Refreshing: state.Refreshing, Truncated: state.Truncated, Error: state.Problem}
	if at := state.FetchedAt; !at.IsZero() {
		out.FetchedAt = &at
		out.Stale = s.now().Sub(at) > staleAfter
	}
	out.Stale = out.Stale || state.Problem != nil

	found := map[string]*ticket{}
	add := func(key string) *ticket {
		if t := found[key]; t != nil {
			return t
		}
		issue, known := state.Issues[key]
		t := &ticket{
			Key: key, URL: overview.TicketURL(c.Tasks.Site, key), Project: project(key), Labels: []string{}, Sessions: []string{},
			EpicKey: state.EpicOf(key), Mine: slices.Contains(state.Mine, key), Missing: !known && state.Missing[key],
		}
		var details *jira.Issue
		if known {
			details = &issue
			t.Title, t.Type, t.Status, t.StatusCategory, t.IsEpic = issue.Title, issue.Type, issue.Status, issue.StatusCategory, issue.IsEpic()
			t.Labels = append(t.Labels, issue.Labels...)
			if issue.Project != "" {
				t.Project = issue.Project
			}
		}
		// The prompt of an action takes a ticket's key only: an epic's may be none.
		t.Actions = []actionChoice{}
		if view.IsTicket(key) {
			t.Actions = choices(c.Actions, key, details)
		}
		found[key], out.Items = t, append(out.Items, t)
		return t
	}

	for _, key := range state.Mine {
		if view.IsTicket(key) {
			add(key)
		} else {
			out.Hidden++
		}
	}
	// A key that was only found in a session's name, and that Jira does not know, is
	// likely no ticket: the pattern also finds "UTF-8".
	named := map[string]bool{}
	for _, row := range rows {
		if row.TicketKey != "" || view.IsTicket(row.GroupName) {
			named[view.Ticket(row)] = true
		}
	}
	for _, row := range rows {
		key := view.Ticket(row)
		if row.State == store.StateDead || !view.IsTicket(key) || state.Missing[key] && !named[key] {
			continue
		}
		t := add(key)
		t.Sessions = append(t.Sessions, row.ID)
	}
	for _, t := range slices.Clone(out.Items) {
		if t.EpicKey != "" {
			add(t.EpicKey)
		}
	}
	return out
}
