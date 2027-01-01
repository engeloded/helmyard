package supervisor

import (
	"context"
	"log"
	"os"
	"slices"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// withLastSettings is the session with the model, effort and permission mode that its last run had at
// the end. The user can change them in the terminal, where only the conversation tells. What that does
// not say, or cannot be read, stays as the ledger has it: no resume fails for it.
func (s *Supervisor) withLastSettings(ctx context.Context, row store.Session) store.Session {
	return s.lastSettings(ctx, row, false)
}

// withLastMode is withLastSettings for the permission mode only, which is quick.
func (s *Supervisor) withLastMode(ctx context.Context, row store.Session) store.Session {
	return s.lastSettings(ctx, row, true)
}

func (s *Supervisor) lastSettings(ctx context.Context, row store.Session, onlyMode bool) store.Session {
	if row.Harness.IsShell() || row.ConversationID == "" {
		return row
	}
	run, since, err := s.settingsSince(row.ID)
	if err != nil {
		log.Printf("session %s: its last settings: %v", row.ID, err)
		return row
	}
	if since.Equal(run.StartedAt) {
		row.PermissionMode = keptMode(row, harness.ModeBegun(row.Harness, run.Argv))
	}
	path, err := s.TranscriptPath(row)
	if err != nil || path == "" {
		return row
	}
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(since) {
		return row // nothing was said since
	}
	said, err := chat.ReadLastSetup(chat.File{ID: row.ConversationID, Path: path, Format: harness.FormatOf(row.Harness), Started: since}, onlyMode)
	if err != nil {
		log.Printf("session %s: its last settings: %v", row.ID, err)
		return row
	}
	row.PermissionMode = lastMode(row, said)
	if onlyMode {
		return row
	}
	row.Model = s.lastModel(ctx, row, said)
	if said.Effort != "" && effortPattern.MatchString(said.Effort) {
		row.Effort = said.Effort
	}
	return row
}

// settingsSince is the last run of a session, and since when its conversation can know better than
// the ledger what it has.
func (s *Supervisor) settingsSince(id string) (store.Run, time.Time, error) {
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return run, time.Time{}, err
	}
	noted, err := s.cfg.Store.SettingsNoted(id, run.ID)
	if noted.Before(run.StartedAt) {
		noted = run.StartedAt
	}
	return run, noted, err
}

// keptMode is the mode that the session's agent was seen in. "" says nothing, and a mode that the
// agent has no option for stays what the user asked for.
func keptMode(row store.Session, seen store.PermissionMode) store.PermissionMode {
	if seen == "" || harness.ModeFor(row.Harness, row.PermissionMode) == seen {
		return row.PermissionMode
	}
	return seen
}

// lastMode never gives an agent more freedom than it was seen with.
func lastMode(row store.Session, said chat.LastSetup) store.PermissionMode {
	if said.Mode == "" {
		return row.PermissionMode
	}
	mode := harness.ModeSaid(row.Harness, said.Mode)
	if mode == "" { // one that no session is started with
		mode = store.PermissionAsk
		if !harness.AsksLess(mode, row.PermissionMode) {
			return row.PermissionMode
		}
	}
	if said.ModeUnsure && harness.AsksLess(row.PermissionMode, mode) {
		return row.PermissionMode
	}
	return keptMode(row, mode)
}

// lastModel is the model that the user chose last. A short name such as "opus", and the agent's own
// default, stay what they are unless the user changed them.
func (s *Supervisor) lastModel(ctx context.Context, row store.Session, said chat.LastSetup) string {
	if harness.EffortNeedsModel(row.Harness) { // Codex goes on with that of the conversation by itself
		if row.Model == "" || said.ModelID == "" || !validModel(said.ModelID) {
			return row.Model
		}
		return said.ModelID
	}
	chosen := said.Chosen
	if chosen != nil && chosen.Asked == "" && !chosen.Usual && s.hasReportedChoice(row, chosen.Name) {
		return row.Model // which has it by the name that the user chose
	}
	switch {
	case chosen == nil:
		return row.Model
	case chosen.Usual || chosen.Asked == defaultModel:
		return ""
	case chosen.Asked != "" && validModel(chosen.Asked):
		return chosen.Asked
	case chosen.ID != "" && validModel(chosen.ID):
		return harness.ModelsOf(row.Harness).InWindow(chosen.ID, chosen.Window)
	}
	// It has not answered yet, so the conversation has only its readable name.
	models, err := s.AgentModels(ctx, row.Agent)
	if err == nil {
		if id, ok := modelNamed(models, chosen.Name, chosen.Window); ok {
			return id
		}
	}
	log.Printf("session %s: the model chosen last is not known, so it keeps the one before: %v", row.ID, err)
	return row.Model
}

// noteSettings has the ledger know what the agent of a running session was just seen to have, along
// with what its conversation says of the rest. A change that no message follows can be lost there.
func (s *Supervisor) noteSettings(ctx context.Context, row store.Session, change func(store.Settings) store.Settings) {
	release, err := s.noting.acquire(ctx, row.ID)
	if err == nil {
		defer release()
		var run store.Run
		if run, err = s.cfg.Store.LatestRun(row.ID); err == nil {
			err = s.changeSettings(ctx, row.ID, run.ID, change)
		}
	}
	if err != nil {
		log.Printf("session %s: a resume will not have its new settings: %v", row.ID, err)
	}
}

// changeSettings is noteSettings for a caller that holds the lock for it, and for that run only.
func (s *Supervisor) changeSettings(ctx context.Context, id, runID string, change func(store.Settings) store.Settings) error {
	now := time.Now()
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return err
	}
	_, err = s.cfg.Store.NoteSettings(id, runID, change(s.withLastSettings(ctx, row).Settings()), now)
	return err
}

// beginResume claims the next run of a session, which starts with these settings. What the agent
// before it still has to say of its own comes too late then.
func (s *Supervisor) beginResume(ctx context.Context, row store.Session, set store.Settings, run store.Run) (store.Session, error) {
	release, err := s.noting.acquire(ctx, row.ID)
	if err != nil {
		return store.Session{}, err
	}
	defer release()
	if _, err := s.cfg.Store.SetSettings(row.ID, set); err != nil {
		return store.Session{}, err
	}
	return s.cfg.Store.BeginResume(row.State, run)
}

// followSettings notes what the agent had in the conversation that it has left for another one.
func (s *Supervisor) followSettings(ctx context.Context, left store.Session, runID string) {
	release, err := s.noting.acquire(ctx, left.ID)
	if err != nil {
		return // the daemon ends
	}
	defer release()
	_, since, err := s.settingsSince(left.ID)
	if err != nil {
		log.Printf("session %s: its last settings: %v", left.ID, err)
		return
	}
	path, err := s.TranscriptPath(left)
	if err != nil || path == "" {
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().After(since) {
		return
	}
	if _, err := s.cfg.Store.NoteSettings(left.ID, runID, s.withLastSettings(ctx, left).Settings(), info.ModTime()); err != nil {
		log.Printf("session %s: its last settings: %v", left.ID, err)
	}
}

// argvBuilder is how a run's command line is made: harness.LaunchArgv or harness.ResumeArgv.
type argvBuilder = func(store.Harness, harness.Options) ([]string, error)

// keepingBypass lets the next run change to all that the one before could change to.
func keepingBypass(build argvBuilder, before store.Run) argvBuilder {
	return func(h store.Harness, o harness.Options) ([]string, error) {
		o.MayBypass = slices.Contains(harness.ModesOf(h, before.Argv).Offered, store.PermissionYolo)
		return build(h, o)
	}
}
