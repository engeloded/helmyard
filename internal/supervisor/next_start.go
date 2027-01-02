package supervisor

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/store"
)

// nextStart is what the next run of a session is to have, decided while the one before could still
// change.
type nextStart struct {
	set store.Settings
	// known is what the session was known to have when that was decided.
	known store.Settings
	// chosenAt is when the user asked for the model or the effort in set, zero when it only goes on
	// with what it had.
	chosenAt time.Time
}

// after is what the run is to have given what the one before had in the end. What changed meanwhile
// counts, but a model only when the user chose it after the one in set.
func (n nextStart) after(last settingsSeen) store.Settings {
	set := n.set
	if last.PermissionMode != n.known.PermissionMode {
		set.PermissionMode = last.PermissionMode
	}
	if !n.chosenAt.IsZero() {
		if last.modelAt.After(n.chosenAt) {
			set.Model, set.Effort = last.Model, last.Effort
		}
		return set
	}
	if last.Model != n.known.Model {
		set.Model = last.Model
	}
	if last.Effort != n.known.Effort {
		set.Effort = last.Effort
	}
	return set
}

// command is the command line of a run.
type command struct {
	// told is what it says of the settings, which can differ from those of the session.
	told store.Settings
	argv []string
	// tell makes told, and build the command line of it.
	tell  func(store.Settings) store.Settings
	build func(store.Settings) ([]string, error)
}

func newCommand(set store.Settings, tell func(store.Settings) store.Settings, build func(store.Settings) ([]string, error)) (command, error) {
	return command{tell: tell, build: build}.with(set)
}

// with is the same for other settings. Only what changes the command line makes another one.
func (c command) with(set store.Settings) (command, error) {
	told := c.tell(set)
	if c.argv != nil && told == c.told {
		return c, nil
	}
	argv, err := c.build(told)
	c.told, c.argv = told, argv
	return c, err
}

// beginResume claims the next run of a session whose agent has ended. That one could still tell of a
// change after next was decided. What comes later is refused.
func (s *Supervisor) beginResume(ctx context.Context, row store.Session, oldRun string, next nextStart, cmd command) (store.Session, store.Run, error) {
	run := store.Run{ID: uuid.NewString(), SessionID: row.ID, Kind: store.RunResume, ConversationID: row.ConversationID}
	release, err := s.noting.acquire(ctx, row.ID)
	if err != nil {
		return store.Session{}, run, err
	}
	defer release()
	ledger, err := s.cfg.Store.GetSession(row.ID)
	if err != nil {
		return store.Session{}, run, err
	}
	last, err := s.settingsSeen(ctx, row.With(ledger.Settings()), oldRun)
	if err != nil {
		return store.Session{}, run, err
	}
	if last.modelAt.After(last.ledgerAt) {
		if err := s.leaveTwoModels(row.ID, last); err != nil {
			return store.Session{}, run, err
		}
	}
	set := next.after(last)
	if cmd, err = cmd.with(set); err != nil {
		return store.Session{}, run, fmt.Errorf("supervisor: the settings changed last: %w", err)
	}
	run.Argv = cmd.argv
	if _, err := s.cfg.Store.SetSettings(row.ID, set); err != nil {
		return store.Session{}, run, err
	}
	claimed, err := s.cfg.Store.BeginResume(row.State, run)
	return claimed, run, err
}
