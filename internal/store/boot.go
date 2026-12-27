package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RecoveryState is what became of a session that a reboot closed.
type RecoveryState string

const (
	// RecoveryWaiting means it is still to be reopened, or to be decided on.
	RecoveryWaiting RecoveryState = "waiting"
	// RecoveryBack means it runs again.
	RecoveryBack RecoveryState = "back"
	// RecoveryListed means it was not reopened and the user is offered to.
	RecoveryListed RecoveryState = "listed"
	// RecoveryLeft means the session that started it came back and decides on it.
	RecoveryLeft RecoveryState = "left"
	// RecoveryClosed means it stays closed.
	RecoveryClosed RecoveryState = "closed"
)

// BootRecovery is a session that a reboot closed.
type BootRecovery struct {
	SessionID string
	// BootID is the boot that followed the reboot.
	BootID string
	// RunID is the last run that recovery knows of. A later one that came up was started by
	// someone else, or by a daemon that ended before it could say so.
	RunID   string
	Setting Recovery
	// Follows is the session whose return decides on this one, "" when it stands alone.
	Follows string
	State   RecoveryState
	// Reason says why it is listed, or why the last attempt failed.
	Reason   string
	Attempts int
}

// ClosedSession is a session with its latest run.
type ClosedSession struct {
	Session
	RunID string
}

// extraScanner reads more columns after those of a session.
type extraScanner struct {
	scanner
	extra []any
}

func (e extraScanner) Scan(dest ...any) error { return e.scanner.Scan(append(dest, e.extra...)...) }

const latestRun = `(SELECT r.id FROM runs r WHERE r.session_id=sessions.id ORDER BY r.rowid DESC LIMIT 1)`

// lastRunHas is a condition: the session's latest run has an event of the kind.
func lastRunHas(kind EventKind, and string) string {
	return `EXISTS (SELECT 1 FROM lifecycle_events e WHERE e.session_id=sessions.id AND e.run_id=` + latestRun + ` AND e.kind='` + string(kind) + `'` + and + `)`
}

// runsAgain is a condition: an agent that the user started after the run's own one had ended was not
// seen to end. and narrows which end counts.
func runsAgain(and string) string {
	return `(` + lastRunHas(EventAgentAgain, ``) + ` AND NOT ` + lastRunHas(EventAgainEnded, and) + `)`
}

// HasEvent reports whether the run has an event of the kind.
func (s *Store) HasEvent(sessionID string, kind EventKind, runID string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM lifecycle_events WHERE id=?`, EventID(sessionID, kind, runID)).Scan(&n); err != nil {
		return false, fmt.Errorf("store: look up event: %w", err)
	}
	return n > 0, nil
}

// LastBoot is the host boot recorded last, "" before the first one.
func (s *Store) LastBoot(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT boot_id FROM host_boot`).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("store: last boot: %w", err)
	}
	return id, nil
}

// ClosedByReboot lists the sessions that were open when the host went down, oldest first. It
// also finds those that were marked dead since the host started, because their terminal was
// gone, and those an earlier reboot closed that are not back yet. Left out are those the user
// stopped, and those whose agent was seen to end while the host was still up, unless the user had
// started another in its place.
func (s *Store) ClosedByReboot(ctx context.Context, bootedAt time.Time) ([]ClosedSession, error) {
	started := formatTime(bootedAt)
	return s.listWithRun(ctx, `
		NOT `+lastRunHas(EventKilled, ``)+` AND (
			((NOT `+lastRunHas(EventAgentExit, ` AND e.created_at<?1`)+` OR `+runsAgain(` AND e.created_at<?1`)+`) AND (
				state IN ('pending','running')
				OR (state='dead' AND (`+lastRunHas(EventMissing, ` AND e.created_at>=?1`)+` OR `+lastRunHas(EventLaunchFailed, ` AND e.created_at>=?1`)+`)
					AND (SELECT r.started_at FROM runs r WHERE r.id=`+latestRun+`)<?1)))
			OR (state<>'stopping' AND EXISTS (SELECT 1 FROM boot_recoveries b WHERE b.session_id=sessions.id AND b.state='waiting'
				AND (b.run_id=`+latestRun+` OR `+lastRunHas(EventLaunchFailed, ``)+`))))`, started)
}

// CrashedSessions lists the sessions whose agent failed or whose terminal vanished while the
// host stayed up, and that nobody stopped or started again. One that a reboot closed is no
// crash, and neither is an agent that the user left or interrupted. A shell ends with the status
// of its last command, which says nothing. Of an agent that the user started again in its shell it
// is not known how it ended.
func (s *Store) CrashedSessions(ctx context.Context) ([]ClosedSession, error) {
	return s.listWithRun(ctx, `
		state IN ('running','dead') AND NOT `+lastRunHas(EventKilled, ``)+`
		AND NOT EXISTS (SELECT 1 FROM boot_recoveries b WHERE b.session_id=sessions.id AND b.run_id=`+latestRun+` AND b.state<>'back')
		AND ((harness<>'shell' AND `+lastRunHas(EventAgentExit, ` AND e.exit_code NOT IN (0,130)`)+` AND NOT `+lastRunHas(EventAgentAgain, ``)+`)
			OR (`+lastRunHas(EventMissing, ``)+` AND (NOT `+lastRunHas(EventAgentExit, ``)+` OR `+runsAgain(``)+`)))`)
}

