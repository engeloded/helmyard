package supervisor

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// serversStart is how long after its start an agent may still start its own helpers, such as MCP
// servers. What a Codex starts later and leaves running is taken for work.
var serversStart = time.Minute

// leftWorkCeiling is how long that counts after the end of the turn, as with the background work
// that the watcher sees: a server that nobody ends must not keep the session forever.
const leftWorkCeiling = time.Hour

// StopIfDone stops a temporary session whose last turn finished, and that nobody used and nothing was
// left to do in, for at least idle. In doubt it goes on. The daemon asks for it again and again, so
// it reports only whether the session was stopped.
func (s *Supervisor) StopIfDone(ctx context.Context, id string, idle time.Duration) (bool, error) {
	release, ok := s.holdKeys(id)
	if !ok {
		return false, nil // it is being written to, started or stopped
	}
	defer release()
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || !row.Temporary || row.State != store.StateRunning {
		return false, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return false, err
	}
	if done, err := s.isDone(ctx, id, run, idle); err != nil || !done {
		return false, err
	}
	// Last, since a message is accepted without the session's lock.
	if waits, err := s.hasMail(id); err != nil || waits {
		return false, err
	}
	result, err := s.killLocked(ctx, id, KillOptions{RequestID: store.DoneRequest(run.ID), RunID: run.ID})
	if err != nil {
		return false, err
	}
	if !result.Done {
		log.Printf("session %s: its work is done, but it is not stopped yet: %s", id, result.Reason)
	}
	return result.Done, nil
}

// isDone looks at the session itself. The caller holds its locks.
func (s *Supervisor) isDone(ctx context.Context, id string, run store.Run, idle time.Duration) (bool, error) {
	to, refusal, err := s.idleRecipient(ctx, id, errand{over: turnFinished})
	if errors.Is(err, errNoConversation) {
		return false, nil // its first turn is still to come
	}
	if err != nil || refusal != "" || to.runID != run.ID || len(to.talks) == 0 {
		return false, err
	}
	since := run.StartedAt
	for _, talk := range to.talks {
		at, ended, err := harness.TurnEnd(talk.path)
		if err != nil || !ended {
			return false, err // also before the first turn: its work is still to come
		}
		since = later(since, at)
	}
	used, err := s.lastUsed(ctx, to)
	if err != nil {
		return false, err
	}
	if time.Since(later(since, used)) < idle {
		return false, nil
	}
	if busy, err := s.hasWork(ctx, to); err != nil || busy || s.lines.of(id) != nil {
		return false, err
	}
	if to.row.Harness != store.HarnessCodex || time.Since(since) >= leftWorkCeiling {
		return true, nil
	}
	left, err := startedAfter(to.pane.PID, run.StartedAt.Add(serversStart))
	return !left, err
}

// lastUsed is when somebody last typed in the session's terminal, in the app or in tmux.
func (s *Supervisor) lastUsed(ctx context.Context, to recipient) (time.Time, error) {
	var last time.Time
	for _, v := range s.viewers.of(to.row.ID) {
		last = later(last, v.lastUse())
	}
	clients, err := s.screens.Clients(ctx, to.row.TmuxSession)
	if err != nil {
		return time.Time{}, err
	}
	for _, client := range clients {
		if !s.viewers.ownsPID(client.PID) {
			last = later(last, client.UsedAt)
		}
	}
	return last, nil
}

// hasMail reports that a message to or from the session is under way.
func (s *Supervisor) hasMail(id string) (bool, error) {
	open, err := s.cfg.Store.OpenMail()
	return slices.ContainsFunc(open, func(m store.Mail) bool { return m.Recipient == id || m.Sender == id }), err
}

// startedAfter reports that something below the process started after that time and still runs.
func startedAfter(pid int, after time.Time) (bool, error) {
	tree, err := procfs.Tree(pid)
	if err != nil {
		return false, err
	}
	for _, p := range tree {
		at, err := p.StartedAt()
		if procfs.Exited(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if at.After(after) {
			return true, nil
		}
	}
	return false, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// keepForUser makes a temporary session a normal one, since the user goes on with it.
func (s *Supervisor) keepForUser(id string) {
	row, err := s.cfg.Store.GetSession(id)
	if err == nil && row.Temporary {
		_, err = s.cfg.Store.SetTemporary(id, false)
	}
	if err != nil {
		log.Printf("session %s: whether it is temporary: %v", id, err)
	}
}
