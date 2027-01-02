package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// ErrNotRestarted says that the agent was ended and did not start again.
var ErrNotRestarted = errors.New("supervisor: the agent did not start again")

// RestartWithModel has the session go on with a model that the menu of its agent is without: the
// agent is ended and started again in the same conversation. It is for an idle agent only, which
// keeps its permission mode and, without another one, its effort. The user has confirmed it, since
// commands that the agent left running end too. The session keeps all that when it is resumed later,
// and no other session gets it.
func (s *Supervisor) RestartWithModel(ctx context.Context, id, modelID, effort string) (ModelResult, error) {
	// Someone who hangs up must not leave the session without an agent.
	ctx = context.WithoutCancel(ctx)
	models, err := s.Models(ctx, id)
	if err != nil {
		return ModelResult{}, err
	}
	at := slices.IndexFunc(models, func(m harness.Model) bool { return m.ID == modelID && m.Restart })
	if at < 0 || effort != "" && !slices.Contains(models[at].Efforts, effort) {
		return ModelResult{}, ErrNoModel
	}
	release, ok := s.holdKeys(id)
	if !ok {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}, nil
	}
	defer release()
	to, refusal := s.readyToRestart(ctx, id, false)
	if refusal != "" {
		return ModelResult{Outcome: ModelRefused, Reason: refusal}, nil
	}
	row, err := s.settle(ctx, id) // the conversation can be another one by now
	if err != nil {
		return ModelResult{}, err
	}
	if row.State != store.StateRunning {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedDead}, nil
	}
	askedAt, known := time.Now(), s.withLastSettings(ctx, row).Settings()
	now, ok := s.runsWith(ctx, to, row)
	if !ok {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedUnchecked}, nil
	}
	if effort == "" && (len(models[at].Efforts) == 0 || slices.Contains(models[at].Efforts, now.effort)) {
		effort = now.effort
	}
	if _, err := s.restart(ctx, row, restartWith{model: modelID, effort: effort, mode: now.mode, known: known, chosenAt: askedAt}); err != nil {
		return ModelResult{}, err
	}
	return ModelResult{Outcome: ModelChanged, Effort: effort}, nil
}

type nowWith struct {
	mode      store.PermissionMode
	effort    string
	screen    harness.SetupShown
	told      harness.Setup
	readSetup bool
}

// runsWith is what the agent has now of what can be changed while it runs. ok is false when it has a
// permission mode that it cannot be started with: another one could ask less.
func (s *Supervisor) runsWith(ctx context.Context, to recipient, row store.Session) (now nowWith, ok bool) {
	run, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return nowWith{}, false
	}
	shown, err := s.input.View(ctx, to.pane)
	if err != nil {
		return nowWith{}, false
	}
	var told harness.Setup
	// Before its first message there is no conversation to read.
	if file, err := s.Conversation(ctx, row.ID); err == nil {
		if page, err := chat.Latest(file); err == nil {
			now.readSetup = true
			if page.Setup != nil {
				told = page.Setup.Setup
			}
		}
	}
	now.told = told
	screen := harness.ModelsOf(row.Harness).Shown(shown.Rows())
	now.screen = screen
	if wrote, err := wroteSince(to.talks, run.StartedAt); err == nil && !wrote && run.Kind == store.RunResume {
		told.Effort = cmp.Or(row.Effort, told.Effort) // it was resumed with that, and has said nothing since
	}
	now.effort = cmp.Or(screen.Now.Effort, told.Effort, screen.Began.Effort, row.Effort)
	now.mode = harness.ModesOf(row.Harness, run.Argv).Now(shown.Rows())
	words := cmp.Or(screen.Now.Mode, told.Mode)
	if !to.agent.byHand() {
		words = cmp.Or(screen.Now.Mode, s.setupReported(row.ID).Mode, told.Mode)
	}
	if now.mode == "" && words != "" {
		now.mode = harness.ModeSaid(row.Harness, words)
		return now, now.mode != ""
	}
	now.mode = cmp.Or(now.mode, harness.ModeBegun(row.Harness, run.Argv), row.PermissionMode)
	return now, true
}

type restartWith struct {
	model, effort string
	mode          store.PermissionMode
	// known and chosenAt are those of nextStart.
	known     store.Settings
	chosenAt  time.Time
	beforeEnd func() error
}

// restart ends the run of a session and begins another in its conversation. The caller holds the
// session's lock. Nothing is ended before it is known what to start.
func (s *Supervisor) restart(ctx context.Context, row store.Session, with restartWith) (store.Session, error) {
	if row.ConversationID == "" {
		return row, ErrNoConversation
	}
	if err := checkFolder(row.Cwd); err != nil {
		return row, invalid{err}
	}
	spec, err := s.specOf(ctx, row)
	if err != nil {
		return row, err
	}
	if spec.Harness != row.Harness {
		return row, fmt.Errorf("supervisor: agent %q now runs %s, but this conversation is of %s", row.Agent, spec.Harness, row.Harness)
	}
	old, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return row, err
	}
	row, name, err := s.withNewestName(ctx, row)
	if err != nil {
		return row, err
	}
	build, err := s.continuing(row)
	if err != nil {
		return row, err
	}
	next := nextStart{
		set:   store.Settings{Model: with.model, Effort: with.effort, PermissionMode: keptMode(row, with.mode)},
		known: with.known, chosenAt: with.chosenAt,
	}
	hasOwnModels := s.hasOwnModels(spec, row)
	cmd, err := newCommand(next.set, func(set store.Settings) store.Settings {
		told := row.With(set)
		told.Model = s.modelToStart(spec, told, old, hasOwnModels)
		return told.Settings()
	}, func(told store.Settings) ([]string, error) {
		return s.argv(ctx, keepingBypass(build, old), spec, row.With(told), "", name)
	})
	if err != nil {
		return row, err
	}
	if with.beforeEnd != nil {
		if err := with.beforeEnd(); err != nil {
			return row, err
		}
	}
	if err := s.endRun(ctx, row, old.ID); err != nil {
		return row, err
	}
	s.said.forget(row.ID)
	if err := s.canReopen(row); err != nil { // someone has it open elsewhere too
		return s.failedRestart(row, old.ID, err)
	}
	claimed, run, err := s.beginResume(ctx, row, old.ID, next, cmd)
	if err != nil {
		return s.failedRestart(row, old.ID, err)
	}
	started, err := s.start(ctx, claimed, run, spec)
	if err != nil {
		return started, fmt.Errorf("%w: %w", ErrNotRestarted, err)
	}
	return started, nil
}

// failedRestart settles a run that was ended but never replaced, so Resume is
// available without waiting for the next reconcile.
func (s *Supervisor) failedRestart(row store.Session, runID string, cause error) (store.Session, error) {
	dead, err := s.cfg.Store.MarkMissing(row.ID, runID, row.State)
	if err != nil {
		return row, errors.Join(ErrNotRestarted, cause, err)
	}
	return dead, fmt.Errorf("%w: %w", ErrNotRestarted, cause)
}
