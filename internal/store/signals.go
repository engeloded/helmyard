package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SignalKind is what happened to a session, in the general words that others are told.
type SignalKind string

const (
	SignalStarted   SignalKind = "started"
	SignalFinished  SignalKind = "finished" // its turn
	SignalNeedsYou  SignalKind = "needs_you"
	SignalCrashed   SignalKind = "crashed"
	SignalStopped   SignalKind = "stopped"
	SignalRecovered SignalKind = "recovered"
)

// SignalKinds are all of them.
var SignalKinds = []SignalKind{SignalStarted, SignalFinished, SignalNeedsYou, SignalCrashed, SignalStopped, SignalRecovered}

// Why something happened. The reasons of what a session waits for come from the caller.
const (
	reasonNew         = "new"
	reasonResumed     = "resumed"
	reasonRequested   = "requested"
	reasonExited      = "exited"
	reasonReboot      = "reboot"
	reasonFailed      = "failed"
	reasonGone        = "terminal_gone"
	reasonStartFailed = "start_failed"
	reasonDone        = "temporary_done"
)

// donePrefix begins the request that stops a temporary session, which tells it from one of the user's
// also when another daemon finishes the stop.
const donePrefix = "temporary-done:"

// DoneRequest is the KillRequest.RequestID that stops a run of a temporary session once its work is done.
func DoneRequest(runID string) string { return donePrefix + runID }

// Signal is one thing that happened to a session. It holds nothing that an agent or a user wrote.
type Signal struct {
	ID        uint64
	SessionID string
	Kind      SignalKind
	Reason    string
	// Stands says that the session is still as the signal left it.
	Stands bool
	At     time.Time
}

// waitPrefix marks the signals that last as long as something waits. The others belong to a run.
const waitPrefix = "wait|"

