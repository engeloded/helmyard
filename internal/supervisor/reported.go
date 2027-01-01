package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"slices"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/claudemod"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

var (
	// ErrStaleReport refuses what an agent says that is not the one of the session now.
	ErrStaleReport = errors.New("supervisor: a report of no agent that runs")
	// ErrEarlyReport says that the same report can be taken a moment later.
	ErrEarlyReport = errors.New("supervisor: a report from before the session is known to run")
)

// claudeCan is what the Claude that is about to start can take.
type claudeCan struct {
	name bool
	// pluginDir has the plugin that tells what Claude runs with, "" when it cannot be loaded.
	pluginDir string
}

// claudeCan asks the program itself, in the way it will be started. An older Claude ends when it gets
// an option that it does not know, and a newer one when a policy forbids the option for plugins.
func (s *Supervisor) claudeCan(ctx context.Context, spec AgentSpec, row store.Session) (can claudeCan) {
	command := slices.Clone(spec.Command)
	if len(command) == 0 {
		command = []string{"claude"}
	}
	program, err := FindProgram(command[0], s.pathOf(spec))
	if err != nil {
		return can
	}
	command[0] = program
	env := s.askingEnv(spec, row)
	version := harness.ClaudeVersion(ctx, command, row.Cwd, env)
	can.name = harness.ClaudeNaming(version)
	if s.cfg.Addr == "" || len(s.cfg.DraftKey) == 0 || !harness.ClaudeTellsSettings(version) {
		return can
	}
	dir, err := claudemod.Install(s.cfg.DataDir)
	if err != nil {
		log.Printf("session %s: its settings are read from the conversation only: %v", row.ID, err)
		return can
	}
	if harness.ClaudeTakesPlugin(ctx, command, row.Cwd, env, dir) {
		can.pluginDir = dir
	}
	return can
}

// addReportEnv tells the plugin where to report. The secret is in the environment only: a command line
// can be read by everybody on the computer.
func (s *Supervisor) addReportEnv(env map[string]string, id string, argv []string) {
	if claudemod.IsLoadedBy(argv, s.cfg.DataDir) {
		env[claudemod.URLEnv] = "http://" + s.cfg.Addr + claudemod.Path(id)
		env[claudemod.SecretEnv] = s.cfg.DraftKey.SettingsSecret(id)
	}
}

// TakeReport brings the ledger in line with what the agent of a session says that it runs with.
func (s *Supervisor) TakeReport(ctx context.Context, id string, said claudemod.Report) error {
	release, err := s.noting.acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return err
	}
	switch {
	case run.ID != said.Run || row.Harness != store.HarnessClaude:
		return ErrStaleReport
	case row.State == store.StatePending:
		return ErrEarlyReport
	case row.State != store.StateRunning:
		return ErrStaleReport
	}
	if said.Conversation != row.ConversationID && !s.isIn(ctx, row, said.Conversation) {
		return ErrEarlyReport
	}
	// One that started with a named model has no other for its default, whatever that is by now.
	if named := harness.ClaudeModelOption(run.Argv); said.Began == claudemod.TwoModels && named != "" {
		said.Began = named
	}
	report := reportAfter(s.lastReport(id), said)
	if err := s.changeSettings(ctx, id, run.ID, func(set store.Settings) store.Settings { return settingsAfter(row, run, set, said) }); err != nil {
		return err
	}
	return s.cfg.Store.SetReport(id, report)
}

// isIn reports that the agent in the session's terminal is in that conversation, which the ledger has
// yet to learn.
func (s *Supervisor) isIn(ctx context.Context, row store.Session, conversation string) bool {
	terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil || !found {
		return false
	}
	pane, there, err := s.agentIn(row, terminal)
	if err != nil || !there {
		return false
	}
	id, err := s.conversationBelow(row, pane.PID)
	return err == nil && id == conversation
}

// reportAfter is what is known of a run after its next report, which leaves out what it told before.
func reportAfter(last store.Report, said claudemod.Report) store.Report {
	next := store.Report{RunID: said.Run, Model: said.Model, Mode: said.Mode}
	if last.RunID == said.Run {
		next.Usual, next.Effort = last.Usual, last.Effort
	}
	next.Usual = cmp.Or(said.Began, next.Usual)
	if said.Choice != nil {
		next.Usual, next.Effort = said.Choice.Model, ""
	}
	next.Effort = cmp.Or(said.Effort, next.Effort)
	return next
}

// settingsAfter are the session's settings after a report. Only a choice of the user changes the model.
func settingsAfter(row store.Session, run store.Run, set store.Settings, said claudemod.Report) store.Settings {
	mode := lastMode(row.With(set), chat.LastSetup{Mode: harness.ClaudeReported(said.Model, said.Mode, "").Mode})
	// Claude has no way to its most permissive mode when it was started without it.
	if mode != store.PermissionYolo || slices.Contains(harness.ModesOf(row.Harness, run.Argv).Offered, mode) {
		set.PermissionMode = mode
	}
	if c := said.Choice; c != nil {
		set.Model = ""
		if c.Asked != nil && *c.Asked != defaultModel && validModel(*c.Asked) {
			set.Model = *c.Asked
		}
	}
	set.Effort = cmp.Or(said.Effort, set.Effort)
	return set
}

// lastReport is the newest of the session, of whichever run.
func (s *Supervisor) lastReport(id string) store.Report {
	report, err := s.cfg.Store.LastReport(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("session %s: %v", id, err)
	}
	return report
}

// reportOf is what the session's last run has told, false when it told nothing.
func (s *Supervisor) reportOf(id string) (store.Report, bool) {
	report := s.lastReport(id)
	if report.RunID == "" {
		return report, false
	}
	run, err := s.cfg.Store.LatestRun(id)
	return report, err == nil && run.ID == report.RunID
}

// hasReportedChoice says that the ledger's model is a name for the one that Claude calls this, as it
// said when the user chose it. A choice that leads to the same model is not reported.
func (s *Supervisor) hasReportedChoice(row store.Session, name string) bool {
	if row.Model == "" || row.Model == claudemod.TwoModels {
		return false
	}
	told, ok := s.reportOf(row.ID)
	return ok && harness.ModelName(told.Usual) == name
}

// setupReported is reportOf as Chat shows it, empty for nothing.
func (s *Supervisor) setupReported(id string) harness.Setup {
	report, ok := s.reportOf(id)
	if !ok {
		return harness.Setup{}
	}
	return harness.ClaudeReported(report.Model, report.Mode, report.Effort)
}

// SetupReported is what the agent in this conversation has told of what it runs with, nil for nothing.
// It is not known of one that the user started by hand.
func (s *Supervisor) SetupReported(id string, file chat.File) *harness.Setup {
	set := s.setupReported(id)
	if set == (harness.Setup{}) {
		return nil
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil || file.Started.Sub(run.StartedAt).Abs() > startedByUs {
		return nil
	}
	return &set
}

// modelToStart names the model that the agent's default stood for, where the user chose none. By now
// the default can be another one, and the session would move to it.
func (s *Supervisor) modelToStart(spec AgentSpec, row store.Session, last store.Run) string {
	isConfigured := harness.ClaudeModelOption(spec.Command) != "" || spec.Env[harness.ClaudeModelEnv] != ""
	if row.Model != "" || row.Harness != store.HarnessClaude || isConfigured {
		return row.Model
	}
	report := s.lastReport(row.ID)
	// A run that told nothing, as one that ended at once, has the model still if it was started with it.
	if report.RunID != last.ID && harness.ClaudeModelOption(last.Argv) != report.Usual || !validModel(report.Usual) {
		return ""
	}
	return report.Usual
}
