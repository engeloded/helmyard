package supervisor

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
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
	last := s.lastReport(id)
	s.heard.Store(id, time.Now())
	if !said.IsNews() && last.RunID == said.Run && last.Model == said.Model && last.Mode == said.Mode {
		return nil // it only says that it is still there
	}
	// One that started with a named model has no other for its default, whatever that is by now. Claude
	// itself tells of a name for two models only which one runs.
	if named := harness.ClaudeModelOption(run.Argv); named != "" &&
		(claudemod.IsTwoModels(said.Began) || row.Model == "" && claudemod.IsTwoModels(named)) {
		said.Began = named
	}
	isLate := false
	err = s.changeSettings(ctx, id, run.ID, func(seen settingsSeen) settingsSeen {
		isLate = said.Choice != nil && seen.isNewerThan(*said.Choice)
		return settingsAfter(row, run, seen, said)
	})
	if err != nil {
		return err
	}
	return s.cfg.Store.SetReport(id, reportAfter(s.lastReport(id), said, isLate))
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
// isLate says that the user has made another choice since the one in it.
func reportAfter(last store.Report, said claudemod.Report, isLate bool) store.Report {
	next := store.Report{RunID: said.Run, Model: said.Model, Mode: said.Mode, Usual: said.Began}
	if last.RunID == said.Run {
		// A Claude that starts itself again tells of a start again, which is none of the session.
		next.Usual, next.Effort = last.Usual, last.Effort
	}
	if said.Choice != nil {
		next.Usual, next.Effort = said.Choice.Model, ""
	}
	// A name goes with its model wherever that is from. The default is for the other service to say.
	if isDefault := said.Choice == nil && said.Began != "" || said.Choice != nil && said.Choice.Asked == nil; isLate || said.Elsewhere && isDefault {
		next.Usual = ""
	}
	if said.Effort != nil {
		next.Effort = said.Effort.Level
	}
	return next
}

// settingsAfter are the session's settings after a report. Only a choice of the user changes the
// model, and one that was told late does not undo what came after it.
func settingsAfter(row store.Session, run store.Run, set settingsSeen, said claudemod.Report) settingsSeen {
	mode := lastMode(row.With(set.Settings), chat.LastSetup{Mode: harness.ClaudeReported(said.Model, said.Mode, "").Mode})
	// Claude has no way to its most permissive mode when it was started without it.
	if mode != store.PermissionYolo || slices.Contains(harness.ModesOf(row.Harness, run.Argv).Offered, mode) {
		set.PermissionMode = mode
	}
	if e := said.Effort; e != nil && !set.modelAt.After(time.UnixMilli(e.At)) {
		set.Effort = e.Level
	}
	if c := said.Choice; c != nil && !set.isNewerThan(*c) {
		set.Model, set.modelAt = "", earlier(time.UnixMilli(c.At), time.Now())
		if c.Asked != nil && *c.Asked != defaultModel && validModel(*c.Asked) {
			set.Model = *c.Asked
		}
	}
	return set
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// isNewerThan reports that the user has chosen a model since. The conversation tells of the same choice
// too, a little later and with no more than the readable name.
func (seen settingsSeen) isNewerThan(c claudemod.Choice) bool {
	if !seen.modelAt.After(time.UnixMilli(c.At)) {
		return false
	}
	same := seen.chosen != nil && seen.chosen.Asked == "" && !seen.chosen.Usual &&
		c.Asked != nil && *c.Asked != defaultModel && harness.ModelName(c.Model) == seen.chosen.Name
	return !same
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
	if row.Model == "" || claudemod.IsTwoModels(row.Model) {
		return false
	}
	told, ok := s.reportOf(row.ID)
	return ok && harness.ModelName(told.Usual) == name
}

// reportsLast is how long a report holds when none follows, for which the plugin always sees.
const reportsLast = 2*claudemod.StillHere + 10*time.Second

// isHeard reports that the agent of a session still tells of each change. One that SessionBay was
// started after has as long to say so.
func (s *Supervisor) isHeard(id string) bool {
	at := s.startedAt
	if heard, ok := s.heard.Load(id); ok {
		at = heard.(time.Time)
	}
	return time.Since(at) < reportsLast
}

// setupReported is reportOf as Chat shows it, empty for nothing. Without further reports the
// conversation and the screen know better.
func (s *Supervisor) setupReported(id string) harness.Setup {
	report, ok := s.reportOf(id)
	if !ok || !s.isHeard(id) {
		return harness.Setup{}
	}
	return harness.ClaudeReported(report.Model, report.Mode, report.Effort)
}

// SetupReported is what the agent in this conversation has told of what it runs with, nil for nothing.
// It is not known of an agent that the user started by hand.
func (s *Supervisor) SetupReported(id string, file chat.File) *harness.Setup {
	if file.Started.IsZero() || file.ByHand {
		return nil
	}
	set := s.setupReported(id)
	if set == (harness.Setup{}) {
		return nil
	}
	return &set
}

// modelToStart names the model that the agent's default stood for, where the user chose none. By now
// the default can be another one, and the session would move to it. Where Claude has the models of
// another service by now, it does: that one may not have it. hasOwnModels is asked last, as it takes
// longest.
func (s *Supervisor) modelToStart(spec AgentSpec, row store.Session, last store.Run, hasOwnModels func() bool) string {
	isConfigured := spec.OtherProvider || harness.ClaudeModelOption(spec.Command) != "" || spec.Env[harness.ClaudeModelEnv] != ""
	if row.Model != "" || row.Harness != store.HarnessClaude || isConfigured {
		return row.Model
	}
	report := s.lastReport(row.ID)
	// A run that told nothing, as one that ended at once, has the model still if it was started with it.
	if report.RunID != last.ID && harness.ClaudeModelOption(last.Argv) != report.Usual || report.Usual == "" || !validModel(report.Usual) || hasOwnModels() {
		return ""
	}
	return report.Usual
}

// hasOwnModels looks that up once, as the agent itself would.
func (s *Supervisor) hasOwnModels(spec AgentSpec, row store.Session) func() bool {
	return sync.OnceValue(func() bool {
		return harness.ClaudeHasOwnModels(s.configDir(row), s.agentVariables(context.Background(), spec, harness.ClaudeServiceNames))
	})
}
