package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// readTimeout bounds a look at tickets. The page asks again.
const readTimeout = 50 * time.Second

// originTimeout is how long the list of the projects waits to hear where their tickets come from.
const originTimeout = 2 * time.Second

// tasksTable are the routes of the tickets. A key can hold a slash and a number sign, so project, board
// and key are parameters. A page of docs/tasks-contract.md describes the types.
func (s *Server) tasksTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/tasks/projects": s.taskProjects,
		"GET /api/tasks":          s.taskBoards,
		"GET /api/tasks/tickets":  s.taskList,
		"GET /api/tasks/ticket":   s.taskRead,
		"GET /api/tasks/history":  s.taskHistory,
		"POST /api/tasks/create":  s.taskCreate,
		"POST /api/tasks/change":  s.taskChange,
		"POST /api/tasks/look":    s.taskLook,
		"POST /api/tasks/apply":   s.taskApply,
		"POST /api/tasks/comment": s.taskComment,
		"POST /api/tasks/started": s.taskStarted,
	}
}

// listed is a ticket with what this machine has for it.
type listed struct {
	tracker.Ticket
	Sessions []string       `json:"session_ids"`
	Actions  []actionChoice `json:"actions"`
}

type listing struct {
	tracker.Listing
	Items []listed `json:"items"`
}

type opened struct {
	tracker.Detail
	Sessions []string       `json:"session_ids"`
	Actions  []actionChoice `json:"actions"`
}

// writeTrackerError answers with the source's own words, which are made for the user. A refused
// login of the source is not one of SessionBay, so it is never 401.
func writeTrackerError(w http.ResponseWriter, r *http.Request, err error) {
	var known *tracker.Error
	if !errors.As(err, &known) {
		log.Printf("api: %s: %v", r.Pattern, err)
	}
	e := tracker.As(err)
	status := http.StatusBadGateway
	switch e.Reason {
	case tracker.Invalid:
		status = http.StatusBadRequest
	case tracker.NotFound:
		status = http.StatusNotFound
	case tracker.Unsupported, tracker.Forbidden, tracker.NotSetUp, tracker.Elsewhere:
		status = http.StatusConflict
	case tracker.Limited:
		status = http.StatusTooManyRequests
	case tracker.Timeout:
		status = http.StatusGatewayTimeout
	}
	writeJSON(w, status, apiError{Error: e.Message, Reason: string(e.Reason), Unsure: e.Unsure})
}

