package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
)

var (
	// restartWait bounds how long the daemon has to come back after a change: a daemon that stops may
	// first wait 70 s for what it still does. After restartSlow the user is told to wait, and
	// restartEvery is how often the daemon is asked.
	restartWait  = 90 * time.Second
	undoWait     = 50 * time.Second // longer than the daemon tries
	restartSlow  = 10 * time.Second
	restartEvery = 250 * time.Millisecond
)

// remoteChange is the daemon's answer to a change that it took.
type remoteChange struct {
	Restarting bool      `json:"restarting"`
	StartedAt  time.Time `json:"started_at"`
	// How says what the user does by hand, when the daemon cannot restart itself.
	How string `json:"how"`
}

// applied waits for the restart of a change, if there is one, and says whether it is in force now.
func (c *call) applied(changed remoteChange) (bool, error) {
	if !changed.Restarting {
		if changed.How != "" {
			fmt.Fprintf(c.stdout, "This is not in force yet: %s\n", plain(changed.How))
			return false, nil
		}
		return true, nil
	}
	fmt.Fprintln(c.stdout, "SessionBay restarts. Your sessions keep running.")
	if err := c.waitForRestart(changed.StartedAt); err != nil {
		return false, err
	}
	fmt.Fprintln(c.stdout, "SessionBay is back.")
	return true, nil
}

// waitForRestart asks until a daemon answers that started at another time than the one that was asked
// to restart.
func (c *call) waitForRestart(before time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), restartWait)
	defer cancel()
	slow := time.After(restartSlow)
	for {
		if started, err := startedAt(ctx); err == nil && !started.Equal(before) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the change is saved, but SessionBay did not come back within %s; sessionbay doctor says what is wrong: %w",
				restartWait, errTimeout)
		case <-slow:
			fmt.Fprintln(c.stdout, "This takes longer than usual: SessionBay finishes what it is doing first.")
		case <-time.After(restartEvery):
		}
	}
}

func startedAt(ctx context.Context) (time.Time, error) {
	daemon, err := toDaemon()
	if err != nil {
		return time.Time{}, err
	}
	raw, err := daemon.Do(ctx, http.MethodGet, "/api/remote", nil)
	if err != nil {
		return time.Time{}, err
	}
	var got api.RemoteStatus
	return got.StartedAt, json.Unmarshal(raw, &got)
}
