package api

import (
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

var errElsewhere = tracker.Fail(tracker.Unsupported, "The tickets of this project now come from somewhere else. Load the page again.")

// originOf stands for where the tickets of a project come from. It is a digest, so it names no site and no login,
// and no token or anything made from one goes into it.
func (s *Server) originOf(project string) string {
	p := s.cfg.Config.Projects[project]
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
	from, _ := json.Marshal([]any{t.Mode, t.Site, t.CloudID, t.Email, owners, folder})
	sum := sha256.Sum256(from)
	return hex.EncodeToString(sum[:12])
}
