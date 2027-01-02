package api

import (
	"cmp"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	maxTimeline = 60
	maxHelpers  = 30
	maxNearby   = 6
	maxSameWork = 12
	maxStarters = 20
)

// About is what the page of a session shows beside it.
type About struct {
	// Timeline is what happened to the session, the newest first.
	Timeline []Happening `json:"timeline"`
	// Parent is the last of StartedBy, for a page or a server of an older version.
	Parent *Related `json:"parent,omitempty"`
	// StartedBy are the session that started this one and those above that, the ended ones too,
	// the outermost first.
	StartedBy []Related `json:"started_by,omitempty"`
	Helpers   []Related `json:"helpers"`
	// SameWork are other live sessions of the same ticket, and then those of the same epic.
	SameWork []Related `json:"same_work"`
	// Nearby are other sessions in the same folder, the last ones.
	Nearby []Related `json:"nearby"`
	// Project is the one with tickets that the session's folder is in, "" for none.
	Project string `json:"project,omitempty"`
	// Ticket is absent for a session without one.
	Ticket *ticketHead `json:"ticket,omitempty"`
}

// Related is another session, as short as a list has it.
type Related struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Agent       string        `json:"agent"`
	Harness     store.Harness `json:"harness"`
	State       store.State   `json:"state"`
	AgentExited bool          `json:"agent_exited"`
	CreatedAt   time.Time     `json:"created_at"`
	End         *End          `json:"end,omitempty"`
}

type ticketHead struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
	// Project and Board say where it is.
	Project string `json:"project,omitempty"`
	Board   string `json:"board,omitempty"`
	URL     string `json:"url,omitempty"`
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	about, err := s.readAbout(row)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, about)
}

func (s *Server) readAbout(row store.Session) (About, error) {
	runs, err := s.cfg.Store.SessionRuns(row.ID, maxTimeline)
	if err != nil {
		return About{}, err
	}
	of, _ := s.cfg.Tickets.Of(row.Cwd)
	out := About{Timeline: []Happening{}, Ticket: s.ticketOf(row)}
	if of.Source != nil {
		out.Project = of.Name
	}
	for _, run := range runs {
		out.Timeline = append(out.Timeline, happeningsOf(row, run)...)
	}
	out.Timeline = append(out.Timeline, s.asked(func(id string) (store.Session, bool) { return row, id == row.ID })...)
	// Those that the app did not start are nobody's here.
	out.Timeline = slices.DeleteFunc(out.Timeline, func(h Happening) bool { return h.SessionID == "" })
	newestFirst(out.Timeline)
	out.Timeline = out.Timeline[:min(len(out.Timeline), maxTimeline)]

	helpers, err := s.cfg.Store.ListSessions(store.Filter{ParentSessionID: row.ID}, maxHelpers, 0)
	if err != nil {
		return About{}, err
	}
	chain, err := s.startersOf(row)
	if err != nil {
		return About{}, err
	}
	isFamily := func(one store.Session) bool {
		return one.ID == row.ID || one.ParentSessionID == row.ID || slices.ContainsFunc(chain, func(above store.Session) bool { return above.ID == one.ID })
	}
	live, err := s.cfg.Store.ListSessions(store.Filter{States: []store.State{store.StatePending, store.StateRunning, store.StateStopping}, LastChanged: true}, 0, 0)
	if err != nil {
		return About{}, err
	}
	same := sameWork(row, slices.DeleteFunc(live, isFamily), s.rules())
	same = same[:min(len(same), maxSameWork)]
	// Room for those that are left out: the session itself and all that is told of already.
	near, err := s.cfg.Store.ListSessions(store.Filter{Cwd: row.Cwd, LastChanged: true}, maxNearby+1+len(chain)+len(helpers)+len(same), 0)
	if err != nil {
		return About{}, err
	}
	near = slices.DeleteFunc(near, func(one store.Session) bool {
		return isFamily(one) || slices.ContainsFunc(same, func(told store.Session) bool { return told.ID == one.ID })
	})
	near = near[:min(len(near), maxNearby)]
	related, err := s.related(slices.Concat(chain, helpers, same, near))
	if err != nil {
		return About{}, err
	}
	if len(chain) > 0 {
		out.StartedBy, out.Parent = related[:len(chain):len(chain)], &related[len(chain)-1]
	}
	related = related[len(chain):]
	out.Helpers, related = related[:len(helpers):len(helpers)], related[len(helpers):]
	out.SameWork, out.Nearby = related[:len(same):len(same)], related[len(same):]
	return out, nil
}

// startersOf are the sessions above row in the ledger, the outermost first and the nearest
// maxStarters of them. It ends at one that is gone, and before one that it already has.
func (s *Server) startersOf(row store.Session) ([]store.Session, error) {
	var chain []store.Session
	seen := map[string]bool{row.ID: true}
	for id := row.ParentSessionID; id != "" && !seen[id] && len(chain) < maxStarters; {
		one, err := s.cfg.Store.GetSession(id)
		if errors.Is(err, store.ErrNotFound) {
			break
		}
		if err != nil {
			return nil, err
		}
		seen[id] = true
		chain, id = append(chain, one), one.ParentSessionID
	}
	slices.Reverse(chain)
	return chain, nil
}

// sameWork are those of the rows that are about the ticket of row, and then those of its epic.
func sameWork(row store.Session, rows []store.Session, rules overview.Rules) []store.Session {
	view := overview.New(nil, rules)
	// The same key in another space is another ticket.
	type place struct{ space, key string }
	of := func(one store.Session) (ticket, epic place) {
		key, home := view.About(one)
		// A ticket that has no epic can be one itself.
		return place{home.Space, key}, place{home.Space, cmp.Or(home.Epic.Key, key)}
	}
	ticket, epic := of(row)
	if ticket.key == "" {
		return nil
	}
	var same, near []store.Session
	for _, one := range rows {
		switch other, otherEpic := of(one); {
		case other == ticket:
			same = append(same, one)
		case otherEpic == epic:
			near = append(near, one)
		}
	}
	return append(same, near...)
}

func (s *Server) related(rows []store.Session) ([]Related, error) {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	runs, err := s.cfg.Store.LastRuns(ids)
	if err != nil {
		return nil, err
	}
	out := make([]Related, 0, len(rows))
	for _, row := range rows {
		exited := false
		if row.State == store.StateRunning {
			if exited, err = s.cfg.Supervisor.AgentEnded(row.ID); err != nil {
				log.Printf("api: session %s: %v", row.ID, err)
			}
		}
		out = append(out, Related{ID: row.ID, Name: overview.Name(row), Agent: row.Agent, Harness: row.Harness, State: row.State,
			AgentExited: exited, CreatedAt: row.CreatedAt, End: toEnd(runs[row.ID].End)})
	}
	return out, nil
}

func (s *Server) ticketOf(row store.Session) *ticketHead {
	key, home := overview.New([]store.Session{row}, s.rules()).About(row)
	if key == "" {
		return nil
	}
	return &ticketHead{Key: key, Title: home.Ticket.Title, Project: home.Project, Board: home.Board, URL: home.Ticket.URL}
}
