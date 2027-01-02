package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// A write names a project, a board and a key. The same three can mean another ticket once the configuration gives
// the project another source, so a page also sends back where its tickets came from when it read them.

var errElsewhere = tracker.Fail(tracker.Elsewhere, "The tickets of this project now come from somewhere else. Nothing was written.")

var errNoBoard = tracker.Fail(tracker.NotSetUp, "This board is gone, or its settings cannot be read now. Nothing was written.")

// originOf stands for where the tickets of a project come from, as the configuration says it. It asks no source. It is a
// digest, so it names no site and no login, and no token or anything made from one goes into it.
func (s *Server) originOf(project tracker.Project) string {
	p := s.cfg.Config.Projects[project.Name]
	t := p.Tasks
	var owners []string
	folder := ""
	switch t.Mode {
	case config.TasksGitHub:
		for _, repo := range t.Boards {
			owner, _, _ := strings.Cut(repo, "/")
			owners = append(owners, strings.ToLower(owner))
		}
		slices.Sort(owners)
		owners = slices.Compact(owners)
	case config.TasksBuiltin:
		// Its boards are the ones in this folder. The main one alone: adding another folder must not
		// make open pages and drafts invalid.
		folder = p.Folder
	}
	// Strings only: it cannot fail.
	from, _ := json.Marshal([]any{t.Mode, t.Site, t.CloudID, t.Email, owners, folder})
	return digestOf(from)
}

func digestOf(from []byte) string {
	sum := sha256.Sum256(from)
	return hex.EncodeToString(sum[:12])
}

// boardOrigins gives the origin of each board by its ID: the project's, and where the board is if it can be replaced. So
// what happens to one board changes no other. One whose place cannot be told has the project's alone.
func (s *Server) boardOrigins(ctx context.Context, p tracker.Project) (func(board string) string, error) {
	of := s.originOf(p)
	source, ok := p.Source.(tracker.Replaceable)
	if !ok {
		return func(string) string { return of }, nil
	}
	places, err := source.Places(ctx)
	if err != nil {
		return nil, err
	}
	return func(board string) string {
		if place := places[board]; place != "" {
			return of + digestOf([]byte(place))
		}
		return of
	}, nil
}

// startedFrom is sameSource for the start of a session from a ticket, where an origin need not be said: scripts
// start sessions too. A project that is not there is refused by what follows.
func (s *Server) startedFrom(ctx context.Context, project, board, origin string) error {
	p, err := s.cfg.Tickets.Named(project)
	if origin == "" || err != nil {
		return nil
	}
	return s.sameSource(ctx, p, board, origin)
}

// sameSource refuses what was read from another source than the board has now.
func (s *Server) sameSource(ctx context.Context, p tracker.Project, board, origin string) error {
	origins, err := s.boardOrigins(ctx, p)
	if err != nil {
		return err
	}
	of, now := s.originOf(p), origins(board)
	switch {
	case origin == now:
		return nil
	case now == of && strings.HasPrefix(origin, of):
		return errNoBoard // nobody knows whether it is another one
	}
	return errElsewhere
}
