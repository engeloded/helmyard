package update

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

const (
	// FirstCheck is the delay before background release discovery.
	FirstCheck = 20 * time.Second
	// CheckEvery is the interval between successful checks.
	CheckEvery = 6 * time.Hour
	// RetryAfter is the interval after a failed check.
	RetryAfter = time.Hour
	// StepEvery is short, since a timer stands still while a laptop sleeps.
	StepEvery = time.Minute
)

var (
	// ErrNotOffered means that the version is not the one that was found.
	ErrNotOffered = errors.New("another version is offered by now: look again")
	// ErrByHand is around the reason why the app cannot update itself.
	ErrByHand = errors.New("SessionBay cannot update itself here")
)

// Options is what a Watcher needs.
type Options struct {
	// Current is the version that runs, which is a release.
	Current string
	// Check looks for new releases now and then. Without it only the user's own question is asked.
	Check   bool
	Source  Source
	DataDir string
	// Ready says why the app cannot update itself, and what the user can do.
	Ready func(ctx context.Context) error
	// Launch starts an update to a version as a process that outlives this one, and calls ended once
	// that is over.
	Launch func(version string, ended func(error)) error
}

// Watcher looks for a newer release and starts the update that the user approved.
type Watcher struct {
	o   Options
	now func() time.Time

	asking sync.Mutex // one question at a time
	mu     sync.Mutex
	status Status
	due    time.Time
	// begun is the update that this process started, until it has a record of its own.
	begun *Job
}

// Offer is a newer release.
type Offer struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
}

// Status is what a page shows.
type Status struct {
	Current string `json:"current"`
	Check   bool   `json:"check"`
	Offer   *Offer `json:"offer,omitempty"`
	// ByHand says what to do where the app cannot update itself.
	ByHand    string     `json:"by_hand,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Error is why the last question had no answer.
	Error string `json:"error,omitempty"`
	Job   *Job   `json:"job,omitempty"`
}

// NewWatcher returns a Watcher. It asks nothing by itself before Run.
func NewWatcher(o Options) *Watcher {
	return &Watcher{o: o, now: time.Now, status: Status{Current: o.Current, Check: o.Check}, due: time.Now().Add(FirstCheck)}
}

// Run looks for releases now and then until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	if !w.o.Check {
		return
	}
	last := ""
	for wait := FirstCheck; ; wait = StepEvery {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if !w.isDue() {
			continue
		}
		said := ""
		if err := w.Look(ctx); err != nil && ctx.Err() == nil {
			said = err.Error()
		}
		if said != "" && said != last {
			log.Printf("update: %s", said)
		}
		last = said
	}
}

func (w *Watcher) isDue() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Without the monotonic part, which stands still in a sleep.
	return !w.now().Round(0).Before(w.due.Round(0))
}

// Look asks for the newest release now.
func (w *Watcher) Look(ctx context.Context) error {
	w.asking.Lock()
	defer w.asking.Unlock()
	version, err := w.o.Source.Latest(ctx)
	if errors.Is(err, ErrNoRelease) {
		version, err = "", nil
	}
	byHand := ""
	if err == nil && Newer(version, w.o.Current) {
		if why := w.o.Ready(ctx); why != nil {
			byHand = why.Error()
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now().UTC()
	if err != nil {
		w.status.Error, w.due = "the newest release could not be read: "+err.Error(), now.Add(RetryAfter)
		return errors.New(w.status.Error)
	}
	w.status.Error, w.status.CheckedAt, w.due = "", &now, now.Add(CheckEvery)
	w.status.Offer, w.status.ByHand = nil, byHand
	if Newer(version, w.o.Current) {
		w.status.Offer = &Offer{Version: version, Notes: w.o.Source.Notes(version)}
	}
	return nil
}

// Status is what is known now.
func (w *Watcher) Status() Status {
	job, err := Last(w.o.DataDir)
	if err != nil {
		log.Printf("%v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.status
	out.Job = job
	if w.begun != nil && (job == nil || job.StartedAt.Before(w.begun.StartedAt)) {
		begun := *w.begun
		out.Job = &begun
	}
	return out
}

// Start begins the update to the version that the user approved, which has to be the one on offer.
func (w *Watcher) Start(ctx context.Context, version string) error {
	w.asking.Lock()
	defer w.asking.Unlock()
	now := w.Status()
	if now.Job != nil && now.Job.Running {
		return ErrBusy
	}
	if now.Offer == nil || now.Offer.Version != version {
		return ErrNotOffered
	}
	if err := w.o.Ready(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrByHand, err)
	}
	job := &Job{From: w.o.Current, To: version, Phase: Downloading, StartedAt: w.now().UTC(), Running: true}
	w.set(job)
	err := w.o.Launch(version, func(err error) {
		if err != nil {
			log.Printf("update: to %s: %v", version, err)
		}
		// This counts only when it left no record.
		ended := *job
		ended.Running, ended.Phase, ended.Error = false, Failed, "it did not start: the reason is in "+FolderName+"/"+LogName+" of the data folder"
		w.set(&ended)
	})
	if err != nil {
		w.set(nil)
	}
	return err
}

func (w *Watcher) set(job *Job) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.begun = job
}
