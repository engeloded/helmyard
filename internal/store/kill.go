package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// KillStatus is what a request to stop a session came to.
type KillStatus string

const (
	// KillOwned means the caller holds the lease and must carry the kill out.
	KillOwned KillStatus = "owned"
	// KillHeld means another caller is carrying it out.
	KillHeld KillStatus = "held"
	// KillSettled means there is nothing left to stop. The request is on record all the same.
	KillSettled KillStatus = "settled"
)

// KillRequest asks to stop a session.
type KillRequest struct {
	SessionID string
	// RequestID identifies the request, so repeating it never stops a later run.
	RequestID string
	// Owner is the caller's own token for the lease.
	Owner string
	// RunID, when set, limits the kill to this run.
	RunID string
}

// Kill is an accepted request.
type Kill struct {
	Status    KillStatus
	Session   Session
	RunID     string
	RequestID string
}

// AcceptKill turns a request into a durable promise: from here the session is stopping, and
// a crash leaves a kill that reconcile finishes. It takes over from a start under way.
func (s *Store) AcceptKill(req KillRequest) (Kill, error) {
	if req.SessionID == "" || req.RequestID == "" || req.Owner == "" {
		return Kill{}, errors.New("store: incomplete kill request")
	}
	var out Kill
	err := s.write(func(tx *sql.Tx, now string) error {
		row, err := sessionTx(tx, req.SessionID)
		if err != nil {
			return err
		}
		runID, err := latestRunTx(tx, row.ID)
		if err != nil {
			return err
		}
		out = Kill{Status: KillSettled, Session: row, RunID: runID, RequestID: req.RequestID}
		if done, err := killDoneTx(tx, req); err != nil || done {
			return err
		}
		if req.RunID != "" && req.RunID != runID {
			return ErrRunChanged
		}
		if row.State == StateDead {
			return s.dismissTx(tx, out, now)
		}
		out, err = s.takeKillLeaseTx(tx, out, req, now)
		return err
	})
	if err != nil {
		return Kill{}, err
	}
	return out, nil
}

// dismissTx records the stop of a session that is dead already, so that recovery neither
// reopens nor offers it.
func (s *Store) dismissTx(tx *sql.Tx, kill Kill, now string) error {
	id := kill.Session.ID
	if err := s.insertEvent(tx, Event{SessionID: id, RunID: kill.RunID, Kind: EventKilled}, kill.RequestID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE boot_recoveries SET state=?, reason='it was stopped', updated_at=? WHERE session_id=? AND state IN (?,?)`,
		RecoveryClosed, now, id, RecoveryWaiting, RecoveryListed); err != nil {
		return fmt.Errorf("store: end boot recovery of %s: %w", id, err)
	}
	return nil
}

func killDoneTx(tx *sql.Tx, req KillRequest) (bool, error) {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM lifecycle_events WHERE session_id=? AND kind=? AND request_id=?`, req.SessionID, EventKilled, req.RequestID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: look up kill request: %w", err)
	}
	return n > 0, nil
}

func (s *Store) takeKillLeaseTx(tx *sql.Tx, kill Kill, req KillRequest, now string) (Kill, error) {
	id := kill.Session.ID
	l, found, err := leaseTx(tx, id)
	if err != nil {
		return Kill{}, err
	}
	if found && l.kind == leaseKill {
		kill.RequestID = l.requestID // the first request stays the one that is settled
		if l.live(now) && l.owner != req.Owner {
			kill.Status = KillHeld
			return kill, nil
		}
		if _, err := tx.Exec(`UPDATE session_lifecycle_leases SET owner_token=?, expires_at=?, updated_at=? WHERE session_id=?`,
			req.Owner, s.leaseEnd(), now, id); err != nil {
			return Kill{}, fmt.Errorf("store: take over kill: %w", err)
		}
	} else if _, err := tx.Exec(`INSERT OR REPLACE INTO session_lifecycle_leases
		(session_id,lease_kind,owner_token,run_id,expires_at,updated_at,kill_request_id,kill_requested_at) VALUES(?,?,?,?,?,?,?,?)`,
		id, leaseKill, req.Owner, kill.RunID, s.leaseEnd(), now, req.RequestID, now); err != nil {
		return Kill{}, fmt.Errorf("store: accept kill: %w", err)
	}
	if _, err := tx.Exec(`UPDATE sessions SET state='stopping', updated_at=? WHERE id=?`, now, id); err != nil {
		return Kill{}, fmt.Errorf("store: mark session stopping: %w", err)
	}
	kill.Status = KillOwned
	kill.Session, err = sessionTx(tx, id)
	return kill, err
}

