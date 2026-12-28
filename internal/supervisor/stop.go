package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/envelope"
	"github.com/engeloded/helmyard/internal/procfs"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

const (
	// stopTimeout bounds one attempt to end a session.
	stopTimeout = 30 * time.Second
	// stopGrace is how long processes get to end by themselves.
	stopGrace = 3 * time.Second
	// forceTime is enough to end processes that do not end by themselves.
	forceTime = 4 * stopGrace
	// recordWait is how long the pane's script gets to record the end of its agent.
	recordWait = time.Second
)

// KillOptions narrows a kill.
type KillOptions struct {
	// RequestID identifies the request. Repeating it never stops a later run. Empty means
	// a new request.
	RequestID string
	// RunID, when set, limits the kill to this run; store.ErrRunChanged tells of a newer one.
	RunID string
}

// KillResult is what became of a request to stop a session.
type KillResult struct {
	Session store.Session
	// Done means that nothing of the session is left. Otherwise the kill is on record, and
	// Reconcile finishes it.
	Done bool
	// Reason says why it is not done yet.
	Reason string
}

// Kill stops a session with everything it started. Once the ledger has accepted the
// request it is carried out, also when the caller goes away or the daemon restarts.
func (s *Supervisor) Kill(ctx context.Context, id string, o KillOptions) (KillResult, error) {
	release, err := s.runs.acquire(ctx, id)
	if err != nil {
		return KillResult{}, err
	}
	defer release()
	if o.RequestID == "" {
		o.RequestID = uuid.NewString()
	}
	return s.killLocked(ctx, id, o)
}

func (s *Supervisor) killLocked(ctx context.Context, id string, o KillOptions) (KillResult, error) {
	s.learnBeforeKill(ctx, id)
	owner := uuid.NewString()
	kill, err := s.cfg.Store.AcceptKill(store.KillRequest{SessionID: id, RequestID: o.RequestID, Owner: owner, RunID: o.RunID})
	if err != nil {
		return KillResult{}, err
	}
	switch kill.Status {
	case store.KillSettled:
		return KillResult{Session: kill.Session, Done: true}, nil
	case store.KillHeld:
		return KillResult{Session: kill.Session, Reason: "another request is stopping it"}, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	err = s.withLease(ctx, func() error { return s.cfg.Store.RenewKill(id, owner) }, func(ctx context.Context) error {
		return s.endRunOrAgent(ctx, kill.Session, kill.RunID)
	})
	if err != nil {
		if postponeErr := s.cfg.Store.PostponeKill(id, owner, err.Error()); postponeErr != nil {
			return KillResult{}, errors.Join(err, postponeErr)
		}
		return KillResult{Session: kill.Session, Reason: err.Error()}, nil
	}
	done, err := s.cfg.Store.CompleteKill(id, owner)
	if err != nil {
		return KillResult{}, err
	}
	return KillResult{Session: done, Done: true}, nil
}

// endRunOrAgent ends a run, or at least its processes where the terminal is out of reach or its
// name taken: the agent must not work on until the rest is proved.
func (s *Supervisor) endRunOrAgent(ctx context.Context, row store.Session, runID string) error {
	err := s.endRun(ctx, row, runID)
	if err == nil {
		return nil
	}
	return errors.Join(err, s.endWithoutTerminal(ctx, runID))
}

// learnBeforeKill looks for the conversation one last time: without its id the session
// could not be resumed. The kill does not depend on it.
func (s *Supervisor) learnBeforeKill(ctx context.Context, id string) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return
	}
	_, _ = s.learnConversation(ctx, row, run.ID)
}

// endRun ends a run and proves that nothing of it is left: not its permission to start,
// not its terminal, not its processes. The caller holds the session's lock.
func (s *Supervisor) endRun(ctx context.Context, row store.Session, runID string) error {
	// First, so a pane that still comes up finds nothing to start.
	if err := envelope.Revoke(s.launch, runID); err != nil {
		return err
	}
	if err := s.clearName(ctx, row); err != nil {
		return err
	}
	// The terminal can be gone and an agent still run, if tmux was killed.
	if err := procfs.End(ctx, stopGrace, func() ([]procfs.Process, error) { return s.processesOf(runID, 0) }); err != nil {
		return fmt.Errorf("supervisor: end session %s: %w", row.ID, err)
	}
	s.kin.Forget(runID)
	if _, err := s.noteExit(row.ID, runID); err != nil {
		return err
	}
	return s.dropExit(runID)
}

