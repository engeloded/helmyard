package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"strings"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// RestartRefused says why a request left the current run in place.
type RestartRefused struct {
	Reason store.MessageRefusal
}

func (e RestartRefused) Error() string { return "supervisor: restart refused: " + string(e.Reason) }

// ErrRestartByHand is for an agent the user opened after the agent of this run ended.
var ErrRestartByHand = errors.New("supervisor: the running agent was started by hand")

// Restart starts the agent again in the same conversation, with no new message.
// expectedRun binds the user's confirmation to the run that was on screen.
func (s *Supervisor) Restart(ctx context.Context, id, expectedRun string) (store.Session, error) {
	// Once accepted, the operation must finish even if the browser disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*stopTimeout)
	defer cancel()
	release, ok := s.holdKeys(id)
	if !ok {
		return store.Session{}, RestartRefused{store.RefusedBusy}
	}
	defer release()
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return store.Session{}, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return store.Session{}, err
	}
	if expectedRun != run.ID {
		return store.Session{}, store.ErrRunChanged
	}
	if row.State != store.StateRunning || row.Harness.IsShell() {
		return store.Session{}, RestartRefused{store.RefusedDead}
	}
	if row.ConversationID == "" {
		return store.Session{}, ErrNoConversation
	}
	known := s.withLastSettings(ctx, row).Settings()
	to, err := s.restartTarget(ctx, row, expectedRun)
	if err != nil {
		return store.Session{}, err
	}
	now, ok := s.runsWith(ctx, to, row)
	if !ok || !now.readSetup {
		return store.Session{}, RestartRefused{store.RefusedUnchecked}
	}
	model, ok := s.restartModel(ctx, row, run, to.talks[0], now.screen)
	if !ok {
		return store.Session{}, RestartRefused{store.RefusedUnchecked}
	}
	effort := now.effort
	if model == "" && harness.EffortNeedsModel(row.Harness) {
		effort = "" // Codex retains the conversation's setup when given neither.
	}
	// Preparing the new command may take time. The browser terminal and native tmux
	// can still type while SessionBay holds its own locks, so look again before stopping.
	check := func() error {
		current, err := s.restartTarget(ctx, row, expectedRun)
		if err != nil {
			return err
		}
		setup, ok := s.runsWith(ctx, current, row)
		if !ok || !setup.readSetup {
			return RestartRefused{store.RefusedUnchecked}
		}
		if setup != now {
			return store.ErrStateChanged
		}
		return nil
	}
	return s.restart(ctx, row, restartWith{model: model, effort: effort, mode: now.mode, known: known, beforeEnd: check})
}

func (s *Supervisor) restartTarget(ctx context.Context, row store.Session, expectedRun string) (recipient, error) {
	to, refusal := s.readyToRestart(ctx, row.ID, true)
	if refusal != "" {
		return recipient{}, RestartRefused{refusal}
	}
	if to.agent.byHand() {
		return recipient{}, ErrRestartByHand
	}
	if to.runID != expectedRun {
		return recipient{}, store.ErrRunChanged
	}
	if len(to.talks) == 0 {
		return recipient{}, ErrNoConversation
	}
	if len(to.talks) != 1 {
		return recipient{}, RestartRefused{store.RefusedUnchecked}
	}
	if to.talks[0].id != row.ConversationID || to.row.ConversationID != row.ConversationID {
		return recipient{}, store.ErrStateChanged
	}
	if queued, err := s.queueOf(ctx, to); err != nil {
		return recipient{}, RestartRefused{store.RefusedUnchecked}
	} else if len(queued) > 0 {
		return recipient{}, RestartRefused{store.RefusedQueue}
	}
	return to, nil
}

// restartModel keeps the observed setup, since a model chosen in the terminal need not be
// recorded in the ledger. Some screen names need the agent's own list to resolve to an ID.
func (s *Supervisor) restartModel(ctx context.Context, row store.Session, run store.Run, talk conversation, screen harness.SetupShown) (string, bool) {
	if _, ok := s.reportOf(row.ID); ok {
		return s.withLastSettings(ctx, row).Model, true // the user's own choice, by the name it was made with
	}
	file := chat.File{ID: talk.id, Path: talk.path, Format: harness.FormatOf(row.Harness), Started: run.StartedAt}
	if launched := harness.ModelsOf(row.Harness).Launched; launched != nil {
		file.Launched = launched(run.Argv, talk.id)
	}
	page, err := chat.Latest(file)
	if err != nil {
		return "", false
	}
	var told harness.Setup
	if page.Setup != nil {
		told = page.Setup.Setup
	}
	shown := screen.Now
	if shown.Model == "" && told.Model == "" && run.Kind != store.RunResume {
		shown = screen.Began
	}
	name := cmp.Or(shown.Model, told.Model)
	if told.ModelID != "" && name == told.Model && validModel(told.ModelID) {
		model := told.ModelID
		if inWindow := harness.ModelsOf(row.Harness).InWindow; inWindow != nil {
			window := cmp.Or(shown.Window, told.Window)
			// Short launch aliases such as sonnet[1m] do not name a specific
			// release. Keep their requested window when the same family is in use.
			if window == "" && row.Model != "" && inWindow(row.Model, harness.WindowLarger) == row.Model &&
				strings.HasPrefix(name, harness.ModelName(row.Model)+" ") {
				window = harness.WindowLarger
			}
			model = inWindow(model, window)
		}
		return model, validModel(model)
	}
	if name == "" || strings.EqualFold(name, harness.ModelName(row.Model)) {
		return row.Model, true
	}
	models, err := s.menuModels(ctx, row.ID)
	if err != nil {
		return "", false
	}
	return modelNamed(models, name, cmp.Or(shown.Window, told.Window))
}

func modelNamed(models []harness.Model, name string, window harness.Window) (string, bool) {
	id := ""
	for _, model := range models {
		if !strings.EqualFold(model.Runs, name) || window != "" && model.Window != "" && model.Window != window {
			continue
		}
		candidate := cmp.Or(model.Resolved, model.ID)
		if !validModel(candidate) || id != "" && id != candidate {
			return "", false
		}
		id = candidate
	}
	return id, id != ""
}

// readyToRestart checks that replacing a run does not interrupt a turn, a question,
// or a shell command. The caller holds the session's locks.
func (s *Supervisor) readyToRestart(ctx context.Context, id string, strict bool) (recipient, store.MessageRefusal) {
	to, refusal, err := s.idleRecipient(ctx, id, errand{over: turnOver, byUser: true})
	if err != nil {
		log.Printf("restart: session=%s check failed: %v", id, err)
		return recipient{}, store.RefusedUnchecked
	}
	if refusal != "" {
		return recipient{}, refusal
	}
	process, err := s.untoldBusy(to)
	if err != nil && strict {
		return recipient{}, store.RefusedUnchecked
	}
	if process.Busy() || s.lines.of(id) != nil {
		return recipient{}, store.RefusedBusy
	}
	return to, ""
}
