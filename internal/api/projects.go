package api

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/overview"
)

// ProjectFolder is a project of the configuration, by which the page can filter.
type ProjectFolder struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
}

// projectCache keeps which project a folder belongs to: the list is read far too often to look at
// the files of each session every time.
type projectCache struct{ byFolder sync.Map }

func (s *Server) projectFolders() []ProjectFolder {
	var out []ProjectFolder
	for _, name := range s.cfg.Config.ProjectOrder {
		if folder := s.cfg.Config.Projects[name].Folder; folder != "" {
			out = append(out, ProjectFolder{Name: name, Folder: folder})
		}
	}
	return out
}

// projectPlaces are the projects with their folders free of links, and whether all answered in time.
// One that did not has its folder as configured.
func (s *Server) projectPlaces() ([]ProjectFolder, bool) {
	projects := s.projectFolders()
	looks := make([]*job[string], len(projects))
	for i, project := range projects {
		looks[i] = s.looks.places.run(project.Folder, func() string {
			s.looks.touching(project.Folder)
			return filepath.Join(gitview.RealPath(project.Folder))
		})
	}
	places, all := make([]ProjectFolder, len(projects)), true
	for i, project := range projects {
		// From its start: one that hangs is not waited for again.
		ctx, cancel := context.WithDeadline(context.Background(), looks[i].since.Add(placeWait))
		folder, ok := looks[i].wait(ctx)
		cancel()
		if !ok {
			folder, all = filepath.Clean(project.Folder), false
		}
		places[i] = ProjectFolder{Name: project.Name, Folder: folder}
	}
	return places, all
}

// projectOf is the name of the project that cwd belongs to, "" for none: the one whose folder holds
// it, or holds the same place of the main checkout when cwd is in a worktree. The deepest folder wins.
func (s *Server) projectOf(cwd string) string { return s.projectIn(cwd, s.projectPlaces) }

// projectIn is projectOf with the answer of projectPlaces, which it asks for only when it has to.
func (s *Server) projectIn(cwd string, projects func() ([]ProjectFolder, bool)) string {
	if known, ok := s.finder.byFolder.Load(cwd); ok {
		return known.(string)
	}
	var places []string
	if filepath.IsAbs(cwd) {
		places = []string{filepath.Join(gitview.RealPath(cwd))}
		if main := gitview.MainPlace(cwd); main != "" {
			places = append(places, main)
		}
	}
	name, depth := "", 0
	folders, all := projects()
	for _, project := range folders {
		for _, place := range places {
			below, err := filepath.Rel(project.Folder, place)
			if err == nil && below != ".." && !strings.HasPrefix(below, ".."+string(filepath.Separator)) && len(project.Folder) > depth {
				name, depth = project.Name, len(project.Folder)
			}
		}
	}
	// The folder of one that did not answer may lead elsewhere.
	if all {
		s.finder.byFolder.Store(cwd, name)
	}
	return name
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
