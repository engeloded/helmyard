package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Reconcile brings the ledger in line with what really runs, and finishes what an earlier
// daemon began. Call it at the start and now and then. A session that another operation has
// is left to that. The error joins those of single sessions; the others were still handled.
func (s *Supervisor) Reconcile(ctx context.Context) error {
	rows, err := s.cfg.Store.ListSessions(store.Filter{States: []store.State{store.StatePending, store.StateRunning, store.StateStopping}}, 0, 0)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if err := s.tryLocked(row.ID, func() error { _, err := s.settle(ctx, row.ID); return err }); err != nil && !errors.Is(err, ErrHostStopping) {
			errs = append(errs, fmt.Errorf("session %s: %w", row.ID, err))
		}
	}
	return errors.Join(append(errs, s.sweepTerminals(ctx), s.sweepEnvelopes(), s.kin.Save())...)
}

// LearnConversations looks for the conversation of each session that has shown none yet, as a Codex
// does until its first message. Until then nothing that it asks can be told as the session's, so it
// is looked for more often than Reconcile comes by.
func (s *Supervisor) LearnConversations(ctx context.Context) error {
	rows, err := s.cfg.Store.ListSessions(store.Filter{States: []store.State{store.StateRunning}}, 0, 0)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if row.ConversationID != "" || row.Harness.IsShell() {
			continue
		}
		if err := s.tryLocked(row.ID, func() error { return s.learnFirst(ctx, row.ID) }); err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", row.ID, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Supervisor) learnFirst(ctx context.Context, id string) error {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.ConversationID != "" {
		return err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return err
	}
	_, err = s.learnConversation(ctx, row, run.ID)
	return err
}

func (s *Supervisor) tryLocked(id string, do func() error) error {
	release, ok := s.runs.tryAcquire(id)
	if !ok {
		return nil
	}
	defer release()
	return guard.Do("looking after a session", do) // one that breaks it does not keep it from the others
}

// settle returns the session after making its state true: it runs, or it does not. The
// caller holds the session's lock. While the host shuts down, the ledger keeps an agent that
// ended as it was, and the answer is ErrHostStopping.
func (s *Supervisor) settle(ctx context.Context, id string) (store.Session, error) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.State == store.StateDead {
		return row, err
	}
	if row.State == store.StateStopping {
		result, err := s.killLocked(ctx, id, KillOptions{RequestID: uuid.NewString()})
		if err == nil && !result.Done {
			log.Printf("session %s: not stopped yet: %s", id, result.Reason)
		}
		return result.Session, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return row, err
	}
	terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil {
		return row, err // not known is not gone
	}
	if !found || terminal.RunID != run.ID {
		return s.settleGone(ctx, row, run.ID)
	}
	s.follow(terminal)
	if row.State == store.StatePending {
		if row, err = s.cfg.Store.AdoptStart(id, run.ID); err != nil {
			return s.unlessBusy(id, err)
		}
	}
	if err := s.settleExit(ctx, id, run.ID); err != nil {
		return row, err
	}
	// The user can start the agent again in the shell that is left.
	if err := s.settleAgain(ctx, row, terminal); errors.Is(err, ErrHostStopping) {
		return row, err
	} else if err != nil {
		log.Printf("session %s: whether its agent was started again is not known: %v", id, err)
	}
	learned, err := s.learnConversation(ctx, row, run.ID)
	if err != nil {
		log.Printf("session %s: its conversation is not known: %v", id, err)
		return row, nil
	}
	return learned, nil
}

// settleExit records the end of a run's agent, unless the shutdown of the host may have
// caused it.
func (s *Supervisor) settleExit(ctx context.Context, id, runID string) error {
	if _, ended, err := s.readExit(runID); err != nil || !ended {
		return err
	}
	if known, err := s.cfg.Store.HasEvent(id, store.EventAgentExit, runID); err != nil || known {
		return err
	}
	if err := s.checkHostUp(ctx); err != nil {
		return err
	}
	_, err := s.noteExit(id, runID)
	return err
}

// settleGone marks a session dead whose terminal is gone, after ending what is left of it.
func (s *Supervisor) settleGone(ctx context.Context, row store.Session, runID string) (store.Session, error) {
	if busy, err := s.cfg.Store.Busy(row.ID); err != nil || busy {
		return row, err
	}
	if err := s.checkHostUp(ctx); err != nil {
		return row, err
	}
	if err := s.endRun(ctx, row, runID); err != nil {
		return row, err
	}
	dead, err := s.cfg.Store.MarkMissing(row.ID, runID, row.State)
	if err != nil {
		return s.unlessBusy(row.ID, err)
	}
	return dead, nil
}

// unlessBusy returns the session as it is now when another operation was faster.
func (s *Supervisor) unlessBusy(id string, err error) (store.Session, error) {
	if !errors.Is(err, store.ErrBusy) && !errors.Is(err, store.ErrStateChanged) {
		return store.Session{}, err
	}
	return s.cfg.Store.GetSession(id)
}

// sweepTerminals ends tmux sessions that came up after their run had been given up. They
// hold only a shell, since such a run's envelope is gone.
func (s *Supervisor) sweepTerminals(ctx context.Context) error {
	all, err := s.cfg.Tmux.Sessions(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, terminal := range all {
		if !strings.HasPrefix(terminal.Name, namePrefix) || terminal.RunID == "" {
			continue // the user's own
		}
		run, err := s.cfg.Store.GetRun(terminal.RunID)
		if errors.Is(err, store.ErrNotFound) {
			continue // of a lost ledger, perhaps: never end what cannot be judged
		}
		if err != nil {
			return err
		}
		if err := s.tryLocked(run.SessionID, func() error { return s.endStale(ctx, terminal.Name, run.SessionID) }); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Supervisor) endStale(ctx context.Context, name, sessionID string) error {
	row, err := s.cfg.Store.GetSession(sessionID)
	if err != nil || row.State != store.StateDead {
		return err
	}
	terminal, found, err := s.cfg.Tmux.Session(ctx, name)
	if err != nil || !found {
		return err
	}
	if err := s.checkOwn(row, terminal); err != nil {
		return err
	}
	return s.endTerminal(ctx, row, terminal)
}

// sweepEnvelopes removes launches nobody will use, since they can hold secrets.
func (s *Supervisor) sweepEnvelopes() error {
	left, err := envelope.Leftovers(s.launch)
	if err != nil || len(left) == 0 {
		return err
	}
	pending, err := s.cfg.Store.ListSessions(store.Filter{States: []store.State{store.StatePending, store.StateRunning}}, 0, 0)
	if err != nil {
		return err
	}
	var wanted []string
	for _, row := range pending {
		run, err := s.cfg.Store.LatestRun(row.ID)
		if err != nil {
			return err
		}
		wanted = append(wanted, run.ID)
	}
	var errs []error
	for _, runID := range left {
		if !slices.Contains(wanted, runID) {
			errs = append(errs, envelope.Revoke(s.launch, runID))
		}
	}
	return errors.Join(errs...)
}

// terminalOf returns the live terminal of a session's current run.
func (s *Supervisor) terminalOf(ctx context.Context, id string) (store.Session, tmux.Session, error) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return store.Session{}, tmux.Session{}, err
	}
	switch row.State {
	case store.StateStopping:
		return row, tmux.Session{}, ErrStopping
	case store.StateDead:
		return row, tmux.Session{}, ErrNoTerminal
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return row, tmux.Session{}, err
	}
	terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil {
		return row, tmux.Session{}, err
	}
	if !found || terminal.RunID != run.ID {
		return row, tmux.Session{}, ErrNoTerminal
	}
	return row, terminal, nil
}
