package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// ErrNotRestarted says that the agent was ended for another model, and did not start again.
var ErrNotRestarted = errors.New("supervisor: the agent did not start again")

// RestartWithModel has the session go on with a model that the menu of its agent is without: the
// agent is ended and started again in the same conversation. It is for an idle agent only, which
// keeps its permission mode and, without another one, its effort. The user has confirmed it, since
// commands that the agent left running end too. The session keeps the model when it is resumed later,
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
	to, refusal, err := s.idleRecipient(ctx, id, errand{over: turnOver, byUser: true})
	if err != nil {
		log.Printf("restart with a model: session=%s check failed: %v", id, err)
		refusal = store.RefusedUnchecked
	}
	if refusal != "" {
		return ModelResult{Outcome: ModelRefused, Reason: refusal}, nil
	}
	// A shell line of the user's or a subagent runs, which would end, or a line waits for this agent, and
	// would be dropped.
	if process, err := s.untoldBusy(to); err == nil && process.Busy() || s.lines.of(id) != nil {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}, nil
	}
	row, err := s.settle(ctx, id) // the conversation can be another one by now
	if err != nil {
		return ModelResult{}, err
	}
	if row.State != store.StateRunning {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedDead}, nil
	}
	now, ok := s.runsWith(ctx, to, row)
	if !ok {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedUnchecked}, nil
	}
	if effort == "" && (len(models[at].Efforts) == 0 || slices.Contains(models[at].Efforts, now.effort)) {
		effort = now.effort
	}
	if err := s.restart(ctx, row, restartWith{model: modelID, effort: effort, mode: now.mode}); err != nil {
		return ModelResult{}, err
	}
	return ModelResult{Outcome: ModelChanged, Effort: effort}, nil
}

type nowWith struct {
	mode   store.PermissionMode
	effort string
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
		if page, err := chat.Latest(file); err == nil && page.Setup != nil {
			told = page.Setup.Setup
		}
	}
	screen := harness.ModelsOf(row.Harness).Shown(shown.Rows())
	if wrote, err := wroteSince(to.talks, run.StartedAt); err == nil && !wrote && run.Kind == store.RunResume {
		told.Effort = cmp.Or(row.Effort, told.Effort) // it was resumed with that, and has said nothing since
	}
	now.effort = cmp.Or(screen.Now.Effort, told.Effort, screen.Began.Effort, row.Effort)
	now.mode = harness.ModesOf(row.Harness, run.Argv).Now(shown.Rows())
	words := cmp.Or(screen.Now.Mode, told.Mode)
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
}

// restart ends the run of a session and begins another in its conversation. The caller holds the
// session's lock. Nothing is ended before it is known what to start.
func (s *Supervisor) restart(ctx context.Context, row store.Session, with restartWith) error {
	if row.ConversationID == "" {
		return ErrNoConversation
	}
	if err := checkFolder(row.Cwd); err != nil {
		return invalid{err}
	}
	spec, err := s.specOf(ctx, row)
	if err != nil {
		return err
	}
	if spec.Harness != row.Harness {
		return fmt.Errorf("supervisor: agent %q now runs %s, but this conversation is of %s", row.Agent, spec.Harness, row.Harness)
	}
	old, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return err
	}
	if row, err = s.withNewestName(ctx, row); err != nil {
		return err
	}
	build, err := s.continuing(row)
	if err != nil {
		return err
	}
	next := row
	next.Model, next.PermissionMode = with.model, with.mode
	name, err := s.startName(row)
	if err != nil {
		return err
	}
	argv, err := s.argv(func(h store.Harness, o harness.Options) ([]string, error) {
		o.Effort = with.effort
		o.MayBypass = slices.Contains(harness.ModesOf(h, old.Argv).Offered, store.PermissionYolo)
		return build(h, o)
	}, spec, next, "", name)
	if err != nil {
		return err
	}
	if err := s.endRun(ctx, row, old.ID); err != nil {
		return err
	}
	s.said.forget(row.ID)
	if err := s.canReopen(row); err != nil { // someone has it open elsewhere too
		return fmt.Errorf("%w: %w", ErrNotRestarted, err)
	}
	if _, err := s.cfg.Store.SetModel(row.ID, with.model, with.effort); err != nil {
		return fmt.Errorf("%w: %w", ErrNotRestarted, err)
	}
	run := store.Run{ID: uuid.NewString(), SessionID: row.ID, Kind: store.RunResume, Argv: argv, ConversationID: row.ConversationID}
	claimed, err := s.cfg.Store.BeginResume(row.State, run)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotRestarted, err)
	}
	if _, err := s.start(ctx, claimed, run, spec); err != nil {
		return fmt.Errorf("%w: %w", ErrNotRestarted, err)
	}
	return nil
}
