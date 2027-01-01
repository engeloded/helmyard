package recovery

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// Run reopens the sessions that wait for it and returns when each is settled, or when ctx
// ends. What is left then, the next daemon continues. An attempt under way is finished first:
// cut off, it could have told the agent about the reboot already, and the next would again.
func (r *Recovery) Run(ctx context.Context) error {
	if !r.running.TryLock() {
		return ErrRunning
	}
	defer r.running.Unlock()
	if err := r.Note(ctx); err != nil { // does nothing after the daemon did it
		return err
	}
	// Ends or adopts what an earlier daemon was starting when it ended.
	if err := r.cfg.Supervisor.Reconcile(ctx); err != nil {
		log.Printf("recovery: %v", err) // each attempt looks at its own session again
	}
	if err := r.decideHelpers(ctx); err != nil {
		return err
	}
	items, err := r.cfg.Store.BootRecoveries(ctx)
	if err != nil {
		return err
	}
	slots := make(chan struct{}, width)
	var wg sync.WaitGroup
	for _, item := range items {
		if item.State == store.RecoveryWaiting && item.Follows == "" {
			wg.Go(func() {
				_ = guard.Do("recovering a session", func() error { r.bringBack(ctx, item.SessionID, slots); return nil })
			})
		}
	}
	wg.Wait()
	return ctx.Err()
}

// bringBack repeats the attempts for one session. It has a slot only during an attempt, so
// one that fails does not hold up the others.
func (r *Recovery) bringBack(ctx context.Context, id string, slots chan struct{}) {
	pause := firstPause
	// The ledger counts the attempts. The bound here is for when it cannot be written.
	for range maxAttempts + 1 {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		err := r.attempt(ctx, id)
		<-slots
		if err == nil {
			if err := r.decideHelpers(ctx); err != nil {
				log.Printf("recovery: helpers of session %s: %v", id, err)
			}
			return
		}
		if ctx.Err() != nil {
			return // the daemon stops: a failure now says nothing about the session
		}
		log.Printf("recovery: session %s is not back yet: %v", id, err)
		if !r.wait(ctx, pause) {
			return
		}
		pause = min(2*pause, longPause)
	}
}

// attempt settles the session, or returns why it needs another attempt.
func (r *Recovery) attempt(ctx context.Context, id string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	item, err := r.cfg.Store.BeginRecoveryAttempt(id)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted, or settled already
	}
	if err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), attemptTimeout)
	defer cancel()
	var seen outcome
	err = guard.Do("looking at a session to recover", func() (err error) { seen, err = r.look(bounded, item); return err })
	if err != nil {
		return r.failed(item, "", err)
	}
	if seen.state != store.RecoveryWaiting {
		return r.end(id, seen)
	}
	if item.Attempts > maxAttempts {
		return r.end(id, outcome{state: store.RecoveryListed, runID: seen.runID, reason: item.Reason})
	}
	err = guard.Do("reopening a session", func() error { return r.reopen(ctx, bounded, item, seen) })
	if guard.IsCrash(err) {
		return r.failed(item, "", err) // the user is told, and the attempts end
	}
	return err
}

// outcome is what a look at a session found. waiting means it can be reopened.
type outcome struct {
	state   store.RecoveryState
	runID   string
	setting store.Recovery
	reason  string
	shell   bool // it cannot be told anything
}

func (r *Recovery) end(id string, o outcome) error {
	log.Printf("recovery: session %s: %s %s", id, o.state, o.reason)
	return r.cfg.Store.EndRecovery(id, o.state, o.runID, o.reason)
}

// failed keeps the cause for the user, and ends the attempts after the last one.
func (r *Recovery) failed(item store.BootRecovery, runID string, cause error) error {
	if item.Attempts > maxAttempts {
		return r.end(item.SessionID, outcome{state: store.RecoveryListed, runID: runID, reason: cause.Error()})
	}
	return errors.Join(cause, r.cfg.Store.NoteRecoveryFailure(item.SessionID, runID, cause.Error()))
}