// endWithoutTerminal ends all that carry the run's id and all below them, without asking tmux.
// What was started without the environment is only found while its parent lives, so it is listed first.
func (s *Supervisor) endWithoutTerminal(ctx context.Context, runID string) error {
	marked, err := s.processesOf(runID, 0)
	if err != nil {
		return err
	}
	all, err := withBelow(marked)
	if err != nil {
		return err // the retry can still find what is below a parent that lives
	}
	// Asked only now, for to list them takes time. A parent that ends when none is left to force
	// its children would hide them from the retry.
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < forceTime {
		return errors.New("supervisor: no time is left to end its processes")
	}
	return s.endAll(ctx, runID, all, 0)
}

// withBelow adds to the processes all that is below them.
func withBelow(processes []procfs.Process) ([]procfs.Process, error) {
	var all []procfs.Process
	for _, p := range processes {
		tree, err := procfs.Tree(p.PID)
		if err != nil {
			return nil, err
		}
		if len(tree) == 0 || tree[0] != p {
			continue // it ended meanwhile
		}
		for _, below := range tree {
			if !slices.Contains(all, below) {
				all = append(all, below)
			}
		}
	}
	return notOfDaemon(all)
}

// notOfDaemon leaves out this daemon with what it runs: started from a session, it still is no
// part of that.
func notOfDaemon(all []procfs.Process) ([]procfs.Process, error) {
	var out []procfs.Process
	for _, p := range all {
		own, err := ofDaemon(p.PID)
		if err != nil {
			return nil, err
		}
		if !own {
			out = append(out, p)
		}
	}
	return out, nil
}

