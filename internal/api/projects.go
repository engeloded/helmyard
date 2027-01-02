package api

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// ProjectFolder is a project of the configuration, by which the page can filter.
type ProjectFolder struct {
	Name string `json:"name"`
	// Folder is the main one, Folders are the others.
	Folder  string   `json:"folder"`
	Folders []string `json:"folders,omitempty"`
}

func (p ProjectFolder) all() []string { return append([]string{p.Folder}, p.Folders...) }

// projectCache keeps which project a folder belongs to: the list is read far too often to look at
// the files of each session every time.
type projectCache struct{ byFolder sync.Map }

func (s *Server) projectFolders() []ProjectFolder {
	var out []ProjectFolder
	for _, name := range s.cfg.Config.ProjectOrder {
		if p := s.cfg.Config.Projects[name]; p.Folder != "" {
			out = append(out, ProjectFolder{Name: name, Folder: p.Folder, Folders: p.Folders})
		}
	}
	return out
}

// projectPlace is one folder of a project.
type projectPlace struct {
	project string
	// at is the folder without links, and name what tracker.RealFolder calls it: of a linked worktree the same
	// place of its main checkout.
	at, name string
	// tickets says that the project has some.
	tickets bool
}

// projectPlaces are the folders of all projects in the order of the file, and whether all answered in time. One that
// did not is as configured.
func (s *Server) projectPlaces() ([]projectPlace, bool) {
	var places []projectPlace
	var looks []*job[projectPlace]
	for _, project := range s.projectFolders() {
		_, err := s.cfg.Tickets.Named(project.Name)
		// One job for each folder, so that one that hangs holds up no other.
		for _, folder := range project.all() {
			own := filepath.Clean(folder)
			places = append(places, projectPlace{project.Name, own, own, err == nil})
			looks = append(looks, s.looks.places.run(folder, func() projectPlace {
				s.looks.touching(folder)
				return projectPlace{at: filepath.Join(gitview.RealPath(folder)), name: tracker.RealFolder(folder)}
			}))
		}
	}
	all := true
	for i, look := range looks {
		// From its start: one that hangs is not waited for again.
		ctx, cancel := context.WithDeadline(context.Background(), look.since.Add(placeWait))
		found, ok := look.wait(ctx)
		cancel()
		if !ok {
			all = false
			continue
		}
		places[i].at, places[i].name = found.at, found.name
	}
	return places, all
}

// projectOf is the name of the project that cwd belongs to, "" for none: the one with the deepest folder around it. A
// linked worktree belongs where its main checkout does, and where it lies itself only if that is in no project. Of two
// with the same folder, the one with tickets, else the first. So tracker.Projects.Of says too. Only a worktree that is
// the folder of a project has its sessions in that one here, also where another project has the main checkout.
func (s *Server) projectOf(cwd string) string { return s.projectIn(cwd, s.projectPlaces) }

// projectIn is projectOf with the answer of projectPlaces, which it asks for only when it has to.
func (s *Server) projectIn(cwd string, projects func() ([]projectPlace, bool)) string {
	if known, ok := s.finder.byFolder.Load(cwd); ok {
		return known.(string)
	}
	var own, main string
	if filepath.IsAbs(cwd) {
		own, main = filepath.Join(gitview.RealPath(cwd)), gitview.MainPlace(cwd)
	}
	var best projectPlace
	rank := 0
	folders, all := projects()
	for _, place := range []string{main, own} {
		for _, one := range folders {
			// A folder whose checkout has moved away is still around what lies in it.
			if !tracker.Within(place, one.name) {
				if place != own || !tracker.Within(own, one.at) {
					continue
				}
				one.name = one.at
			}
			near := 0
			switch {
			case tracker.Within(own, one.at):
				near = 2
			case tracker.Within(main, one.at):
				near = 1
			case !one.tickets: // the folder is another worktree
				continue
			}
			// A worktree can lie inside the main checkout: then the folder closer to it counts.
			better := cmp.Or(len(one.name)-len(best.name), near-rank, len(one.at)-len(best.at))
			if better > 0 || better == 0 && one.tickets && !best.tickets {
				best, rank = one, near
			}
		}
		if best.project != "" {
			break
		}
	}
	// The folder of one that did not answer may lead elsewhere.
	if all {
		s.finder.byFolder.Store(cwd, best.project)
	}
	return best.project
}

// gatherProjects gives all of a group the project of its lead, the session that the others are the
// helpers of, else of its oldest member.
func gatherProjects(sessions []Live, groups []overview.Group) {
	at := make(map[string]int, len(sessions))
	for i, one := range sessions {
		at[one.ID] = i
	}
	for _, group := range groups {
		var lead *Live
		for _, id := range group.Sessions {
			i, ok := at[id]
			if !ok {
				continue
			}
			if group.Kind == overview.KindParent && group.Key == "parent_session:"+id {
				lead = &sessions[i]
				break
			}
			if lead == nil || cmp.Or(sessions[i].CreatedAt.Compare(lead.CreatedAt), strings.Compare(id, lead.ID)) < 0 {
				lead = &sessions[i]
			}
		}
		if lead == nil {
			continue
		}
		project := lead.Project
		for _, id := range group.Sessions {
			if i, ok := at[id]; ok {
				sessions[i].Project = project
			}
		}
	}
}
