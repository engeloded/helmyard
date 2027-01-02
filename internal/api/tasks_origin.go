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

// originOf stands for where the tickets of a project come from. It is a digest, so it names no site and no login,
// and no token or anything made from one goes into it.
func (s *Server) originOf(ctx context.Context, project tracker.Project) (string, error) {
	var places []string
	if source, ok := project.Source.(tracker.Replaceable); ok {
		var err error
		if places, err = source.Places(ctx); err != nil {
			return "", err
		}
	}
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
		// Its boards are the ones in this folder.
		folder = p.Folder
	}
	// Strings only: it cannot fail.
	from, _ := json.Marshal([]any{t.Mode, t.Site, t.CloudID, t.Email, owners, folder, places})
	sum := sha256.Sum256(from)
	return hex.EncodeToString(sum[:12]), nil
}

// startedFrom is sameSource for the start of a session from a ticket, where an origin need not be said: scripts
// start sessions too. A project that is not there is refused by what follows.
func (s *Server) startedFrom(ctx context.Context, project, origin string) error {
	p, err := s.cfg.Tickets.Named(project)
	if origin == "" || err != nil {
		return nil
	}
	return s.sameSource(ctx, p, origin)
}

// sameSource refuses what was read from another source than the project has now.
func (s *Server) sameSource(ctx context.Context, p tracker.Project, origin string) error {
	now, err := s.originOf(ctx, p)
	if err == nil && origin != now {
		err = errElsewhere
	}
	return err
}
