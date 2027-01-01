package daemon

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/jira"
	"github.com/engeloded/helmyard/internal/overview"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tasks"
	"github.com/engeloded/helmyard/internal/tracker"
	"github.com/engeloded/helmyard/internal/tracker/builtin"
	"github.com/engeloded/helmyard/internal/tracker/github"
	"github.com/engeloded/helmyard/internal/tracker/jiracloud"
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

const jiraCacheFile = "jira-cache.json"

// tasks sets up what reads the tickets. With tasks off there is nothing of it, also no file
// of an earlier run, and the token is never read.
func (d *Daemon) tasks(opts Options) (tracker.Source, error) {
	file := filepath.Join(d.dataDir, jiraCacheFile)
	t := opts.Config.Tasks
	if err := jira.RemoveLeftovers(d.dataDir); err != nil {
		return nil, fmt.Errorf("daemon: remove leftovers of the cache of the tickets: %w", err)
	}
	if t.Mode != config.TasksJira {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("daemon: remove the cache of the tickets: %w", err)
		}
	}
	switch t.Mode {
	case config.TasksOff:
		return nil, nil
	case config.TasksGitHub:
		program := func() (string, error) { return d.supervisor.Program("gh") }
		return &github.Source{Client: &github.Client{Program: program, Env: d.supervisor.ProgramEnv, Dir: d.dataDir}, Repos: t.Boards, Write: t.Write}, nil
	case config.TasksBuiltin:
		if opts.Tasks == nil {
			return nil, errors.New("daemon: this program is without the ticket engine that tasks.mode: builtin needs")
		}
		engine := &builtin.Engine{Start: opts.Tasks.Start, Env: d.supervisor.ProgramEnv, Dir: d.dataDir}
		return &builtin.Source{Engine: engine, Settings: tasks.SettingsDir(opts.Tasks.ConfigDir)}, nil
	}
	d.jira = jira.NewCache(jira.Options{
		Site: t.Site, CloudID: t.CloudID, Email: t.Email, JQL: t.MyTickets, Token: t.Token.Read,
		Keys: d.ticketKeys, File: file, Transport: opts.JiraTransport,
	})
	return &jiracloud.Source{Cache: d.jira, Site: t.Site, Projects: t.Boards, Write: t.Write}, nil
}

// ticketKeys are the keys that sessions are about, those of the newest first.
func (d *Daemon) ticketKeys() ([]string, error) {
	rows, err := d.store.ListSessions(store.Filter{}, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	view := overview.New(rows, d.rules)
	var keys []string
	for _, row := range rows {
		if key := view.Ticket(row); view.IsTicket(key) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}