// look finds out whether the session still has to be reopened. Between two attempts, or two
// daemons, the user may have opened, stopped or changed it.
func (r *Recovery) look(ctx context.Context, item store.BootRecovery) (outcome, error) {
	row, err := r.cfg.Supervisor.Settle(ctx, item.SessionID)
	if err != nil {
		return outcome{}, err
	}
	if row.State == store.StatePending {
		return outcome{}, supervisor.ErrStarting
	}
	run, err := r.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return outcome{}, err
	}
	happened := map[store.EventKind]bool{}
	for _, kind := range []store.EventKind{store.EventKilled, store.EventAgentExit, store.EventLaunchFailed} {
		if happened[kind], err = r.cfg.Store.HasEvent(row.ID, kind, run.ID); err != nil {
			return outcome{}, err
		}
	}
	if happened[store.EventAgentExit] {
		again, err := r.cfg.Store.RunsAgain(row.ID, run.ID)
		if err != nil {
			return outcome{}, err
		}
		happened[store.EventAgentExit] = !again
	}
	out := outcome{state: store.RecoveryWaiting, runID: run.ID, setting: item.Setting, shell: row.Harness.IsShell()}
	if row.Recovery != "" {
		out.setting = row.Recovery
	}
	switch {
	case row.State == store.StateStopping, happened[store.EventKilled]:
		out.state, out.reason = store.RecoveryClosed, "it was stopped"
	case row.State == store.StateRunning && !happened[store.EventAgentExit]:
		out.state = store.RecoveryBack
	case run.ID != item.RunID && !happened[store.EventLaunchFailed]:
		// That is a crash with the host up. Starting it again could go on forever.
		out.state, out.reason = store.RecoveryListed, "it was reopened, and ended again"
	case out.setting == store.RecoveryOff:
		out.state = store.RecoveryClosed
	case out.setting == store.RecoveryAsk:
		out.state, out.reason = store.RecoveryListed, reasonAsk
	}
	return out, nil
}

// reopen starts the session and waits a moment to see it stay up. A wrapper that finds no
// network right after the boot starts well and ends at once.
func (r *Recovery) reopen(ctx, bounded context.Context, item store.BootRecovery, seen outcome) error {
	prompt := ""
	if seen.setting == store.RecoveryContinue && !seen.shell {
		var err error
		if prompt, err = r.notice(ctx, item); err != nil {
			return r.failed(item, "", err)
		}
	}
	result, err := r.cfg.Supervisor.Reopen(bounded, item.SessionID, seen.runID, prompt)
	switch {
	case errors.Is(err, supervisor.ErrNoConversation):
		return r.end(item.SessionID, outcome{state: store.RecoveryListed, runID: seen.runID, reason: "its agent had not begun a conversation yet, so there is none to reopen"})
	case err != nil:
		return r.failed(item, "", err)
	case result.AlreadyRunning:
		return r.end(item.SessionID, outcome{state: store.RecoveryBack})
	}
	if !r.wait(ctx, r.watch) {
		return ctx.Err() // the next daemon finds it running
	}
	return r.checkUp(ctx, item, result.RunID)
}

func (r *Recovery) checkUp(ctx context.Context, item store.BootRecovery, runID string) error {
	row, err := r.cfg.Supervisor.Settle(ctx, item.SessionID)
	if err != nil {
		return err // whether it is up is not known; the next look finds out
	}
	ended, err := r.cfg.Store.HasEvent(row.ID, store.EventAgentExit, runID)
	if err != nil {
		return err
	}
	if row.State != store.StateRunning || ended {
		return r.failed(item, runID, errors.New("its agent ended right after it was reopened"))
	}
	return r.end(item.SessionID, outcome{state: store.RecoveryBack})
}

// decideHelpers settles the helpers whose parent is settled, level by level.
func (r *Recovery) decideHelpers(ctx context.Context) error {
	r.deciding.Lock()
	defer r.deciding.Unlock()
	items, err := r.cfg.Store.BootRecoveries(ctx)
	if err != nil {
		return err
	}
	state := make(map[string]store.RecoveryState, len(items))
	for _, item := range items {
		state[item.SessionID] = item.State
	}
	for changed := true; changed; {
		changed = false
		for _, item := range items {
			if state[item.SessionID] != store.RecoveryWaiting || item.Follows == "" || state[item.Follows] == store.RecoveryWaiting {
				continue
			}
			o := outcome{state: store.RecoveryListed, reason: reasonNoParent}
			if parent := state[item.Follows]; parent == store.RecoveryBack || parent == store.RecoveryLeft {
				o = outcome{state: store.RecoveryLeft}
			}
			if err := r.end(item.SessionID, o); err != nil {
				return fmt.Errorf("recovery: session %s: %w", item.SessionID, err)
			}
			state[item.SessionID], changed = o.state, true
		}
	}
	return nil
}
