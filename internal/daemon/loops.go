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

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	namesEvery    = 5 * time.Second
	pruneEvery    = time.Hour
	publishEvery  = 5 * time.Minute
	headerTimeout = 10 * time.Second
	drainTimeout  = 5 * time.Second
	// joinTimeout outlasts an attempt of recovery, which is finished before the end.
	joinTimeout = 70 * time.Second
	// learnEvery is how long the first question of a new Codex can go unnoticed: it is told once the
	// session's conversation is known.
	learnEvery = 2 * time.Second
)

// Most of what these look for wakes them: see wake.go.
var (
	reconcileEvery = 10 * time.Second
	watchEvery     = time.Second
)

var (
	// remoteEvery is how soon an address that was made public is closed.
	remoteEvery = 2 * time.Minute
	// remoteSoon is how soon tailscale is asked again after a start, while the address is closed until it answers.
	remoteSoon = 10 * time.Second
)

// Run serves and looks after the sessions until ctx ends, and then closes the daemon.
func (d *Daemon) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{Handler: guard.Handler(d.api.Handler()), ReadHeaderTimeout: headerTimeout}
	servers := []*http.Server{server}
	served := make(chan error, len(d.listeners)+2)
	for _, listener := range d.listeners {
		go func() { served <- server.Serve(listener) }()
	}

	if tunnel := d.api.TunnelHandler(); tunnel != nil {
		// Without it the address does not lead here, and everything else goes on.
		if listener, err := remote.ListenTunnel(d.dataDir); err != nil {
			log.Printf("daemon: warning: the tunnel of the remote access cannot reach SessionBay: %v", err)
		} else {
			through := &http.Server{Handler: guard.Handler(tunnel), ReadHeaderTimeout: headerTimeout}
			servers = append(servers, through)
			go func() { served <- through.Serve(listener) }()
		}
	}

	var work sync.WaitGroup
	work.Go(func() { d.supervisor.AskLoginAgain(ctx) })
	if d.missing != "" {
		work.Go(func() {
			guard.Keep(ctx, "waiting for the address", func(ctx context.Context) {
				d.awaitAddress(ctx, func(l net.Listener) { go func() { served <- server.Serve(l) }() })
			})
		})
	}
	work.Go(func() {
		if err := guard.Do("recovery", func() error { return d.recovery.Run(ctx) }); err != nil && ctx.Err() == nil {
			log.Printf("recovery: %v", err)
		}
	})
	work.Go(func() { everyOr(ctx, reconcileEvery, d.wake.settle, "reconcile", d.supervisor.Reconcile) })
	work.Go(func() { every(ctx, learnEvery, "conversations", d.supervisor.LearnConversations) })
	work.Go(func() { guard.Keep(ctx, "watching files", d.wake.run) })
	work.Go(func() { guard.Keep(ctx, "watcher", d.watchSessions) })
	// A loop of its own: an agent's program that is slow to rename holds nothing else up.
	work.Go(func() { everyOr(ctx, namesEvery, d.supervisor.NamesChanged(), "names", d.supervisor.SyncNames) })
	work.Go(func() { every(ctx, temporaryEvery, "temporary sessions", d.stopTemporaries) })
	work.Go(func() { guard.Keep(ctx, "notifier", d.notifier.Run) })
	work.Go(func() { guard.Keep(ctx, "mail", d.mail.Run) })
	work.Go(func() { d.servers.Run(ctx) })
	work.Go(func() { guard.Keep(ctx, "remote access", d.watchRemote) })
	if d.updates != nil {
		work.Go(func() { guard.Keep(ctx, "updates", d.updates.Run) })
	}
	if d.editorReleases != nil {
		work.Go(func() { guard.Keep(ctx, "editor releases", d.editorReleases.Run) })
	}
	// A loop of its own: nothing of the sessions waits for GitHub.
	work.Go(func() { guard.Keep(ctx, "pull requests", d.pulls.Run) })
	// A loop of its own: nothing of the sessions waits for Jira.
	for _, cache := range d.jira {
		work.Go(func() { guard.Keep(ctx, "jira", cache.Run) })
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
	return errors.Join(failed, d.shutdown(servers, &work))
}

// watchRemote looks at once, and often until there is an answer: at a start of the machine tailscale can come later.
func (d *Daemon) watchRemote(ctx context.Context) {
	if err := d.api.WatchRemote(ctx); err != nil {
		log.Printf("remote access: %v", err)
	}
	for d.api.RemoteIsUnknown() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(remoteSoon):
		}
		_ = d.api.WatchRemote(ctx) // the page has the warning
	}
	every(ctx, remoteEvery, "remote access", d.api.WatchRemote)
}

