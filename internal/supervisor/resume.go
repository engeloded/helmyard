package supervisor

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// ResumeResult is a resumed session.
type ResumeResult struct {
	Session store.Session
	// RunID is the run that was started, "" when none was.
	RunID string
	// AlreadyRunning means the agent never stopped, so nothing was started and no prompt sent.
	AlreadyRunning bool
}

// Resume reopens the conversation of a session whose agent ended, with an optional prompt. For
// a shell it starts a fresh one in the same folder.
// However many callers ask at once, the conversation is opened once. An error along with a
// session means what it does for Launch.
func (s *Supervisor) Resume(ctx context.Context, id, prompt string) (ResumeResult, error) {
	return s.ResumeWith(ctx, id, prompt, Choice{})
}

// ResumeWith is Resume that also changes what the session runs with, now and later. Nothing is
// changed when its agent runs already.
func (s *Supervisor) ResumeWith(ctx context.Context, id, prompt string, choice Choice) (ResumeResult, error) {
	return s.resume(ctx, id, prompt, choice, func() error { return nil })
}

// Reopen is Resume for a caller that decided on what it saw of the run runID. It refuses with
// store.ErrRunChanged when the session was started again since, and with ErrStopped when that
// run was stopped on request.
func (s *Supervisor) Reopen(ctx context.Context, id, runID, prompt string) (ResumeResult, error) {
	return s.resume(ctx, id, prompt, Choice{}, func() error {
		run, err := s.cfg.Store.LatestRun(id)
		if err != nil {
			return err
		}
		if run.ID != runID {
			return store.ErrRunChanged
		}
		stopped, err := s.cfg.Store.HasEvent(id, store.EventKilled, runID)
		if err == nil && stopped {
			return ErrStopped
		}
		return err
	})
}

// Settle returns the session after bringing the ledger in line with what really runs.
func (s *Supervisor) Settle(ctx context.Context, id string) (store.Session, error) {
	release, err := s.runs.acquire(ctx, id)
	if err != nil {
		return store.Session{}, err
	}
	defer release()
	return s.settle(ctx, id)
}

// resume calls allow last, while nobody else can start or stop the session.
func (s *Supervisor) resume(ctx context.Context, id, prompt string, choice Choice, allow func() error) (ResumeResult, error) {
	release, err := s.runs.acquire(ctx, id)
	if err != nil {
		return ResumeResult{}, err
	}
	defer release()
	row, err := s.settle(ctx, id)
	if err != nil {
		return ResumeResult{}, err
	}
	if err := choice.check(row.Harness); err != nil {
		return ResumeResult{Session: row}, err
	}
	switch row.State {
	case store.StateStopping:
		return ResumeResult{Session: row}, ErrStopping
	case store.StatePending:
		return ResumeResult{Session: row}, ErrStarting
	case store.StateRunning:
		// An ended agent leaves its terminal open, with a shell in it.
		if ended, err := s.AgentEnded(id); err != nil || !ended {
			return ResumeResult{Session: row, AlreadyRunning: err == nil}, err
		}
	}
	if err := allow(); err != nil {
		return ResumeResult{Session: row}, err
	}
	// A rename from outside is in the label before the agent starts.
	if row, err = s.withNewestName(ctx, row); err != nil {
		return ResumeResult{Session: row}, err
	}
	row, runID, err := s.reopen(ctx, row, prompt, choice)
	return ResumeResult{Session: row, RunID: runID}, err
}

func (s *Supervisor) canReopen(row store.Session) error {
	if row.ConversationID == "" && !row.Harness.IsShell() {
		return ErrNoConversation
	}
	pid, err := harness.OpenIn(row.Harness, s.configDir(row), row.ConversationID)
	if err != nil {
		return fmt.Errorf("supervisor: is the conversation open: %w", err)
	}
	if pid != 0 {
		return fmt.Errorf("%w (process %d)", ErrConversationOpen, pid)
	}
	if err := checkFolder(row.Cwd); err != nil {
		return invalid{err}
	}
	return nil
}

// specOf is what the session runs, as it is configured now.
func (s *Supervisor) specOf(ctx context.Context, row store.Session) (AgentSpec, error) {
	if row.Harness.IsShell() {
		return s.cfg.Shell(), nil
	}
	spec, err := s.cfg.Resolve(ctx, row.Agent)
	if err != nil {
		return AgentSpec{}, fmt.Errorf("supervisor: agent %q: %w", row.Agent, err)
	}
	return spec, nil
}

// continuing picks the command line that continues the conversation. Claude writes no
// transcript before the first message and refuses to resume without one, so there the
// conversation begins, under the id it has.
func (s *Supervisor) continuing(row store.Session) (func(store.Harness, harness.Options) ([]string, error), error) {
	if row.Harness.IsShell() {
		return harness.LaunchArgv, nil
	}
	if harness.ChoosesOwnID(row.Harness) {
		return harness.ResumeArgv, nil
	}
	transcript, err := harness.Transcript(row.Harness, s.configDir(row), row.ConversationID)
	if err != nil {
		return nil, err
	}
	if transcript == "" {
		return harness.LaunchArgv, nil
	}
	return harness.ResumeArgv, nil
}

// reopen starts a new run of a session whose agent ended, and names it.
func (s *Supervisor) reopen(ctx context.Context, row store.Session, prompt string, choice Choice) (store.Session, string, error) {
	if row.Harness.IsShell() && prompt != "" {
		return row, "", invalid{errors.New("supervisor: a shell takes no prompt")}
	}
	if err := s.canReopen(row); err != nil {
		return row, "", err
	}
	spec, err := s.specOf(ctx, row)
	if err != nil {
		return row, "", err
	}
	if spec.Harness != row.Harness {
		return row, "", fmt.Errorf("supervisor: agent %q now runs %s, but this conversation is of %s", row.Agent, spec.Harness, row.Harness)
	}
	row = choice.apply(row)
	if choice.Effort != "" {
		if row, err = s.withLastModel(row); err != nil {
			return row, "", err
		}
	}
	told := row
	if choice.Effort == "" {
		told = asItWas(row)
	}
	build, err := s.continuing(row)
	if err != nil {
		return row, "", err
	}
	name, err := s.startName(row)
	if err != nil {
		return row, "", err
	}
	argv, err := s.argv(build, spec, told, prompt, name)
	if err != nil {
		return row, "", err
	}
	// Only now that nothing speaks against the new run: until then the old terminal can
	// still be read.
	old, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return row, "", err
	}
	if err := s.endRun(ctx, row, old.ID); err != nil {
		return row, "", err
	}
	run := store.Run{ID: uuid.NewString(), SessionID: row.ID, Kind: store.RunResume, Argv: argv, ConversationID: row.ConversationID}
	if choice != (Choice{}) {
		if _, err := s.cfg.Store.SetModel(row.ID, row.Model, row.Effort); err != nil {
			return row, "", err
		}
	}
	claimed, err := s.cfg.Store.BeginResume(row.State, run)
	if err != nil {
		return row, "", err
	}
	started, err := s.start(ctx, claimed, run, spec)
	return started, run.ID, err
}
