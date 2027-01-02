package daemon

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

const jiraCacheFile = "jira-cache.json"

// tasks sets up what reads the tickets. With tasks off there is nothing of it, also no file
// of an earlier run, and the token is never read.
func (d *Daemon) tasks(opts Options) (api.Tickets, error) {
	file := filepath.Join(d.dataDir, jiraCacheFile)
	t := opts.Config.Tasks
	if err := jira.RemoveLeftovers(d.dataDir); err != nil {
		return nil, fmt.Errorf("daemon: remove leftovers of the cache of the tickets: %w", err)
	}
	if t.Mode != config.TasksJira {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("daemon: remove the cache of the tickets: %w", err)
		}
		return nil, nil
	}
	d.jira = jira.NewCache(jira.Options{
		Site: t.Site, CloudID: t.CloudID, Email: t.Email, JQL: t.MyTickets, Token: t.Token.Read,
		Keys: d.ticketKeys, File: file, Transport: opts.JiraTransport,
	})
	return d.jira, nil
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
