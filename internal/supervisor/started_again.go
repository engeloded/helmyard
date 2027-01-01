package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// agentPane is where the agent of a session is.
type agentPane struct {
	// Pane is the session's own. Its PID is that of the process to look for the agent from.
	tmux.Pane
	// again is the agent that the user started in the shell which the first one left, zero while
	// that one runs.
	again procfs.Process
}

// agentIn finds the agent of a live session. there is false when only a shell is left, or a pane
// that the user split off.
func (s *Supervisor) agentIn(row store.Session, terminal tmux.Session) (agent agentPane, there bool, err error) {
	pane, ok := terminal.AgentPane()
	if !ok {
		return agentPane{}, false, nil
	}
	if _, ended, err := s.readExit(terminal.RunID); err != nil || !ended {
		return agentPane{Pane: pane}, err == nil, err
	}
	if row.Harness.IsShell() {
		return agentPane{}, false, nil
	}
	record, err := os.Stat(s.exitFile(terminal.RunID))
	if errors.Is(err, fs.ErrNotExist) { // the session is being resumed
		return agentPane{}, false, nil
	}
	if err != nil {
		return agentPane{}, false, fmt.Errorf("supervisor: exit record: %w", err)
	}
	again, there, err := harness.StartedAgain(row.Harness, s.configDir(row), pane.PID, record.ModTime())
	if err != nil || !there {
		return agentPane{}, false, err
	}
	pane.PID = again.PID
	return agentPane{Pane: pane, again: again}, true, nil
}

// byHand reports that the user started the agent.
func (a agentPane) byHand() bool { return a.again != procfs.Process{} }

// inFront reports that the agent, if the user started it, still is what gets the keys.
func (a agentPane) inFront() bool {
	if !a.byHand() {
		return true
	}
	stat, err := procfs.ReadStat(a.again.PID)
	return err == nil && stat.Process == a.again && !stat.Ended && stat.InFront
}

// startedAt is when the agent started, given when the run did.
func (a agentPane) startedAt(run time.Time) time.Time {
	if !a.byHand() {
		return run
	}
	at, err := a.again.StartedAt()
	if err != nil {
		return run
	}
	return at
}

// AgentEnded reports that the agent of the session's current run has ended, also before a
// reconcile noted it, and that the user started no other in its place. It is true along with an
// error when only that is not known.
func (s *Supervisor) AgentEnded(id string) (bool, error) {
	_, ended, err := s.AgentRun(id)
	return ended, err
}

// AgentRun gives a run ID while the original agent has no recorded exit. When it has exited,
// ended says whether the user has left the terminal without starting another agent there.
func (s *Supervisor) AgentRun(id string) (runID string, ended bool, err error) {
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return "", false, err
	}
	if _, ended, err := s.readExit(run.ID); err != nil {
		return "", false, err
	} else if !ended {
		return run.ID, false, nil
	}
	row, terminal, err := s.terminalOf(context.Background(), id)
	if errors.Is(err, ErrNoTerminal) || errors.Is(err, ErrStopping) {
		return "", true, nil
	}
	if err != nil {
		return "", true, err
	}
	_, there, err := s.agentIn(row, terminal)
	return "", !there, err
}

// settleAgain keeps on record whether an agent runs that the user started after the first one of the
// run ended. As with that one, an end that the shutdown of the host may have caused is left out.
func (s *Supervisor) settleAgain(ctx context.Context, row store.Session, terminal tmux.Session) error {
	if _, ended, err := s.readExit(terminal.RunID); err != nil || !ended {
		return err
	}
	_, there, err := s.agentIn(row, terminal)
	if err != nil {
		return err
	}
	known, err := s.cfg.Store.RunsAgain(row.ID, terminal.RunID)
	if err != nil || known == there {
		return err
	}
	if !there {
		if err := s.checkHostUp(ctx); err != nil {
			return err
		}
	}
	return s.cfg.Store.NoteAgain(row.ID, terminal.RunID, there)
}