// observe reads the markers and tells the notifier what waits, and now and then removes the
// old ones. Only one goroutine calls it at a time.
func (d *Daemon) observe(ctx context.Context) error {
	d.lookAgain = 0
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
		ended := false
		err = guard.Do("looking whether an agent runs", func() (err error) { ended, err = d.supervisor.AgentEnded(row.ID); return err })
		if err != nil && !guard.IsCrash(err) { // the others are looked at all the same
			log.Printf("session %s: whether its agent runs: %v", row.ID, err)
		}
		runs = append(runs, run)
		sessions = append(sessions, watcher.Session{ID: row.ID, Conversation: row.ConversationID, Cwd: row.Cwd, ConfigDir: d.supervisor.ConfigDir(row), RunStarted: run.StartedAt, Ended: ended})
	}
	// The notifier names each wait's ticket, which a session can have without being started
	// for one.
	view := overview.New(rows, d.rules(d.tickets.Finder()))
	for i := range rows {
		rows[i].TicketKey = view.Ticket(rows[i])
	}
	d.claudes.begin(rows)
	d.background.begin(ctx, rows)
	snapshot := d.watcher.Refresh(sessions)
	d.lookAgain = snapshot.LookAgain
	d.asked.set(snapshot)
	starting, unread := d.startups.look(ctx, d.supervisor.StartScreen, rows, runs, snapshot)
	snapshot.Asks = append(withoutEnds(snapshot.Asks, starting), starting...)
	snapshot = d.pauses.look(d.supervisor.TranscriptPath, rows, runs, snapshot)
	d.temporaries.set(rows, snapshot) // also what the user has seen is done
	// Scripts are told what waits, whoever has looked: a finished turn stands until the session goes on.
	noted := d.signals.note(d.store, snapshot)
	// Without what has been seen, a question is still told: the last that was read stands in.
	seen, unseen := d.store.SeenTurns()
	if unseen == nil {
		d.seen = seen
	}
	snapshot = d.activity.look(rows, runs, snapshot, d.seen)
	unmarked := d.unmarkWorking(rows)
	if d.claudes.left(rows) {
		signal(d.wake.settle) // which finds the conversation that it is in now
	}
	d.wake.want(d.watchedPaths(rows))
	d.notifier.Observe(snapshot, rows)
	if err := errors.Join(noted, unseen, unmarked); err != nil {
		return err
	}
	if err := d.api.Refresh(snapshot.Unparseable); err != nil {
		return err
	}
	if now := time.Now(); now.Sub(d.pruned) >= pruneEvery {
		d.watcher.Prune(sessions)
		d.prunePhotos(now)
		d.api.CloseOldLogins()
		if err := d.store.PruneSignals(now.Add(-keepSignals)); err != nil {
			return err
		}
		d.pruned = now
	}
	return unread
}

// unmarkWorking takes the mark "unread" from the sessions whose agent is seen to work: the user has used
// them since. A standing that is only held from before says nothing of that, nor does what was left running.
func (d *Daemon) unmarkWorking(rows []store.Session) error {
	now, held, left := d.activity.now(), d.activity.heldNow(), d.activity.leftNow()
	var failed []error
	for _, row := range rows {
		mark := d.seen[row.ID]
		if mark.Unread && mark.ConversationID == row.ConversationID && now[row.ID] == watcher.Working && !held[row.ID] && !left[row.ID] {
			failed = append(failed, d.store.ClearUnread(row.ID, row.ConversationID))
		}
	}
	return errors.Join(failed...)
}

// withoutEnds drops that a turn ended in a session whose terminal asks something now, and a dialog of which
// only the agent's status tells: it is the same.
func withoutEnds(asks, inTerminal []watcher.Ask) []watcher.Ask {
	return slices.DeleteFunc(slices.Clone(asks), func(ask watcher.Ask) bool {
		return (ask.Asks == marker.Message || ask.Unexplained) && ask.SessionID != "" &&
			slices.ContainsFunc(inTerminal, func(now watcher.Ask) bool { return now.SessionID == ask.SessionID })
	})
}

// shutdown expects the loops' context to have ended. From here nothing new is started, and
// what was is waited for.
func (d *Daemon) shutdown(servers []*http.Server, work *sync.WaitGroup) error {
	d.api.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
	defer cancel()
	for _, server := range servers {
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("daemon: requests were cut off: %v", err)
		}
	}
	done := make(chan struct{})
	go func() { work.Wait(); d.api.Wait(); d.notifier.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(joinTimeout):
		log.Print("daemon: ending although a start of a session is still under way")
	}
	return errors.Join(appdir.RemoveInfo(d.dataDir), d.Close())
}

// every does the work now and then until ctx ends. An error is logged when it changes, not
// each time, and a panic is one.
func every(ctx context.Context, pause time.Duration, name string, do func(context.Context) error) {
	repeat(ctx, pause, nil, name, false, do)
}

// atOnceAndEvery does it the first time without a pause.
func atOnceAndEvery(ctx context.Context, pause time.Duration, name string, do func(context.Context) error) {
	repeat(ctx, pause, nil, name, true, do)
}

// everyOr is every that also does the work when wake asks for it.
func everyOr(ctx context.Context, pause time.Duration, wake <-chan struct{}, name string, do func(context.Context) error) {
	repeat(ctx, pause, wake, name, false, do)
}

func repeat(ctx context.Context, pause time.Duration, wake <-chan struct{}, name string, now bool, do func(context.Context) error) {
	tick := time.NewTicker(pause)
	defer tick.Stop()
	last := ""
	if now && ctx.Err() == nil {
		last = logged(ctx, name, last, do)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-wake:
		}
		if ctx.Err() != nil {
			return // both were ready
		}
		last = logged(ctx, name, last, do)
	}
}