// signalTx records what happened to a run, once, and ends what stood of the session before. Only
// an end of the run also ends what waits: a question at the start can be known before the start is.
func (s *Store) signalTx(tx *sql.Tx, sessionID, runID, step string, kind SignalKind, reason, now string) error {
	res, err := tx.Exec(`INSERT INTO signals(session_id,kind,reason,once,created_at) VALUES(?,?,?,?,?) ON CONFLICT(once) DO NOTHING`,
		sessionID, kind, reason, "run|"+runID+"|"+step, now)
	if err != nil {
		return fmt.Errorf("store: record that session %s %s: %w", sessionID, kind, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	s.told = true
	ended := kind == SignalCrashed || kind == SignalStopped
	if _, err := tx.Exec(`UPDATE signals SET over=1 WHERE session_id=? AND over=0 AND id<>last_insert_rowid() AND (? OR once LIKE 'run|%')`, sessionID, ended); err != nil {
		return fmt.Errorf("store: end the signals of session %s: %w", sessionID, err)
	}
	return nil
}

// signalStartTx tells that the current run of the session is up.
func (s *Store) signalStartTx(tx *sql.Tx, sessionID, runID, now string) error {
	var kind RunKind
	if err := tx.QueryRow(`SELECT kind FROM runs WHERE id=?`, runID).Scan(&kind); err != nil {
		return fmt.Errorf("store: read run: %w", err)
	}
	reason := reasonNew
	if kind == RunResume {
		reason = reasonResumed
	}
	return s.signalTx(tx, sessionID, runID, "started", SignalStarted, reason, now)
}

// signalEndTx tells how a run ended, by the first event that says so. What ends in a stop that is
// under way is told when that is done. The rules are those of CrashedSessions.
func (s *Store) signalEndTx(tx *sql.Tx, e Event, requestID, now string) error {
	var harness Harness
	var state State
	var rebooted bool
	if err := tx.QueryRow(`SELECT harness, state, EXISTS (SELECT 1 FROM boot_recoveries b WHERE b.session_id=sessions.id AND b.run_id=? AND b.state<>'back')
		FROM sessions WHERE id=?`, e.RunID, e.SessionID).Scan(&harness, &state, &rebooted); err != nil {
		return fmt.Errorf("store: read session %s: %w", e.SessionID, err)
	}
	kind, reason := SignalCrashed, ""
	switch {
	case e.Kind == EventKilled && strings.HasPrefix(requestID, donePrefix):
		kind, reason = SignalStopped, reasonDone
	case e.Kind == EventKilled:
		kind, reason = SignalStopped, reasonRequested
	case state == StateStopping:
		return nil
	case rebooted:
		kind, reason = SignalStopped, reasonReboot
	case e.Kind == EventLaunchFailed:
		reason = reasonStartFailed
	case e.Kind == EventMissing:
		reason = reasonGone
	case harness.IsShell() || e.ExitCode == nil || *e.ExitCode == 0 || *e.ExitCode == 130:
		kind, reason = SignalStopped, reasonExited
	default:
		reason = reasonFailed
	}
	return s.signalTx(tx, e.SessionID, e.RunID, "ended", kind, reason, now)
}

// Waiting is something that a session waits for now.
type Waiting struct {
	SessionID string
	Key       string // tells it from the next
	Kind      SignalKind
	Reason    string
}

// NoteWaiting records what waits that is not known yet, and ends what waits no more. waiting is
// all that waits at the moment.
func (s *Store) NoteWaiting(waiting []Waiting) error {
	return s.write(func(tx *sql.Tx, now string) error {
		keys := make([]any, 0, len(waiting))
		for _, w := range waiting {
			// A session can have been deleted since the caller looked.
			res, err := tx.Exec(`INSERT INTO signals(session_id,kind,reason,once,created_at) SELECT id,?,?,?,? FROM sessions WHERE id=?
				ON CONFLICT(once) DO NOTHING`, w.Kind, w.Reason, waitPrefix+w.Key, now, w.SessionID)
			if err != nil {
				return fmt.Errorf("store: record what session %s waits for: %w", w.SessionID, err)
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n > 0 {
				s.told = true
			}
			keys = append(keys, waitPrefix+w.Key)
		}
		// One that was not seen for a moment, such as while a file could not be read, stands again.
		in := `once IN (` + marks(len(keys)) + `)`
		if _, err := tx.Exec(`UPDATE signals SET over=0 WHERE over=1 AND `+in, keys...); err != nil {
			return fmt.Errorf("store: what waits: %w", err)
		}
		if _, err := tx.Exec(`UPDATE signals SET over=1 WHERE over=0 AND once LIKE '`+waitPrefix+`%' AND NOT `+in, keys...); err != nil {
			return fmt.Errorf("store: what waits no more: %w", err)
		}
		return nil
	})
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

// SignalFilter selects signals. The zero one selects the oldest.
type SignalFilter struct {
	After uint64
	// Sessions limits it to these, unless it is nil.
	Sessions []string
	Kinds    []SignalKind // all of them when empty
	// Standing leaves out what no longer says how its session stands.
	Standing bool
	Limit    int
}

// Signals returns what matches, oldest first, and the id to go on after: what is recorded later
// has a higher one, and nothing that matches was left out before it.
func (s *Store) Signals(ctx context.Context, f SignalFilter) (out []Signal, last uint64, err error) {
	where, args := `id>?`, []any{f.After}
	if f.Sessions != nil {
		where += ` AND session_id IN (` + marks(len(f.Sessions)) + `)`
		for _, id := range f.Sessions {
			args = append(args, id)
		}
	}
	if len(f.Kinds) > 0 {
		where += ` AND kind IN (` + marks(len(f.Kinds)) + `)`
		for _, kind := range f.Kinds {
			args = append(args, kind)
		}
	}
	if f.Standing {
		where += ` AND over=0`
	}
	err = s.Read(ctx, func(v View) error {
		if err := v.q.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='signals'),0)`).Scan(&last); err != nil {
			return fmt.Errorf("store: last signal: %w", err)
		}
		rows, err := v.q.QueryContext(ctx, `SELECT id,session_id,kind,reason,over=0,created_at FROM signals WHERE `+where+` ORDER BY id LIMIT ?`, append(args, f.Limit)...)
		if err != nil {
			return fmt.Errorf("store: signals: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var one Signal
			var at string
			if err := rows.Scan(&one.ID, &one.SessionID, &one.Kind, &one.Reason, &one.Stands, &at); err != nil {
				return fmt.Errorf("store: read signal: %w", err)
			}
			if one.At, err = time.Parse(timeFormat, at); err != nil {
				return fmt.Errorf("store: read signal: %w", err)
			}
			out = append(out, one)
		}
		return rows.Err()
	})
	if err == nil && len(out) == f.Limit && len(out) > 0 {
		last = out[len(out)-1].ID // there can be more
	}
	return out, last, err
}

// SignalsChanged returns a channel that is closed at the next new signal. Take it before Signals.
func (s *Store) SignalsChanged() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.telling == nil {
		s.telling = make(chan struct{})
	}
	return s.telling
}

// PruneSignals removes what was recorded before and no longer stands.
func (s *Store) PruneSignals(before time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`DELETE FROM signals WHERE over=1 AND created_at<?`, formatTime(before)); err != nil {
			return fmt.Errorf("store: prune signals: %w", err)
		}
		return nil
	})
}
