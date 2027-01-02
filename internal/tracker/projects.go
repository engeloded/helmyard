package tracker

import (
	"context"
	"regexp"
	"time"
)

// Project is the folders of one project of the configuration with the source of its tickets.
type Project struct {
	// Folder is the main one, Folders are the others.
	Name, Folder string
	Folders      []string
	// Source is nil for a project without tickets.
	Source Source
	// Pattern finds the keys of its tickets in the names of its sessions.
	Pattern *regexp.Regexp

	reals []string
}

// Replaceable is a source whose boards can be replaced by others of the same name.
type Replaceable interface {
	// Places says where each board is, by its ID. One whose place cannot be told is left out.
	Places(ctx context.Context) (map[string]string, error)
}

// Tickets is the project's source, held to what its boards declare. Source has it as it is, for what only some sources can.
func (p Project) Tickets() Guard { return Guard{p.Source} }

// IsKey reports that the whole text is the key of a ticket, as the project's tickets have them.
func (p Project) IsKey(text string) bool {
	return p.Pattern != nil && text != "" && p.Pattern.FindString(text) == text
}

// Home is Source.Home for this project. Its space is the project's own, so that the same key in
// two projects is never taken for one ticket, and its folder is never outside the project.
func (p Project) Home(board, key, folder string) (Home, bool) {
	home, ok := p.Source.Home(board, key, folder)
	home.Project = p.Name
	if home.Space = p.Name + "/" + home.Space; home.Space == p.Name+"/" {
		home.Space = p.Name
	}
	if home.Folder == "" && home.Board != "" {
		home.Folder = p.Folder
	}
	return home, ok
}

// Projects are all projects of the configuration, also those without tickets: one of them can be
// inside another, whose tickets are not its own. A nil one has no project.
type Projects struct {
	all   []Project
	roots []string
}

// NewProjects takes them in the order of the file.
func NewProjects(all []Project) *Projects {
	p := &Projects{all: make([]Project, len(all))}
	for i, one := range all {
		one.reals = nil
		for _, folder := range append([]string{one.Folder}, one.Folders...) {
			if folder != "" {
				one.reals = append(one.reals, RealFolder(folder))
			}
		}
		p.all[i] = one
		p.roots = append(p.roots, one.reals...)
	}
	return p
}

// WithTickets are the projects that have a source.
func (p *Projects) WithTickets() []Project {
	out := []Project{}
	if p == nil {
		return out
	}
	for _, one := range p.all {
		if one.Source != nil {
			out = append(out, one)
		}
	}
	return out
}

// Named is the project of that name, if it has tickets.
func (p *Projects) Named(name string) (Project, error) {
	for _, one := range p.WithTickets() {
		if one.Name == name {
			return one, nil
		}
	}
	if name == "" {
		return Project{}, Fail(Invalid, "Say which project is meant.")
	}
	return Project{}, Fail(NotFound, "There is no such project with tickets.")
}

// Of is the project that a session in the folder belongs to, if it has tickets: the one with the deepest
// folder around it. Of two with the same folder, the one with tickets, else the first. A linked worktree
// belongs where its main one does. internal/api's projectIn answers the same.
func (p *Projects) Of(folder string) (Project, bool) {
	if p == nil || folder == "" {
		return Project{}, false
	}
	folder = resolved(folder)
	// A worktree whose main one is in no project is where it lies.
	for _, place := range []string{InMain(folder, p.roots...), folder} {
		var of Project
		depth := 0
		for _, one := range p.all {
			for _, real := range one.reals {
				if Within(place, real) && (len(real) > depth || len(real) == depth && of.Source == nil && one.Source != nil) {
					of, depth = one, len(real)
				}
			}
		}
		if depth > 0 {
			return of, of.Source != nil
		}
	}
	return Project{}, false
}

// Finder is Of for one look at many sessions: each folder is looked at once.
func (p *Projects) Finder() func(folder string) (Project, bool) {
	known := map[string]Project{}
	return func(folder string) (Project, bool) {
		of, ok := known[folder]
		if !ok {
			of, _ = p.Of(folder)
			known[folder] = of
		}
		return of, of.Source != nil
	}
}

// Changed moves whenever a list of some project may have changed.
func (p *Projects) Changed() (at time.Time) {
	for _, one := range p.WithTickets() {
		if changed := one.Source.Changed(); changed.After(at) {
			at = changed
		}
	}
	return at
}
