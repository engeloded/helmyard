package daemon

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/builtin"
	"github.com/engeloded/sessionbay/internal/tracker/github"
	"github.com/engeloded/sessionbay/internal/tracker/jiracloud"
)

// taskEngine is the ticket engine for the setup, nil where it cannot be installed. It looks for Python as a session
// does, since a service can have a shorter path.
func taskEngine(engine *tasks.Tasks, uid int, program func(string) (string, error)) func(io.Writer) *tasks.Tasks {
	if engine == nil || uid == 0 {
		return nil
	}
	return func(out io.Writer) *tasks.Tasks {
		own := *engine
		own.Out, own.LookPath = out, program
		return &own
	}
}

// leftBoards says whether a board is of a project that the file gives another source, or none. Such a board is not
// sent to Git. One of a project about which the file says nothing is: it may be used on the command line alone.
func leftBoards(c *config.Config) func(root string) bool {
	all := []tracker.Project{}
	for _, name := range c.ProjectOrder {
		one := tracker.Project{Name: name, Folder: c.Projects[name].Folder, Folders: c.Projects[name].Folders}
		if c.Projects[name].Tasks.Mode == config.TasksBuiltin {
			one.Source = &builtin.Source{} // never asked: of two projects with one folder, this one counts
		}
		all = append(all, one)
	}
	projects := tracker.NewProjects(all)
	return func(root string) bool {
		of, isBuiltin := projects.Of(root)
		return !isBuiltin && of.Name != "" && slices.Contains(c.Given, "projects."+of.Name+".tasks.mode")
	}
}

// jiraCaches are the files with what each project's Jira said last, also the one of an older version.
const jiraCaches = "jira-cache*.json"

// jiraCacheFile is the project's own. A name can hold what no file name can.
func jiraCacheFile(project string) string {
	return fmt.Sprintf("jira-cache-%x.json", sha256.Sum256([]byte(project)))
}

// tasks sets up what reads the tickets of each project, nil if none has any. Of a project without there is
// nothing, also no file of an earlier run, and its token is never read.
func (d *Daemon) tasks(opts Options) (*tracker.Projects, error) {
	if err := jira.RemoveLeftovers(d.dataDir); err != nil {
		return nil, fmt.Errorf("daemon: remove leftovers of the cache of the tickets: %w", err)
	}
	var out *tracker.Projects
	all, keep := []tracker.Project{}, []string{}
	for _, name := range opts.Config.ProjectOrder {
		p := opts.Config.Projects[name]
		one := tracker.Project{Name: name, Folder: p.Folder, Folders: p.Folders, Pattern: p.Tasks.Pattern}
		// Asked only once all projects are known.
		owns := func(folder string) bool { of, ok := out.Of(folder); return ok && of.Name == name }
		switch p.Tasks.Mode {
		case config.TasksGitHub:
			one.Source = d.github(p.Tasks)
		case config.TasksBuiltin:
			if opts.Tasks == nil {
				return nil, fmt.Errorf("daemon: this program is without the ticket engine that projects.%s.tasks.mode: builtin needs", name)
			}
			engine := &builtin.Engine{Start: opts.Tasks.Start, Env: d.supervisor.ProgramEnv, Dir: d.dataDir}
			one.Source = &builtin.Source{Engine: engine, Settings: tasks.SettingsDir(opts.Tasks.ConfigDir), Owns: owns}
		case config.TasksJira:
			file := jiraCacheFile(name)
			keep = append(keep, file)
			one.Source = d.jiraOf(opts, p.Tasks, filepath.Join(d.dataDir, file), d.sessionKeys(func() *tracker.Projects { return out }, name))
		}
		all = append(all, one)
	}
	if err := d.removeCaches(keep); err != nil {
		return nil, err
	}
	if !opts.Config.HasTasks() {
		return nil, nil
	}
	out = tracker.NewProjects(all)
	d.tickets = out
	// A link of an older version has no project. It gets the one that it is shown in now, once, and then
	// stays with it like any other.
	find := out.Finder()
	err := d.store.AdoptTickets(func(row store.Session) string {
		if p, ok := find(row.Cwd); ok && p.IsKey(row.TicketKey) {
			return p.Name
		}
		return ""
	})
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	if err := d.renameGroups(out, opts.Config); err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	return out, nil
}

