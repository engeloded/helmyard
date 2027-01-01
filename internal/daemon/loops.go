package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/appdir"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/overview"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/watcher"
)

const (
	reconcileEvery = 10 * time.Second
	watchEvery     = time.Second
	pruneEvery     = time.Hour
	publishEvery   = 5 * time.Minute
	headerTimeout  = 10 * time.Second
	drainTimeout   = 5 * time.Second
	// joinTimeout outlasts an attempt of recovery, which is finished before the end.
	joinTimeout = 70 * time.Second
)

// Run serves and looks after the sessions until ctx ends, and then closes the daemon.
func (d *Daemon) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{Handler: d.api.Handler(), ReadHeaderTimeout: headerTimeout}
	served := make(chan error, len(d.listeners)+1)
	for _, listener := range d.listeners {
		go func() { served <- server.Serve(listener) }()
	}

	var work sync.WaitGroup
	if d.missing != "" {
		work.Go(func() {
			d.awaitAddress(ctx, func(l net.Listener) { go func() { served <- server.Serve(l) }() })
		})
	}
	work.Go(func() {
		if err := d.recovery.Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("recovery: %v", err)
		}
	})
	work.Go(func() { every(ctx, reconcileEvery, "reconcile", d.supervisor.Reconcile) })
	work.Go(func() { every(ctx, watchEvery, "watcher", d.observe) })
	work.Go(func() { d.notifier.Run(ctx) })
	work.Go(func() { d.mail.Run(ctx) })
	if d.updates != nil {
		work.Go(func() { d.updates.Run(ctx) })
	}
	// A loop of its own: nothing of the sessions waits for Jira.
	for _, cache := range d.jira {
		work.Go(func() { cache.Run(ctx) })
	}

	// Boards of tickets that are published. What waited while no daemon ran goes first.
	if d.publisher != nil {
		work.Go(func() { atOnceAndEvery(ctx, publishEvery, "tasks", d.publisher.Look) })
	}

	var failed error
	select {
	case <-ctx.Done():
	case err := <-served:
		failed = fmt.Errorf("daemon: serve: %w", err)
		cancel()
	}
	return errors.Join(failed, d.shutdown(server, &work))
}

// observe reads the markers and tells the notifier what waits, and now and then removes the
// old ones. Only one goroutine calls it at a time.
func (d *Daemon) observe(ctx context.Context) error {
	rows, err := d.store.ListSessions(store.Filter{States: []store.State{store.StatePending, store.StateRunning, store.StateStopping}}, 0, 0)
	if err != nil {
		return err
	}
	sessions := make([]watcher.Session, 0, len(rows))
	runs := make([]store.Run, 0, len(rows))
	for _, row := range rows {
		run, err := d.store.LatestRun(row.ID)
		if err != nil {
			return err
		}
		ended, err := d.supervisor.AgentEnded(row.ID)
		if err != nil { // the others are looked at all the same
			log.Printf("session %s: whether its agent runs: %v", row.ID, err)
		}
		runs = append(runs, run)
		sessions = append(sessions, watcher.Session{ID: row.ID, Conversation: row.ConversationID, RunStarted: run.StartedAt, Ended: ended})
	}
	// The notifier names each wait's ticket, which a session can have without being started
	// for one.
	view := overview.New(rows, d.rules)
	for i := range rows {
		rows[i].TicketKey = view.Ticket(rows[i])
	}
	snapshot := d.watcher.Refresh(sessions)
	d.asked.set(snapshot)
	starting, unread := d.startups.look(ctx, d.supervisor.StartScreen, rows, runs, snapshot)
	snapshot.Asks = append(withoutEnds(snapshot.Asks, starting), starting...)
	snapshot = d.pauses.look(d.supervisor.TranscriptPath, rows, runs, snapshot)
	d.notifier.Observe(snapshot, rows)
	if err := d.signals.note(d.store, snapshot); err != nil {
		return err
	}
	if err := d.api.Refresh(snapshot.Unparseable); err != nil {
		return err
	}
	if now := time.Now(); now.Sub(d.pruned) >= pruneEvery {
		d.watcher.Prune(sessions)
		d.prunePhotos(now)
		if err := d.store.PruneSignals(now.Add(-keepSignals)); err != nil {
			return err
		}
		d.pruned = now
	}
	return unread
}

// withoutEnds drops that a turn ended in a session whose terminal asks something now.
func withoutEnds(asks, inTerminal []watcher.Ask) []watcher.Ask {
	return slices.DeleteFunc(slices.Clone(asks), func(ask watcher.Ask) bool {
		return ask.Asks == marker.Message && ask.SessionID != "" &&
			slices.ContainsFunc(inTerminal, func(now watcher.Ask) bool { return now.SessionID == ask.SessionID })
	})
}

// shutdown expects the loops' context to have ended. From here nothing new is started, and
// what was is waited for.
func (d *Daemon) shutdown(server *http.Server, work *sync.WaitGroup) error {
	d.api.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("daemon: requests were cut off: %v", err)
	}
	done := make(chan struct{})
	go func() { work.Wait(); d.api.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(joinTimeout):
		log.Print("daemon: ending although a start of a session is still under way")
	}
	return errors.Join(appdir.RemoveInfo(d.dataDir), d.Close())
}

// every does the work now and then until ctx ends. An error is logged when it changes, not
// each time.
func every(ctx context.Context, pause time.Duration, name string, do func(context.Context) error) {
	repeat(ctx, pause, name, false, do)
}

// atOnceAndEvery does it the first time without a pause.
func atOnceAndEvery(ctx context.Context, pause time.Duration, name string, do func(context.Context) error) {
	repeat(ctx, pause, name, true, do)
}

func repeat(ctx context.Context, pause time.Duration, name string, now bool, do func(context.Context) error) {
	tick := time.NewTicker(pause)
	defer tick.Stop()
	last := ""
	attempt := func() {
		said := ""
		if err := do(ctx); err != nil && ctx.Err() == nil {
			said = err.Error()
		}
		if said != "" && said != last {
			log.Printf("%s: %s", name, said)
		}
		last = said
	}
	if now && ctx.Err() == nil {
		attempt()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if ctx.Err() != nil {
			return // both were ready
		}
		attempt()
	}
}
