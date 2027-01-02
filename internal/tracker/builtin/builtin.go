package builtin

import (
	"context"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

	listing  sync.Mutex // held while the projects are asked for
	mu       sync.Mutex
	projects []project
	stamped  string
	boards   map[string]*kept
	looked   time.Time
	changed  time.Time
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
	return tracker.About{ID: "builtin", Name: "SessionBay Tasks", Note: "Boards on this machine, one for each project.",
		None: "Make one with: sessionbay taskctl project add NAME --root FOLDER --prefix KEY"}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects, s.stamped, s.changed = projects, stamp, time.Now().UTC()
	return projects, nil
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

const readOnly = "Boards of SessionBay Tasks can only be read here so far. Change them with \"sessionbay taskctl\"."

// whyNot says how a board could be changed here.
func (p project) whyNot() string {
	if p.Backend == "sqlite" {
		return readOnly
	}
	return fmt.Sprintf("This board is in files, and can only be read here. \"sessionbay taskctl project import %s\" moves it into a database.", p.Name)
}

// Boards are the projects.
func (s *Source) Boards(ctx context.Context) ([]tracker.Board, error) {
	projects, err := s.known(ctx)
	if err != nil {
		return nil, err
	}
	out := []tracker.Board{}
	for _, p := range projects {
		b := tracker.Board{ID: p.Name, Name: p.Name, Parent: "Epic", Statuses: statuses, WhyNot: p.whyNot(), Settings: true,
			Can: tracker.Can{Closed: true, Search: true}}
		if p.Error != nil {
			b.Problem = tracker.Clean(*p.Error, tracker.MaxTitle)
		}
		k := s.kept(p.Name)
		s.mu.Lock()
		board := k.board
		s.mu.Unlock()
		b.Fields = board.fields(false)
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
	var full struct {
		wireTicket
		Text     string `json:"text"`
		Editable bool   `json:"text_editable"`
	}
	if err := s.Engine.ask(ctx, p.Name, nil, &full, "read", "--parts", "--", key); err != nil {
		return tracker.Detail{}, err
	}
	snap, _, err := s.look(ctx, p, false)
	if snap == nil {
		return tracker.Detail{}, err
	}
	d := tracker.Detail{
		Ticket: snap.ticket(&full.wireTicket), Text: tracker.Prose(full.Text), Members: []tracker.Ref{}, DependsOn: []tracker.Ref{}, Blocks: []tracker.Ref{},
		ReplacedBy: []tracker.Ref{}, Moves: []tracker.Status{}, Editable: []string{}, Comments: []tracker.Comment{}, Related: snap.related(p, full.Related),
	}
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

func notYet() error { return tracker.Fail(tracker.Unsupported, readOnly) }

// History is not kept yet.
func (s *Source) History(context.Context, string, string) (tracker.History, error) {
	return tracker.History{}, notYet()
}

// Create is not offered yet.
func (s *Source) Create(context.Context, string, tracker.New) (tracker.Made, error) {
	return tracker.Made{}, notYet()
}

// Change is not offered yet.
func (s *Source) Change(context.Context, string, []tracker.Change, []string) ([]tracker.Outcome, error) {
	return nil, notYet()
}

// Comment is nothing that these boards have.
func (s *Source) Comment(context.Context, string, string, string) error {
	return tracker.Fail(tracker.Unsupported, "Tickets of SessionBay Tasks have no comments.")
}

// Home finds the project by its board, or as the one whose folder holds the session's, the
// deepest if several do. A key of another project's form is none of its tickets.
func (s *Source) Home(board, key, folder string) (tracker.Home, bool) {
	s.lookSometimes()
	if board == "" {
		folder = inMain(folder)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var of *project
	for i := range s.projects {
		p := &s.projects[i]
		switch {
		case p.Error != nil || board != "" && p.Name != board || board == "" && !within(folder, p.Root):
		case of == nil || len(p.Root) > len(of.Root):
			of = p
		}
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

// inMain is where a folder of a linked git worktree is in the main one, so that it belongs to the
// same project. Every other folder stays as it is.
func inMain(folder string) string {
	for dir := filepath.Clean(folder); filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		info, err := os.Lstat(git)
		if err == nil && info.Mode().IsRegular() && info.Size() < 1<<12 {
			raw, _ := os.ReadFile(git)
			at, isLink := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
			main, _, isWorktree := strings.Cut(at, "/.git/worktrees/")
			if rel, err := filepath.Rel(dir, folder); isLink && isWorktree && filepath.IsAbs(main) && err == nil {
				return filepath.Join(main, rel)
			}
		}
		if err == nil || dir == filepath.Dir(dir) {
			break
		}
	}
	return folder
}

func within(folder, root string) bool {
	if folder == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, folder)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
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
