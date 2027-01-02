package daemon

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

// What the agents do shows in files, and what the user does in the ledger. A change of either wakes the one
// loop that looks at all sessions; it says nothing by itself. The loop also looks every second, for what no
// file tells and for where files cannot be watched.

const (
	// lookPause is how long after a look the next one waits at least. An agent that writes changes its file
	// many times a second. Where a look takes long, the pause is lookShare times as long as the look.
	lookPause = 150 * time.Millisecond
	lookShare = 4
	// lookSettle is how long a look waits for the rest of what is being written.
	lookSettle = 10 * time.Millisecond
	// longestPause keeps slow looks from being further apart than the tick.
	longestPause = time.Second
)

// afterwards is when Reconcile looks again: a shell's record is written just before tmux closes its
// terminal, and the file of a conversation is there before its first line.
var afterwards = []time.Duration{100 * time.Millisecond, 500 * time.Millisecond}

// waker tells the loops that something changed. Its channels have room for one, as a wake asks for a look
// at everything.
type waker struct {
	files  *fsnotify.Watcher // nil where there is none
	exits  string            // the folder of the exit records
	look   chan struct{}
	settle chan struct{} // for Reconcile

	mu      sync.Mutex // not held while files is called, which can wait for run
	watched map[string]bool
	warned  bool
}

// newWaker makes the folder of the markers, which the first hook would make else, so that it can be watched.
func newWaker(markers, exits string) *waker {
	w := &waker{watched: map[string]bool{}, exits: exits, look: make(chan struct{}, 1), settle: make(chan struct{}, 1)}
	if err := os.MkdirAll(markers, 0o700); err != nil {
		w.warn(err)
		return w
	}
	files, err := fsnotify.NewWatcher()
	if err != nil {
		w.warn(err)
		return w
	}
	w.files = files
	return w
}

// warn says once that files are not watched, or not all.
func (w *waker) warn(err error) {
	if !w.warned {
		w.warned = true
		log.Printf("daemon: warning: files cannot be watched, so changes of the sessions show up to a second later: %v", err)
	}
}

func signal(to chan struct{}) {
	select {
	case to <- struct{}{}:
	default: // it is asked already
	}
}

// want has exactly these files and folders watched. One that is not there is tried again the next time.
// Only one goroutine calls it at a time.
func (w *waker) want(paths map[string]bool) {
	if w.files == nil {
		return
	}
	for _, path := range w.change(paths, false) {
		_ = w.files.Remove(path) // it can be gone
	}
	for _, path := range w.change(paths, true) {
		err := w.files.Add(path)
		if err == nil {
			signal(w.look) // it can have changed since it was looked at
			continue
		}
		w.forget(path)
		if !errors.Is(err, fs.ErrNotExist) {
			w.warn(err)
		}
	}
}

// change notes the paths that are to be added, or those to be removed, and returns them.
func (w *waker) change(paths map[string]bool, add bool) (out []string) {
	from, to := w.watched, paths
	if add {
		from, to = paths, w.watched
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for path := range from {
		if !to[path] {
			out = append(out, path)
		}
	}
	for _, path := range out {
		if add {
			w.watched[path] = true // first, so that an event that it is gone comes after
		} else {
			delete(w.watched, path)
		}
	}
	return out
}

func (w *waker) forget(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.watched, path)
}

// run passes on what the files tell until ctx ends.
func (w *waker) run(ctx context.Context) {
	if w.files == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.files.Events:
			if !ok {
				return
			}
			w.changed(event)
		case err, ok := <-w.files.Errors:
			if !ok {
				return
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				log.Printf("daemon: watching files: %v", err)
			}
			signal(w.look) // what was lost is not known
		}
	}
}

func (w *waker) changed(event fsnotify.Event) {
	if event.Op == fsnotify.Chmod {
		return
	}
	if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
		w.forget(event.Name) // a file that was replaced is watched no more
	}
	// What a file is called while it is written says nothing yet.
	name := filepath.Base(event.Name)
	ext := filepath.Ext(name)
	folder := strings.Trim(name, "0123456789") == "" // in which Codex keeps a day, a month or a year
	if ext != ".json" && ext != ".jsonl" && !folder || strings.HasPrefix(name, ".") {
		return
	}
	// A conversation of Codex. In a new folder it can be there before that is watched.
	began := (folder || ext == ".jsonl") && event.Has(fsnotify.Create)
	if began || filepath.Dir(event.Name) == w.exits && !event.Has(fsnotify.Remove) {
		signal(w.settle)
		for _, later := range afterwards {
			time.AfterFunc(later, func() { signal(w.settle) })
		}
	}
	signal(w.look)
}

func (w *waker) close() error {
	if w.files == nil {
		return nil
	}
	return w.files.Close()
}

// watchedPaths are the files and folders that tell how the sessions stand.
func (d *Daemon) watchedPaths(rows []store.Session) map[string]bool {
	paths := map[string]bool{marker.Dir(d.dataDir): true, d.supervisor.ExitFolder(): true}
	for _, row := range rows {
		if row.State != store.StateRunning {
			continue
		}
		switch dir := d.supervisor.ConfigDir(row); row.Harness {
		case store.HarnessClaude:
			paths[harness.ClaudeSessions(dir)] = true
		case store.HarnessCodex:
			paths[harness.CodexDay(dir, time.Now())] = true
		}
	}
	for _, file := range d.pauses.files {
		paths[file.path] = true
	}
	for _, file := range d.activity.codex {
		if file.path != "" {
			paths[file.path] = true
		}
	}
	return paths
}

// watchSessions looks at the sessions whenever something changed, and now and then.
func (d *Daemon) watchSessions(ctx context.Context) {
	said := ""
	d.wake.loop(ctx, d.store.Changed(), func() time.Duration {
		said = logged(ctx, "watcher", said, d.observe)
		return d.lookAgain
	})
}

// loop calls look at once for the first change after a rest, and once for all that change within a pause. look
// returns how soon it wants to be called again although nothing changes, zero for no such need.
func (w *waker) loop(ctx context.Context, changed <-chan struct{}, look func() time.Duration) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	var pause, soon time.Duration
	ended := time.Now()
	for {
		var again <-chan time.Time
		if soon > 0 {
			again = time.After(soon)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-again:
		case <-w.look:
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(lookSettle, pause-time.Since(ended))):
		}
		// What came until now is seen by this look.
		drain(w.look)
		drain(changed)
		began := time.Now()
		soon = look()
		ended = time.Now()
		pause = pauseAfter(ended.Sub(began))
	}
}

// pauseAfter is how long nobody looks after a look that took so long.
func pauseAfter(took time.Duration) time.Duration {
	return min(max(lookPause, lookShare*took), longestPause)
}

func drain(from <-chan struct{}) {
	select {
	case <-from:
	default:
	}
}

// logged does the work and logs an error, or a panic, unless it is the one that was said last. It returns
// what to say last the next time.
func logged(ctx context.Context, name, last string, do func(context.Context) error) string {
	said := ""
	if err := guard.Do(name, func() error { return do(ctx) }); err != nil && ctx.Err() == nil {
		said = err.Error()
	}
	if said != "" && said != last {
		log.Printf("%s: %s", name, said)
	}
	return said
}
