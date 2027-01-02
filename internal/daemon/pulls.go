package daemon

import (
	"net/url"
	"path/filepath"

	"github.com/engeloded/sessionbay/internal/github"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
)

const pullsCacheFile = "pulls-cache.json"

var pullKinds = map[string]marker.Kind{github.AlertFailed: notifier.PullFailed, github.AlertReady: notifier.PullReady, github.AlertReview: notifier.PullReview}

// pullRequests sets up what reads the user's pull requests with gh. It asks nothing until the user
// turned it on on a page.
func (d *Daemon) pullRequests() (*github.Cache, error) {
	chosen, err := d.store.Preferences(github.Preference)
	if err != nil {
		return nil, err
	}
	return github.NewCache(github.Options{
		Client: &github.Client{
			Program: func() (string, error) { return d.supervisor.Program("gh") },
			Env:     d.supervisor.ProgramEnv, Dir: d.dataDir,
		},
		File: filepath.Join(d.dataDir, pullsCacheFile), On: chosen[github.Preference] == "on",
		Host: d.supervisor.Getenv("GH_HOST"), Alerts: d.pullAlerts,
	}), nil
}

// pullAlerts hands on all that is true of the pull requests now, and takes down the bells of what is
// not true any more.
func (d *Daemon) pullAlerts(alerts []github.Alert) {
	open := make([]notifier.PullAlert, 0, len(alerts))
	keys := map[string]bool{}
	for _, a := range alerts {
		keys[a.Key] = true
		open = append(open, notifier.PullAlert{Old: a.Old, Event: notifier.Event{
			Key: a.Key, Title: a.Title, Name: a.Repo, Message: a.Message, Asks: pullKinds[a.Kind],
			Page: "/pulls?pr=" + url.QueryEscape(a.ID), About: a.ID,
		}})
	}
	d.notifier.ObservePulls(open)
	d.bell.Settle("", func(b notifier.Bell) bool { return !notifier.IsPull(b.Asks) || keys[b.Key] })
}