// RenewKill keeps the kill with its owner while it works.
func (s *Store) RenewKill(sessionID, owner string) error {
	return s.renewLease(sessionID, leaseKill, owner)
}

// PostponeKill records why the kill could not be finished and frees it for the next try.
func (s *Store) PostponeKill(sessionID, owner, reason string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE session_lifecycle_leases SET expires_at=?, updated_at=?, last_attempt_at=?, attempt_count=attempt_count+1, reason=?
			WHERE session_id=? AND lease_kind=? AND owner_token=?`, now, now, now, reason, sessionID, leaseKill, owner)
		return changedOne(res, err, ErrLeaseLost)
	})
}

// CompleteKill marks the session dead. The caller has proved that nothing of it is left.
func (s *Store) CompleteKill(sessionID, owner string) (Session, error) {
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		l, found, err := leaseTx(tx, sessionID)
		if err != nil {
			return err
		}
		if !found || l.kind != leaseKill || l.owner != owner {
			return ErrLeaseLost
		}
		if err := dropLeaseTx(tx, sessionID, leaseKill, owner); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE sessions SET state='dead', updated_at=? WHERE id=? AND state='stopping'`, now, sessionID)
		if err := changedOne(res, err, ErrStateChanged); err != nil {
			return err
		}
		if err := s.insertEvent(tx, Event{SessionID: sessionID, RunID: l.runID, Kind: EventKilled}, l.requestID, now); err != nil {
			return err
		}
		out, err = sessionTx(tx, sessionID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// PendingKill is a kill that was accepted and not finished.
type PendingKill struct {
	SessionID, RunID, RequestID string
	RequestedAt                 time.Time
	Attempts                    int
	Reason                      string
}

// ListPendingKills returns the kills nobody works on now, oldest first.
func (s *Store) ListPendingKills() ([]PendingKill, error) {
	rows, err := s.db.Query(`SELECT session_id,run_id,kill_request_id,kill_requested_at,attempt_count,reason FROM session_lifecycle_leases
		WHERE lease_kind=? AND expires_at<=? ORDER BY kill_requested_at`, leaseKill, formatTime(s.now()))
	if err != nil {
		return nil, fmt.Errorf("store: list pending kills: %w", err)
	}
	defer rows.Close()
	var out []PendingKill
	for rows.Next() {
		var k PendingKill
		var requested string
		if err := rows.Scan(&k.SessionID, &k.RunID, &k.RequestID, &requested, &k.Attempts, &k.Reason); err != nil {
			return nil, fmt.Errorf("store: read pending kill: %w", err)
		}
		if k.RequestedAt, err = time.Parse(timeFormat, requested); err != nil {
			return nil, fmt.Errorf("store: read pending kill: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// BeginDelete claims a dead session for deletion, which also keeps it from being resumed.
func (s *Store) BeginDelete(sessionID, owner string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		row, err := sessionTx(tx, sessionID)
		if err != nil {
			return err
		}
		if row.State != StateDead {
			return ErrStateChanged
		}
		if err := refuseBusyTx(tx, sessionID, now); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT OR REPLACE INTO session_terminal_actions(session_id,action,owner_token,expires_at,updated_at) VALUES(?,'delete',?,?,?)`,
			sessionID, owner, s.leaseEnd(), now)
		if err != nil {
			return fmt.Errorf("store: claim delete: %w", err)
		}
		return nil
	})
}

// AbortDelete gives the claim back.
func (s *Store) AbortDelete(sessionID, owner string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`DELETE FROM session_terminal_actions WHERE session_id=? AND owner_token=?`, sessionID, owner)
		return err
	})
}

// FinishDelete removes the session with its runs and events.
func (s *Store) FinishDelete(sessionID, owner string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`DELETE FROM sessions WHERE id=? AND state='dead'
			AND EXISTS (SELECT 1 FROM session_terminal_actions a WHERE a.session_id=sessions.id AND a.owner_token=?)`, sessionID, owner)
		return changedOne(res, err, ErrLeaseLost)
	})
}