// ofDaemon tells whether the process is this daemon or below it.
func ofDaemon(pid int) (bool, error) {
	for pid > 1 {
		if pid == os.Getpid() {
			return true, nil
		}
		stat, err := procfs.ReadStat(pid)
		if procfs.Exited(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		pid = stat.Parent
	}
	return false, nil
}

// clearName ends the tmux session that has the row's name, whichever run of the row it is.
func (s *Supervisor) clearName(ctx context.Context, row store.Session) error {
	terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil || !found {
		return err
	}
	if err := s.checkOwn(row, terminal); err != nil {
		return err
	}
	return s.endTerminal(ctx, row, terminal)
}

// checkOwn refuses a tmux session that was not started for this row.
func (s *Supervisor) checkOwn(row store.Session, terminal tmux.Session) error {
	if terminal.RunID != "" {
		run, err := s.cfg.Store.GetRun(terminal.RunID)
		if err == nil && run.SessionID == row.ID {
			return nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return fmt.Errorf("%w: %s", ErrForeignTerminal, terminal.Name)
}

// endTerminal ends a tmux session with all its processes. The agent goes first, while the
// pane's script can still record how it ended. A shell ignores the request to end, so its
// terminal is closed right away, on which it ends as it would with any window.
func (s *Supervisor) endTerminal(ctx context.Context, row store.Session, terminal tmux.Session) error {
	if pane, ok := terminal.AgentPane(); ok && !row.Harness.IsShell() {
		if err := s.endAgent(ctx, terminal.RunID, pane); err != nil {
			return err
		}
	}
	var all []procfs.Process
	for _, pane := range terminal.Panes {
		tree, err := procfs.Tree(pane.PID)
		if err != nil {
			return err
		}
		all = append(all, tree...)
	}
	if err := s.cfg.Tmux.Kill(ctx, terminal.Name, terminal.RunID); err != nil {
		return err
	}
	if err := s.endAll(ctx, terminal.RunID, all, 0); err != nil {
		return fmt.Errorf("supervisor: end terminal %s: %w", terminal.Name, err)
	}
	after, found, err := s.cfg.Tmux.Session(ctx, terminal.Name)
	if err != nil {
		return err
	}
	if found && after.RunID == terminal.RunID {
		return fmt.Errorf("supervisor: tmux kept the session %s", terminal.Name)
	}
	return nil
}

func (s *Supervisor) endAgent(ctx context.Context, runID string, pane tmux.Pane) error {
	tree, err := procfs.Tree(pane.PID)
	if err != nil || len(tree) < 2 {
		return err
	}
	if _, ended, _ := s.readExit(runID); ended {
		return nil // what is below the pane now is the user's shell
	}
	if err := s.endAll(ctx, runID, tree[1:], pane.PID); err != nil {
		return fmt.Errorf("supervisor: end the agent: %w", err)
	}
	for deadline := time.Now().Add(recordWait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, ended, _ := s.readExit(runID); ended {
			break
		}
	}
	return nil
}

// endAll ends the listed processes and all that carry the run's id. The list has those that
// were started without the environment, the id those that left the process tree. The script
// of the pane, 0 for none, is spared: it still has to record how the agent ended.
func (s *Supervisor) endAll(ctx context.Context, runID string, listed []procfs.Process, pane int) error {
	return procfs.End(ctx, stopGrace, func() ([]procfs.Process, error) {
		left, err := procfs.StillAlive(listed)
		if err != nil {
			return nil, err
		}
		own, err := s.processesOf(runID, pane)
		if err != nil {
			return nil, err
		}
		for _, p := range own {
			if !slices.Contains(left, p) && p.PID != pane {
				left = append(left, p)
			}
		}
		return left, nil
	})
}

// processesOf finds what carries the run's id, or is known to descend from what does. Of
// the latter it leaves out what the pane's script, 0 for none, runs itself.
func (s *Supervisor) processesOf(runID string, pane int) ([]procfs.Process, error) {
	marked, err := procfs.WithEnv(tmux.RunEnv, runID)
	if err != nil {
		return nil, err
	}
	kin, err := s.kin.Of(runID)
	if err != nil {
		return nil, err
	}
	if kin, err = notOfScript(kin, pane); err != nil {
		return nil, err
	}
	for _, p := range kin {
		if !slices.Contains(marked, p) {
			marked = append(marked, p)
		}
	}
	return notOfDaemon(marked)
}

// notOfScript leaves out the direct children of the pane's script, such as the mv that puts the
// exit record in place.
func notOfScript(all []procfs.Process, pane int) ([]procfs.Process, error) {
	if pane == 0 {
		return all, nil
	}
	var out []procfs.Process
	for _, p := range all {
		stat, err := procfs.ReadStat(p.PID)
		if procfs.Exited(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if stat.Parent != pane {
			out = append(out, p)
		}
	}
	return out, nil
}

// follow remembers what descends from the run's pane, where that is needed. A failure only
// makes a later stop less thorough, so it is logged.
func (s *Supervisor) follow(terminal tmux.Session) {
	pane, ok := terminal.AgentPane()
	if !ok || !s.kin.Needed() {
		return
	}
	if err := s.kin.Follow(terminal.RunID, pane.PID); err != nil {
		log.Printf("run %s: its processes: %v", terminal.RunID, err)
	}
}

// Delete removes a dead session from the ledger. The agent's own files stay.
func (s *Supervisor) Delete(ctx context.Context, id string) error {
	release, err := s.runs.acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, err := s.settle(ctx, id)
	if err != nil {
		return err
	}
	if row.State != store.StateDead {
		return ErrNotDead
	}
	owner := uuid.NewString()
	if err := s.cfg.Store.BeginDelete(id, owner); err != nil {
		return err
	}
	if err := s.removeTraces(ctx, row); err != nil {
		return errors.Join(err, s.cfg.Store.AbortDelete(id, owner))
	}
	return s.cfg.Store.FinishDelete(id, owner)
}

func (s *Supervisor) removeTraces(ctx context.Context, row store.Session) error {
	if err := s.clearName(ctx, row); err != nil {
		return err
	}
	runs, err := s.cfg.Store.ListRuns(row.ID)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := errors.Join(envelope.Revoke(s.launch, run.ID), s.dropExit(run.ID)); err != nil {
			return err
		}
	}
	return nil
}