// tasksProject is the board of SessionBay Tasks to name to a run of the session, "" for none.
func (d *Daemon) tasksProject(ctx context.Context, row store.Session) string {
	p, ok := d.tickets.Of(row.Cwd)
	if !ok {
		return ""
	}
	source, ok := p.Source.(*builtin.Source)
	if !ok {
		return ""
	}
	key := row.TicketKey
	if row.LinkedElsewhere(p.Name) {
		key = ""
	}
	return source.BoardFor(ctx, key, row.Cwd)
}

// renameGroups moves what was reported of a ticket's group to the key that the group has since each project has its own
// tickets. One that more than one project could have stays as it is.
func (d *Daemon) renameGroups(projects *tracker.Projects, c *config.Config) error {
	rows, err := d.store.ListSessions(store.Filter{}, 0, 0)
	if err != nil {
		return err
	}
	view := overview.New(rows, d.rules(projects.Finder()))
	foreign := func(name, key string) bool { return api.ForeignTicket(c, name, key) != "" }
	return d.store.RenameGroups(func(key string) string {
		if to := view.Renamed(key, projects.WithTickets(), foreign); len(to) == 1 {
			return to[0]
		}
		return ""
	})
}

func (d *Daemon) github(t config.Tasks) tracker.Source {
	program := func() (string, error) { return d.supervisor.Program("gh") }
	return &github.Source{Client: &github.Client{Program: program, Env: d.supervisor.ProgramEnv, Dir: d.dataDir}, Repos: t.Boards, Write: t.Write}
}

func (d *Daemon) jiraOf(opts Options, t config.Tasks, file string, keys func() ([]string, error)) tracker.Source {
	cache := jira.NewCache(jira.Options{
		Site: t.Site, CloudID: t.CloudID, Email: t.Email, JQL: t.MyTickets, Token: t.Token.Read,
		Only: onlyOf(t), Keys: keys, File: file, Transport: opts.JiraTransport,
	})
	d.jira = append(d.jira, cache)
	return &jiracloud.Source{Cache: cache, Site: t.Site, Projects: t.Boards, Only: t.OnlyBoards, Write: t.Write}
}

// onlyOf are the projects of Jira that tickets are read of, nil for all.
func onlyOf(t config.Tasks) []string {
	if t.OnlyBoards {
		return t.Boards
	}
	return nil
}

// removeCaches removes what is kept of Jira, but for the files named.
func (d *Daemon) removeCaches(keep []string) error {
	files, err := os.ReadDir(d.dataDir)
	for _, file := range files {
		if ours, _ := filepath.Match(jiraCaches, file.Name()); !ours || slices.Contains(keep, file.Name()) {
			continue
		}
		if gone := os.Remove(filepath.Join(d.dataDir, file.Name())); gone != nil && !errors.Is(gone, fs.ErrNotExist) {
			err = errors.Join(err, gone)
		}
	}
	if err != nil {
		return fmt.Errorf("daemon: remove the cache of the tickets: %w", err)
	}
	return nil
}

// rules arrange the sessions for one pass of one goroutine. find says which project a folder is of, as one Finder of
// that pass does.
func (d *Daemon) rules(find func(string) (tracker.Project, bool)) overview.Rules {
	return overview.RulesFor(d.groupBy, d.pattern, find)
}

// sessionKeys is ticketKeys, looked for only when the ledger changed: a cache asks every second, also while nothing is
// due. Only the goroutine of that cache calls what it returns.
func (d *Daemon) sessionKeys(projects func() *tracker.Projects, name string) func() ([]string, error) {
	var keys []string
	var at uint64
	looked := false
	return func() ([]string, error) {
		// Asked before the sessions are read, so that one written meanwhile is found the next time.
		now := d.store.Writes()
		if looked && now == at {
			return keys, nil
		}
		found, err := d.ticketKeys(projects(), name)
		if err != nil {
			return nil, err
		}
		keys, at, looked = found, now, true
		return keys, nil
	}
}

// ticketKeys are the keys that sessions of the project are about, those of the newest first.
func (d *Daemon) ticketKeys(projects *tracker.Projects, name string) ([]string, error) {
	rows, err := d.store.ListSessions(store.Filter{}, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	find := projects.Finder()
	view := overview.New(rows, d.rules(find))
	var keys []string
	for _, row := range rows {
		p, ok := find(row.Cwd)
		if !ok || p.Name != name || row.LinkedElsewhere(name) {
			continue
		}
		if key := view.Ticket(row); p.IsKey(key) {
			if home, _ := p.Source.Home("", key, row.Cwd); home.Board != "" {
				keys = append(keys, key)
			}
		}
	}
	return keys, nil
}