// answer writes what a look at the tickets gave.
func answer[T any](w http.ResponseWriter, r *http.Request, look func(context.Context) (T, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	out, err := look(ctx)
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

type taskProject struct {
	Name   string        `json:"name"`
	Folder string        `json:"folder"`
	Source tracker.About `json:"source"`
	// Origin is what a write of one of its tickets sends back. It is empty where the source did not say in time where its
	// boards are. Every write is refused until the page has read the boards, which come with it.
	Origin string `json:"origin"`
}

// taskProjects are the projects with tickets. No ticket is asked for.
func (s *Server) taskProjects(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), originTimeout)
	defer cancel()
	projects := s.cfg.Tickets.WithTickets()
	out := make([]taskProject, len(projects))
	origins := make([]chan string, len(projects))
	// All at the same time, so that a source that hangs holds up no other one.
	for i, p := range projects {
		out[i] = taskProject{Name: p.Name, Folder: p.Folder, Source: p.Source.About()}
		origins[i] = make(chan string, 1)
		go func() {
			// One that cannot say where its boards are gives none: reading its boards says why.
			origin, _ := s.originOf(ctx, p)
			origins[i] <- origin
		}()
	}
	for i, origin := range origins {
		// Also for a source that does not heed the end of its time.
		select {
		case out[i].Origin = <-origin:
		case <-ctx.Done():
			// Both can be ready, and what was told is not to be lost.
			select {
			case out[i].Origin = <-origin:
			default:
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

// look answers with what was found in the project that the request names.
func look[T any](s *Server, w http.ResponseWriter, r *http.Request, find func(context.Context, tracker.Project) (T, error)) {
	answer(w, r, func(ctx context.Context) (out T, err error) {
		p, err := s.cfg.Tickets.Named(r.URL.Query().Get("project"))
		if err != nil {
			return out, err
		}
		return find(ctx, p)
	})
}

func (s *Server) taskBoards(w http.ResponseWriter, r *http.Request) {
	look(s, w, r, func(ctx context.Context, p tracker.Project) (any, error) {
		// First: boards that are replaced meanwhile are then told with the old origin, which refuses.
		origin, err := s.originOf(ctx, p)
		if err != nil {
			return nil, err
		}
		boards, err := p.Tickets().Boards(ctx)
		return map[string]any{"source": p.Source.About(), "origin": origin, "boards": boards}, err
	})
}

func (s *Server) taskList(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	board := query.Get("board")
	q := tracker.Query{Closed: query.Get("closed") == "true", Text: query.Get("q"), Fresh: query.Get("fresh") == "true"}
	look(s, w, r, func(ctx context.Context, p tracker.Project) (listing, error) {
		found, err := p.Tickets().List(ctx, board, q)
		if err != nil {
			return listing{}, err
		}
		here, err := s.sessionsOn(p, board)
		if err != nil {
			return listing{}, err
		}
		if q.Text == "" {
			found.Items = here.withTheirs(found.Items)
		}
		out := listing{Listing: found, Items: make([]listed, 0, len(found.Items))}
		for _, t := range found.Items {
			out.Items = append(out.Items, listed{t, here.of(t.Key), s.actionsFor(p, board, t)})
		}
		return out, nil
	})
}

func (s *Server) taskRead(w http.ResponseWriter, r *http.Request) {
	board, key := r.URL.Query().Get("board"), r.URL.Query().Get("key")
	look(s, w, r, func(ctx context.Context, p tracker.Project) (opened, error) {
		detail, err := p.Tickets().Read(ctx, board, key)
		if err != nil {
			return opened{}, err
		}
		here, err := s.sessionsOn(p, board)
		return opened{detail, here.of(detail.Key), s.actionsFor(p, board, detail.Ticket)}, err
	})
}

func (s *Server) taskHistory(w http.ResponseWriter, r *http.Request) {
	look(s, w, r, func(ctx context.Context, p tracker.Project) (tracker.History, error) {
		return p.Tickets().History(ctx, r.URL.Query().Get("board"), r.URL.Query().Get("key"))
	})
}

// inProject is the part of a body that says whose tickets are meant.
type inProject struct {
	Project string `json:"project"`
	// Origin is what the project had when its tickets were read.
	Origin string `json:"origin"`
}

func (b inProject) of() inProject { return b }

// changeTickets reads the body, lets do change something in the project that it names, and answers
// with what it says.
func changeTickets[B interface{ of() inProject }](s *Server, w http.ResponseWriter, r *http.Request, do func(context.Context, tracker.Project, B) (any, error)) {
	var body B
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	var out any
	p, err := s.cfg.Tickets.Named(body.of().Project)
	if err == nil {
		err = s.sameSource(ctx, p, body.of().Origin)
	}
	if err == nil {
		out, err = do(ctx, p, body)
	}
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type createBody struct {
	inProject
	Board string `json:"board"`
	// Operation tells a request that comes again from a second one.
	Operation string `json:"operation"`
	tracker.New
}

func (s *Server) taskCreate(w http.ResponseWriter, r *http.Request) {
	changeTickets(s, w, r, func(ctx context.Context, p tracker.Project, b createBody) (any, error) {
		act := func() (any, error) { return p.Tickets().Create(ctx, b.Board, b.New) }
		if b.Operation == "" {
			return act()
		}
		return s.operations.once(ctx, r.Pattern, b, act)
	})
}

// changeIn is a change as it comes in. A single value has to say both From and To: one that is left
// out is not an empty one, which would clear a text.
type changeIn struct {
	tracker.Change
	From *string `json:"from"`
	To   *string `json:"to"`
}

func (c changeIn) change() (tracker.Change, error) {
	if c.Add == "" && c.Remove == "" && (c.From == nil || c.To == nil) {
		return c.Change, tracker.Fail(tracker.Invalid, "A change needs from and to, or add or remove.")
	}
	if c.From != nil {
		c.Change.From = *c.From
	}
	if c.To != nil {
		c.Change.To = *c.To
	}
	return c.Change, nil
}

type changeBody struct {
	inProject
	Board     string     `json:"board"`
	Changes   []changeIn `json:"changes"`
	Confirmed []string   `json:"confirmed"`
}

func (s *Server) taskChange(w http.ResponseWriter, r *http.Request) {
	changeTickets(s, w, r, func(ctx context.Context, p tracker.Project, b changeBody) (any, error) {
		changes := make([]tracker.Change, 0, len(b.Changes))
		for _, in := range b.Changes {
			c, err := in.change()
			if err != nil {
				return nil, err
			}
			changes = append(changes, c)
		}
		outcomes, err := p.Tickets().Change(ctx, b.Board, changes, b.Confirmed)
		return map[string]any{"outcomes": outcomes}, err
	})
}

type lookBody struct {
	inProject
	Board string `json:"board"`
	tracker.Plan
}

// taskLook tells what a plan would do, and changes nothing.
func (s *Server) taskLook(w http.ResponseWriter, r *http.Request) {
	var b lookBody
	if readBody(w, r, &b) {
		answer(w, r, func(ctx context.Context) (tracker.Look, error) {
			p, err := s.cfg.Tickets.Named(b.Project)
			if err != nil {
				return tracker.Look{}, err
			}
			return p.Tickets().Look(ctx, b.Board, b.Plan)
		})
	}
}

type applyBody struct {
	lookBody
	Code string `json:"code"`
}

func (s *Server) taskApply(w http.ResponseWriter, r *http.Request) {
	changeTickets(s, w, r, func(ctx context.Context, p tracker.Project, b applyBody) (any, error) {
		return p.Tickets().Apply(ctx, b.Board, b.Plan, b.Code)
	})
}

type commentBody struct {
	inProject
	Board string `json:"board"`
	Key   string `json:"key"`
	Text  string `json:"text"`
	// Operation tells a request that comes again from a second one.
	Operation string `json:"operation"`
}

func (s *Server) taskComment(w http.ResponseWriter, r *http.Request) {
	changeTickets(s, w, r, func(ctx context.Context, p tracker.Project, b commentBody) (any, error) {
		act := func() (any, error) { return map[string]any{}, p.Tickets().Comment(ctx, b.Board, b.Key, b.Text) }
		if b.Operation == "" {
			return act()
		}
		return s.operations.once(ctx, r.Pattern, b, act)
	})
}

// actionsFor are the actions for the ticket. The prompt of one takes only what the project's
// pattern finds, so other keys have none.
func (s *Server) actionsFor(p tracker.Project, board string, t tracker.Ticket) []actionChoice {
	if !p.IsKey(t.Key) {
		return []actionChoice{}
	}
	return choices(s.cfg.Config.Actions, []string{p.Name, board}, t.Key, &t)
}

// onBoard are the sessions that have not ended, by the ticket of one board that each is about.
type onBoard struct {
	ids map[string][]string
	// theirs are the tickets that have their page on this board, and the epics of those.
	theirs []tracker.Ticket
}

func (o onBoard) of(key string) []string { return append([]string{}, o.ids[key]...) }

// withTheirs adds the tickets of sessions that the list does not have, such as one that is not
// the user's own.
func (o onBoard) withTheirs(items []tracker.Ticket) []tracker.Ticket {
	there := make(map[string]bool, len(items))
	for _, t := range items {
		there[t.Key] = true
	}
	items = slices.Clip(items)
	for _, t := range o.theirs {
		if !there[t.Key] {
			there[t.Key] = true
			items = append(items, t)
		}
	}
	return items
}

func (s *Server) sessionsOn(p tracker.Project, board string) (onBoard, error) {
	out := onBoard{ids: map[string][]string{}}
	rows, view, err := s.view()
	if err != nil {
		return out, err
	}
	find := s.cfg.Tickets.Finder()
	for _, row := range rows {
		// No source hears of a key of another project.
		if of, _ := find(row.Cwd); row.State == store.StateDead || of.Name != p.Name || row.LinkedElsewhere(p.Name) {
			continue
		}
		key, home := view.About(row)
		if key == "" {
			continue
		}
		// Where all boards share one space, the ticket is on whichever shows it.
		if on, _ := p.Home(board, key, ""); on.Space != home.Space {
			continue
		}
		out.ids[key] = append(out.ids[key], row.ID)
		if home.Board != board || home.Ticket.Key == "" {
			continue
		}
		out.theirs = append(out.theirs, home.Ticket)
		if epic := home.Epic.Key; epic != "" {
			if above, _ := p.Home(board, epic, ""); above.Ticket.Key != "" {
				out.theirs = append(out.theirs, above.Ticket)
			}
		}
	}
	return out, nil
}
