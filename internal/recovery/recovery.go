// Package recovery reopens sessions after the host rebooted.
//
// The daemon calls Note before anything else touches the sessions, and Run in the background
// once it serves. Both can be repeated: a daemon that starts again in the same boot goes on
// where the last one stopped, and what was settled stays settled. List tells the user what
// did not come back.
//
// A session has one setting, and nothing here knows what a session is for. The setting is the
// session's own, else that of the action that started it, else the configured default. A
// helper is a session that another one started. See plan.go for how the two rules meet.
package recovery

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const (
	// width is how many sessions are started at a time.
	width = 3
	// maxAttempts and the pauses between them give a session about ten minutes: enough for a
	// network or a disk that comes up late.
	maxAttempts = 22
	firstPause  = 2 * time.Second
	longPause   = 30 * time.Second
	// watch is how long a reopened agent must stay up to count as back.
	watch = 5 * time.Second
	// attemptTimeout bounds one attempt, which a stopping daemon lets finish.
	attemptTimeout = time.Minute
)

// ErrRunning means recovery is under way in this process already.
var ErrRunning = errors.New("recovery: already running")

// Helpers says what happens to the sessions that another one started.
type Helpers string

const (
	// HelpersWithParent leaves a helper to the session that started it, if that comes back.
	HelpersWithParent Helpers = "with_parent"
	// HelpersResume treats a helper like any other session.
	HelpersResume Helpers = "resume"
)

// Supervisor is what recovery needs of supervisor.Supervisor.
type Supervisor interface {
	Reconcile(ctx context.Context) error
	Settle(ctx context.Context, id string) (store.Session, error)
	Reopen(ctx context.Context, id, runID, prompt string) (supervisor.ResumeResult, error)
}

// Config is what a Recovery needs.
type Config struct {
	Store      *store.Store
	Supervisor Supervisor
	// Default is the configured setting; resume when empty.
	Default store.Recovery
	// Helpers is with_parent when empty.
	Helpers Helpers
	// Prompt follows what a session that is to go on is told; DefaultPrompt when empty.
	Prompt string
	// ActionDefault returns the setting of an action, "" when it has none or is unknown. The
	// daemon must not copy that into the session: there it would count as the session's own.
	ActionDefault func(action string) store.Recovery
	// Boot is the host's boot; the current one when empty.
	Boot procfs.Boot
}

// Recovery reopens what a reboot closed. It is safe for concurrent use.
type Recovery struct {
	cfg     Config
	running sync.Mutex
	// deciding keeps two sessions that settle at the same time from deciding on helpers at once.
	deciding sync.Mutex
	watch    time.Duration
	// wait pauses, and reports whether to go on.
	wait func(ctx context.Context, pause time.Duration) bool
}

// New returns a Recovery. It changes nothing.
func New(cfg Config) (*Recovery, error) {
	if cfg.Store == nil || cfg.Supervisor == nil {
		return nil, errors.New("recovery: incomplete configuration")
	}
	cfg.Default = cmp.Or(cfg.Default, store.RecoveryResume)
	if !cfg.Default.Valid() {
		return nil, fmt.Errorf("recovery: unknown setting %q", cfg.Default)
	}
	cfg.Helpers = cmp.Or(cfg.Helpers, HelpersWithParent)
	if cfg.Helpers != HelpersWithParent && cfg.Helpers != HelpersResume {
		return nil, fmt.Errorf("recovery: unknown setting for helpers %q", cfg.Helpers)
	}
	cfg.Prompt = cmp.Or(cfg.Prompt, DefaultPrompt)
	if cfg.ActionDefault == nil {
		cfg.ActionDefault = func(string) store.Recovery { return "" }
	}
	if cfg.Boot.ID == "" {
		boot, err := procfs.CurrentBoot()
		if err != nil {
			return nil, fmt.Errorf("recovery: %w", err)
		}
		cfg.Boot = boot
	}
	return &Recovery{cfg: cfg, watch: watch, wait: pauseFor}, nil
}

// Note saves which sessions a reboot closed. Call it at every start, before the daemon serves
// and best before Reconcile. After an error the daemon should not go on: the list would be
// lost. In a boot that is noted already, and on the very first start, there is nothing to save.
func (r *Recovery) Note(ctx context.Context) error {
	last, err := r.cfg.Store.LastBoot(ctx)
	if err != nil || last == r.cfg.Boot.ID {
		return err
	}
	if procfs.SameBoot(last, r.cfg.Boot.ID) {
		// Only the format changed. The longer id is kept: it also tells a container's starts apart.
		if len(r.cfg.Boot.ID) < len(last) {
			return nil
		}
		return r.cfg.Store.RecordBoot(ctx, r.cfg.Boot.ID, nil)
	}
	var plan []store.BootRecovery
	if last != "" {
		since := r.cfg.Boot.StartedAt
		if moved, ok := store.MovedAt(last); ok {
			since = moved // the install was moved, which closed the terminals as a reboot does
		}
		closed, err := r.cfg.Store.ClosedByReboot(ctx, since)
		if err != nil {
			return err
		}
		plan = r.plan(closed)
	}
	if err := r.cfg.Store.RecordBoot(ctx, r.cfg.Boot.ID, plan); err != nil {
		return err
	}
	log.Printf("recovery: a new host boot or a move closed %d session(s)", len(plan))
	return nil
}

// Entry is an ended session that the user is offered to resume.
type Entry struct {
	Session store.Session
	// Waiting means recovery may still reopen it.
	Waiting bool
	// AfterReboot tells a session that a reboot closed from one that ended while the host was up.
	AfterReboot bool
	Reason      string
}

// List returns the sessions that a reboot closed and that are not back, and then those that
// crashed. A session leaves the list when it is resumed, stopped or deleted.
func (r *Recovery) List(ctx context.Context) ([]Entry, error) {
	unopened, err := r.cfg.Store.UnopenedRecoveries(ctx)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, item := range unopened {
		row, err := r.cfg.Store.GetSession(item.SessionID)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted since
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Entry{Session: row, Waiting: item.State == store.RecoveryWaiting, AfterReboot: true, Reason: item.Reason})
	}
	crashed, err := r.cfg.Store.CrashedSessions(ctx)
	if err != nil {
		return nil, err
	}
	for _, one := range crashed {
		reason, err := r.crashReason(one)
		if err != nil {
			return nil, err
		}
		out = append(out, Entry{Session: one.Session, Reason: reason})
	}
	return out, nil
}

func (r *Recovery) crashReason(one store.ClosedSession) (string, error) {
	events, err := r.cfg.Store.ListEvents(one.ID)
	if err != nil {
		return "", err
	}
	again := slices.ContainsFunc(events, func(e store.Event) bool { return e.RunID == one.RunID && e.Kind == store.EventAgentAgain })
	i := slices.IndexFunc(events, func(e store.Event) bool {
		return e.RunID == one.RunID && e.Kind == store.EventAgentExit && e.ExitCode != nil
	})
	if i < 0 || again {
		return "its terminal disappeared", nil
	}
	return fmt.Sprintf("its agent ended with status %d", *events[i].ExitCode), nil
}

func pauseFor(ctx context.Context, pause time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pause):
		return true
	}
}
