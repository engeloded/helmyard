package builtin

import (
	"context"
	"fmt"
	"hash/fnv"
	"io/fs"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// lookEvery is how often the names of sessions look for changes.
const lookEvery = time.Minute

// Source is the boards of SessionBay Tasks on this machine.
type Source struct {
	Engine *Engine
	// Settings is the folder with a settings file for each project.
	Settings string
	// Owns says whether a board with this root is one of the project; nil takes all. A board whose
	// root is not known is nobody's.
	Owns func(root string) bool

	listing  sync.Mutex // held while the projects are asked for
	mu       sync.Mutex
	projects []project
	roots    []string // of every board on this machine, also those of other projects
	stamped  string
	boards   map[string]*kept
	// good has each project as it was when its settings could be read last. It belongs to listing.
	good    map[string]project
	looked  time.Time
	changed time.Time
}

// kept is the last answer for one board.
type kept struct {
	asking  sync.Mutex
	stamp   string
	board   *snapshot
	at      time.Time
	problem *tracker.Problem
}

// About names the source.
func (s *Source) About() tracker.About {
	return tracker.About{ID: "builtin", Name: "SessionBay Tasks", Note: "Boards on this machine, in the folders of the project.",
		None: "Make one with: `sessionbay taskctl project add NAME --root FOLDER --prefix KEY`, where FOLDER is one of the project's folders or one in it."}
}

// Changed moves whenever a list may have changed.
func (s *Source) Changed() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// known returns the projects, asked for anew when a settings file changed.
func (s *Source) known(ctx context.Context) ([]project, error) {
	s.listing.Lock()
	defer s.listing.Unlock()
	sum := fnv.New64a()
	stampFolder(s.Settings, func(path string, info fs.FileInfo) {
		fmt.Fprintf(sum, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
	})
	stamp := fmt.Sprintf("%x", sum.Sum64())
	s.mu.Lock()
	projects, same := s.projects, s.stamped == stamp
	s.mu.Unlock()
	if same {
		return projects, nil
	}
	projects = nil
	if err := s.Engine.ask(ctx, "", nil, &projects, "project", "list"); err != nil {
		return nil, err
	}
	projects = s.asLastKnown(projects)
	var roots []string
	for _, p := range projects {
		if p.Root != "" {
			roots = append(roots, p.Root)
		}
	}
	// One with an error stays, so that the page can say what is wrong with it.
	projects = slices.DeleteFunc(projects, func(p project) bool { return s.Owns != nil && (p.Root == "" || !s.Owns(p.Root)) })
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects, s.roots, s.stamped, s.changed = projects, roots, stamp, time.Now().UTC()
	return projects, nil
}

// asLastKnown gives a project whose settings cannot be read now the folder and the place that it had: a slip in the file
// moves no board. Only known calls it.
func (s *Source) asLastKnown(projects []project) []project {
	good := map[string]project{}
	for i, p := range projects {
		if last, ok := s.good[p.Name]; ok && p.Error != nil {
			projects[i].Root, projects[i].Board = last.Root, last.Board
			good[p.Name] = last
		}
		if p.Error == nil {
			good[p.Name] = p
		}
	}
	s.good = good
	return projects
}

// Places are the boards with where each is kept: a restored database is another one, beside the old. It runs the engine
// only when a settings file changed.
func (s *Source) Places(ctx context.Context) (map[string]string, error) {
	if s.Engine == nil {
		return nil, nil
	}
	projects, err := s.known(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(projects))
	for _, p := range projects {
		if p.Board != "" {
			out[p.Name] = p.Board
		}
	}
	return out, nil
}

func (s *Source) kept(name string) *kept {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boards == nil {
		s.boards = map[string]*kept{}
	}
	if s.boards[name] == nil {
		s.boards[name] = &kept{}
	}
	return s.boards[name]
}

// Boards are the projects.
func (s *Source) Boards(ctx context.Context) ([]tracker.Board, error) {
	projects, err := s.known(ctx)
	if err != nil {
		return nil, err
	}
	out := []tracker.Board{}
	for _, p := range projects {
		b := tracker.Board{ID: p.Name, Name: p.Name, Parent: "Epic", Statuses: statuses, Settings: true, Can: tracker.Can{
			Create: true, Closed: true, Search: true, Merge: true, Split: true, Order: true, Bulk: tracker.Together,
			History: p.Backend == "sqlite", // that of files is in their repository
		}}
		if p.Error != nil {
			b.Problem = tracker.Clean(*p.Error, tracker.MaxTitle)
		}
		k := s.kept(p.Name)
		s.mu.Lock()
		board := k.board
		s.mu.Unlock()
		b.Fields = board.fields()
		out = append(out, b)
	}
	return out, nil
}

func (s *Source) project(ctx context.Context, board string) (project, error) {
	projects, err := s.known(ctx)
	if err != nil {
		return project{}, err
	}
	i := slices.IndexFunc(projects, func(p project) bool { return p.Name == board && p.Error == nil })
	if i < 0 {
		return project{}, tracker.Fail(tracker.NotFound, "There is no such board.")
	}
	return projects[i], nil
}

// look returns the board as it is now. The engine runs only when a file of the board changed.
func (s *Source) look(ctx context.Context, p project, fresh bool) (*snapshot, *kept, error) {
	k := s.kept(p.Name)
	k.asking.Lock()
	defer k.asking.Unlock()
	stamp := p.stamp() // before the read, so that a change during it is seen the next time
	s.mu.Lock()
	stamp += " " + s.stamped // the settings say how labels and components are read
	board, same := k.board, k.stamp == stamp && k.problem == nil
	s.mu.Unlock()
	if board != nil && same && !fresh {
		return board, k, nil
	}
	next := &snapshot{}
	err := s.Engine.ask(ctx, p.Name, nil, next, "board-snapshot", "--no-text")
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if err != nil {
		e, since := tracker.As(err), &now
		if k.problem != nil {
			since = k.problem.Since
		} else {
			s.changed = now
		}
		k.problem = &tracker.Problem{Reason: e.Reason, Message: e.Message, Since: since}
		return k.board, k, err
	}
	next.index()
	k.board, k.stamp, k.at, k.problem, s.changed = next, stamp, now, nil, now
	return next, k, nil
}

// List gives the board out of the last answer, unless it changed.
func (s *Source) List(ctx context.Context, board string, q tracker.Query) (tracker.Listing, error) {
	p, err := s.project(ctx, board)
	if err != nil {
		return tracker.Listing{}, err
	}
	snap, k, err := s.look(ctx, p, q.Fresh)
	if snap == nil {
		return tracker.Listing{}, err
	}
	s.mu.Lock()
	at := k.at
	out := tracker.Listing{Items: []tracker.Ticket{}, FetchedAt: &at, Problem: k.problem}
	s.mu.Unlock()
	var found map[string]bool
	if q.Text != "" {
		var hits []struct {
			ID string `json:"id"`
		}
		// "--" ends the options, as the text can begin with a dash.
		if err := s.Engine.ask(ctx, p.Name, nil, &hits, "search", "--", q.Text); err != nil {
			return tracker.Listing{}, err
		}
		found = map[string]bool{}
		for _, hit := range hits {
			found[hit.ID] = true
		}
	}
	for i := range snap.Tickets {
		w := &snap.Tickets[i]
		if !q.Closed && stateOf(w.Status).Closed() || found != nil && !found[w.ID] {
			continue
		}
		out.Items = append(out.Items, snap.ticket(w))
	}
	return out, nil
}

// Read gives the ticket with its text.
func (s *Source) Read(ctx context.Context, board, key string) (tracker.Detail, error) {
	p, err := s.project(ctx, board)
	if err != nil {
		return tracker.Detail{}, err
	}
	if !p.has(key) {
		return tracker.Detail{}, tracker.Fail(tracker.NotFound, "That ticket is not on this board.")
	}
	full, err := s.readFull(ctx, p, key)
	if err != nil {
		return tracker.Detail{}, err
	}
	snap, _, err := s.look(ctx, p, false)
	if snap == nil {
		return tracker.Detail{}, err
	}
	d := tracker.Detail{
		Ticket: snap.ticket(&full.wireTicket), Text: tracker.Prose(full.Text), Members: []tracker.Ref{}, DependsOn: []tracker.Ref{}, Blocks: []tracker.Ref{},
		ReplacedBy: []tracker.Ref{}, Moves: moves(full.Status), Editable: []string{}, Comments: []tracker.Comment{}, Related: snap.related(p, full.Related),
	}
	edited(&d, &full)
	if d.Parent != "" {
		epic := snap.ref(d.Parent)
		d.Epic = &epic
	}
	for _, member := range snap.Members[key] {
		d.Members = append(d.Members, snap.ref(member))
	}
	for _, place := range full.ReplacedBy {
		d.ReplacedBy = append(d.ReplacedBy, snap.ref(place))
	}
	for _, entry := range full.DependsOn {
		i := slices.IndexFunc(snap.Edges, func(e edge) bool { return e.From == key && e.Entry == entry })
		if i < 0 {
			d.DependsOn = append(d.DependsOn, tracker.Ref{Title: tracker.Clean(entry, tracker.MaxTitle), Entry: entry})
			continue
		}
		on := snap.ref(snap.Edges[i].To)
		if entry != on.Key {
			on.Entry = entry
		}
		d.DependsOn = append(d.DependsOn, on)
	}
	for _, e := range snap.Edges {
		if e.To == key && !slices.ContainsFunc(d.Blocks, func(r tracker.Ref) bool { return r.Key == e.From }) {
			d.Blocks = append(d.Blocks, snap.ref(e.From))
		}
	}
	return d, nil
}

// edited says what can be changed on the ticket, and what an editor begins with.
func edited(d *tracker.Detail, w *full) {
	d.Exact = map[string]string{}
	for _, f := range (*snapshot)(nil).fields() {
		exact, shown := w.exact(f.ID), ""
		switch {
		case f.ID == tracker.FieldText:
			if !w.Editable || d.Text != w.Text {
				continue
			}
		case f.ID == tracker.FieldStatus && len(d.Moves) == 0:
			continue
		case f.Kind == tracker.Line:
			if shown = tracker.Clean(exact, tracker.MaxTitle); !tracker.Editable(exact) {
				continue
			}
			if exact != shown {
				d.Exact[f.ID] = exact
			}
		}
		d.Editable = append(d.Editable, f.ID)
	}
	if related := tracker.Clean(w.exact(fieldRelated), tracker.MaxTitle); related != "" {
		d.Extra[fieldRelated] = []string{related}
		noteSeen(&d.Ticket, fieldRelated, w.exact(fieldRelated), related)
	}
}

// Comment is nothing that these boards have.
func (s *Source) Comment(context.Context, string, string, string) error {
	return tracker.Fail(tracker.Unsupported, "Tickets of SessionBay Tasks have no comments.")
}

// Home finds the project by its board, or as the one whose folder holds the session's, the
// deepest if several do. A session in another folder of the project, such as a sibling repository, is
// about the one board that has keys of that form. A key of another project's form is none of its tickets.
func (s *Source) Home(board, key, folder string) (tracker.Home, bool) {
	s.lookSometimes()
	if board == "" {
		var roots []string
		s.mu.Lock()
		for _, p := range s.projects {
			roots = append(roots, p.Root)
		}
		s.mu.Unlock()
		folder = tracker.InMain(folder, roots...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var of *project
	for i := range s.projects {
		p := &s.projects[i]
		switch {
		case p.Error != nil || board != "" && p.Name != board || board == "" && !tracker.Within(folder, p.Root):
		case of == nil || len(p.Root) > len(of.Root):
			of = p
		}
	}
	if board == "" && folder != "" && (of == nil || !of.has(key)) {
		of = s.onlyWith(key)
	}
	if of == nil || !of.has(key) {
		return tracker.Home{}, false
	}
	home := tracker.Home{Board: of.Name, Space: of.Name, Folder: of.Root}
	k := s.boards[of.Name]
	if k == nil || k.board == nil {
		return home, false
	}
	w := k.board.byKey[key]
	if w == nil {
		home.Missing = true
		return home, true
	}
	home.Ticket = k.board.ticket(w)
	switch {
	case home.Ticket.Parent != "":
		home.Epic = k.board.ref(home.Ticket.Parent)
	case home.Ticket.IsEpic:
		home.Epic = k.board.ref(key) // it is in the group of its own tickets
	}
	return home, true
}

// onlyWith is the one board that has keys of that form, nil if none or several do: never a guess. One whose settings
// cannot be read now counts if it could be it. The caller holds mu.
func (s *Source) onlyWith(key string) *project {
	var of *project
	for i := range s.projects {
		p := &s.projects[i]
		if !p.has(key) && (p.Error == nil || p.Prefix != "") {
			continue
		}
		if of != nil || p.Error != nil {
			return nil
		}
		of = p
	}
	return of
}

// BoardFor is the board to name to a session whose folder is in no board's, so that taskctl there finds the one that
// is meant: that of its ticket, else the only one. "" to name none, which also a folder of a board gets: the engine
// finds that itself.
func (s *Source) BoardFor(ctx context.Context, key, folder string) string {
	projects, err := s.known(ctx)
	if err != nil {
		return ""
	}
	s.mu.Lock()
	roots := s.roots
	s.mu.Unlock()
	real := tracker.RealFolder(folder)
	if slices.ContainsFunc(roots, func(root string) bool {
		return tracker.Within(folder, root) || tracker.Within(real, tracker.RealFolder(root))
	}) {
		return ""
	}
	if home, _ := s.Home("", key, folder); home.Board != "" {
		return home.Board
	}
	if len(projects) == 1 && projects[0].Error == nil {
		return projects[0].Name
	}
	return ""
}

// lookSometimes has the boards looked at in the background, so that the names of sessions follow.
func (s *Source) lookSometimes() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.looked) < lookEvery {
		return
	}
	s.looked = time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), engineTimeout)
		defer cancel()
		projects, err := s.known(ctx)
		if err != nil {
			return
		}
		for _, p := range projects {
			if p.Error == nil {
				_, _, _ = s.look(ctx, p, false) // its problem is kept for the page
			}
		}
	}()
}