func (s *Store) listWithRun(ctx context.Context, where string, args ...any) ([]ClosedSession, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionColumns+`, `+latestRun+` FROM sessions WHERE `+where+` ORDER BY rowid`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list ended sessions: %w", err)
	}
	defer rows.Close()
	var out []ClosedSession
	for rows.Next() {
		var one ClosedSession
		if one.Session, err = scanSession(extraScanner{rows, []any{&one.RunID}}); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// RecordBoot records the host's boot together with the sessions its reboot closed. What is
// known of other sessions from earlier boots stays.
func (s *Store) RecordBoot(ctx context.Context, bootID string, closed []BootRecovery) error {
	if bootID == "" {
		return errors.New("store: a boot needs an id")
	}
	return s.write(func(tx *sql.Tx, now string) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO host_boot(id,boot_id,recorded_at) VALUES(1,?,?)
			ON CONFLICT(id) DO UPDATE SET boot_id=excluded.boot_id, recorded_at=excluded.recorded_at`, bootID, now); err != nil {
			return fmt.Errorf("store: record boot: %w", err)
		}
		for _, r := range closed {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO boot_recoveries(session_id,boot_id,run_id,setting,follows,state,reason,attempts,updated_at)
				VALUES(?,?,?,?,?,?,?,0,?)`, r.SessionID, bootID, r.RunID, r.Setting, r.Follows, r.State, r.Reason, now); err != nil {
				return fmt.Errorf("store: record session %s closed by the reboot: %w", r.SessionID, err)
			}
		}
		return nil
	})
}

const recoveryColumns = `session_id, boot_id, run_id, setting, follows, state, reason, attempts`

func scanRecovery(row scanner) (r BootRecovery, err error) {
	err = row.Scan(&r.SessionID, &r.BootID, &r.RunID, &r.Setting, &r.Follows, &r.State, &r.Reason, &r.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return BootRecovery{}, ErrNotFound
	}
	if err != nil {
		return BootRecovery{}, fmt.Errorf("store: read boot recovery: %w", err)
	}
	return r, nil
}

// BootRecoveries lists all sessions that reboots closed, whatever became of them.
func (s *Store) BootRecoveries(ctx context.Context) ([]BootRecovery, error) {
	return s.listRecoveries(ctx, `1`)
}

// UnopenedRecoveries lists the sessions that are waiting or listed, and that nobody opened or
// stopped since. An attempt of the user that failed changes nothing.
func (s *Store) UnopenedRecoveries(ctx context.Context) ([]BootRecovery, error) {
	return s.listRecoveries(ctx, `state IN ('waiting','listed')
		AND NOT EXISTS (SELECT 1 FROM lifecycle_events e WHERE e.session_id=boot_recoveries.session_id AND e.run_id=boot_recoveries.run_id AND e.kind='killed')
		AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.session_id=boot_recoveries.session_id
			AND r.rowid>(SELECT saved.rowid FROM runs saved WHERE saved.id=boot_recoveries.run_id)
			AND NOT EXISTS (SELECT 1 FROM lifecycle_events e WHERE e.session_id=r.session_id AND e.run_id=r.id AND e.kind='launch_failed'))`)
}

func (s *Store) listRecoveries(ctx context.Context, where string) ([]BootRecovery, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+recoveryColumns+` FROM boot_recoveries WHERE `+where+` ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("store: boot recoveries: %w", err)
	}
	defer rows.Close()
	var out []BootRecovery
	for rows.Next() {
		r, err := scanRecovery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// BeginRecoveryAttempt counts an attempt before it is made, so that the limit also holds when
// the daemon ends in the middle of each. ErrNotFound means the session does not wait any more.
func (s *Store) BeginRecoveryAttempt(sessionID string) (BootRecovery, error) {
	var out BootRecovery
	err := s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE boot_recoveries SET attempts=attempts+1, updated_at=? WHERE session_id=? AND state='waiting'`, now, sessionID)
		if err := changedOne(res, err, ErrNotFound); err != nil {
			return err
		}
		out, err = scanRecovery(tx.QueryRow(`SELECT `+recoveryColumns+` FROM boot_recoveries WHERE session_id=?`, sessionID))
		return err
	})
	return out, err
}

// NoteRecoveryFailure keeps why an attempt failed. runID is the run that the attempt started,
// "" when it started none.
func (s *Store) NoteRecoveryFailure(sessionID, runID, reason string) error {
	return s.settleRecovery(sessionID, RecoveryWaiting, runID, reason)
}

// EndRecovery records what became of a waiting session. One that was settled before stays as
// it is. runID, unless empty, is the latest run that the decision was made on.
func (s *Store) EndRecovery(sessionID string, state RecoveryState, runID, reason string) error {
	return s.settleRecovery(sessionID, state, runID, reason)
}

func (s *Store) settleRecovery(sessionID string, state RecoveryState, runID, reason string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE boot_recoveries SET state=?1, run_id=CASE WHEN ?2='' THEN run_id ELSE ?2 END, reason=?3, updated_at=?4
			WHERE session_id=?5 AND state='waiting'`, state, runID, reason, now, sessionID)
		if err != nil {
			return fmt.Errorf("store: settle boot recovery of %s: %w", sessionID, err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 || state != RecoveryBack {
			return err
		}
		run, err := latestRunTx(tx, sessionID)
		if err != nil {
			return err
		}
		return s.signalTx(tx, sessionID, run, "recovered", SignalRecovered, "", now)
	})
}
