package store

import (
	"database/sql"
	"errors"
	"fmt"
)

const (
	leaseStart = "start"
	leaseKill  = "kill"
)

// lease is the row that says who may act on a session now.
type lease struct {
	kind, owner, runID, requestID string
	expires                       string
}

func (l lease) live(now string) bool { return l.expires > now }

func leaseTx(tx *sql.Tx, sessionID string) (l lease, found bool, err error) {
	err = tx.QueryRow(`SELECT lease_kind,owner_token,run_id,kill_request_id,expires_at FROM session_lifecycle_leases WHERE session_id=?`, sessionID).
		Scan(&l.kind, &l.owner, &l.runID, &l.requestID, &l.expires)
	if errors.Is(err, sql.ErrNoRows) {
		return lease{}, false, nil
	}
	if err != nil {
		return lease{}, false, fmt.Errorf("store: read lifecycle lease: %w", err)
	}
	return l, true, nil
}

func (s *Store) leaseEnd() string { return formatTime(s.now().Add(LeaseDuration)) }

// refuseBusyTx fails while a start, a kill or a delete owns the session. A kill counts even
// after its lease expired: it was promised, so it is finished, never dropped.
func refuseBusyTx(tx *sql.Tx, sessionID, now string) error {
	l, found, err := leaseTx(tx, sessionID)
	if err != nil {
		return err
	}
	if found && (l.kind == leaseKill || l.live(now)) {
		return ErrBusy
	}
	var deleting int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM session_terminal_actions WHERE session_id=? AND expires_at>?`, sessionID, now).Scan(&deleting); err != nil {
		return fmt.Errorf("store: read pending delete: %w", err)
	}
	if deleting != 0 {
		return ErrBusy
	}
	return nil
}

// refuseSharedConversationTx keeps one conversation from being opened by two sessions.
func refuseSharedConversationTx(tx *sql.Tx, id, conversationID string) error {
	if conversationID == "" {
		return nil
	}
	var holder string
	err := tx.QueryRow(`SELECT id FROM sessions WHERE conversation_id=? AND id<>? AND state<>'dead' LIMIT 1`, conversationID, id).Scan(&holder)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: look up conversation: %w", err)
	}
	return fmt.Errorf("%w: it runs in session %s", ErrConversationClaimed, holder)
}

func (s *Store) takeStartLeaseTx(tx *sql.Tx, run Run, now string) error {
	_, err := tx.Exec(`INSERT INTO session_lifecycle_leases(session_id,lease_kind,owner_token,run_id,expires_at,updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET lease_kind=excluded.lease_kind, owner_token=excluded.owner_token, run_id=excluded.run_id,
			expires_at=excluded.expires_at, updated_at=excluded.updated_at`,
		run.SessionID, leaseStart, run.ID, run.ID, s.leaseEnd(), now)
	if err != nil {
		return fmt.Errorf("store: take start lease: %w", err)
	}
	return nil
}

// CreateLaunch records a new session, its first run and the lease to start it, before
// anything is started. The session is pending until FinishStart. wanted is the name that its agent
// has to get, "" for none.
func (s *Store) CreateLaunch(in Session, run Run, wanted string) (Session, error) {
	if in.ID == "" || run.ID == "" || run.SessionID != in.ID || run.Kind != RunLaunch {
		return Session{}, errors.New("store: invalid launch")
	}
	in.State = StatePending
	parent := in.ParentSessionID
	in.ParentSessionID = "" // recorded with the owner below, which checks that it exists
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		if err := refuseSharedConversationTx(tx, in.ID, in.ConversationID); err != nil {
			return err
		}
		if err := insertSession(tx, in, now); err != nil {
			return err
		}
		if wanted != "" {
			if err := putAgentNameTx(tx, in.ID, AgentName{Conversation: in.ConversationID, Wanted: wanted}); err != nil {
				return err
			}
		}
		if parent != "" {
			if err := setOwnerTx(tx, in.ID, parent, now); err != nil {
				return err
			}
		}
		if err := insertRun(tx, run, now); err != nil {
			return err
		}
		if err := s.takeStartLeaseTx(tx, run, now); err != nil {
			return err
		}
		var err error
		out, err = sessionTx(tx, in.ID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// BeginResume claims a session for a new run. Of several callers that saw the same state,
// one succeeds.
func (s *Store) BeginResume(from State, run Run) (Session, error) {
	if run.ID == "" || run.SessionID == "" || run.Kind != RunResume || (from != StateDead && from != StateRunning) {
		return Session{}, errors.New("store: invalid resume")
	}
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		row, err := sessionTx(tx, run.SessionID)
		if err != nil {
			return err
		}
		if row.State != from {
			return ErrStateChanged
		}
		if err := refuseSharedConversationTx(tx, row.ID, row.ConversationID); err != nil {
			return err
		}
		if err := refuseBusyTx(tx, row.ID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sessions SET state='pending', updated_at=? WHERE id=?`, now, row.ID); err != nil {
			return fmt.Errorf("store: claim resume: %w", err)
		}
		if err := insertRun(tx, run, now); err != nil {
			return err
		}
		if err := s.takeStartLeaseTx(tx, run, now); err != nil {
			return err
		}
		out, err = sessionTx(tx, row.ID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// RenewStart keeps the start of a run alive. ErrLeaseLost means it must be given up.
func (s *Store) RenewStart(sessionID, runID string) error {
	return s.renewLease(sessionID, leaseStart, runID)
}

func (s *Store) renewLease(sessionID, kind, owner string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE session_lifecycle_leases SET expires_at=?, updated_at=? WHERE session_id=? AND lease_kind=? AND owner_token=?`,
			s.leaseEnd(), now, sessionID, kind, owner)
		return changedOne(res, err, ErrLeaseLost)
	})
}

// dropLeaseTx ends a lease its owner still holds.
func dropLeaseTx(tx *sql.Tx, sessionID, kind, owner string) error {
	res, err := tx.Exec(`DELETE FROM session_lifecycle_leases WHERE session_id=? AND lease_kind=? AND owner_token=?`, sessionID, kind, owner)
	return changedOne(res, err, ErrLeaseLost)
}

// FinishStart marks the run's session as running and ends the lease.
func (s *Store) FinishStart(sessionID, runID string) (Session, error) {
	return s.endStart(sessionID, runID, func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET state='running', updated_at=? WHERE id=? AND state='pending'`, now, sessionID)
		if err := changedOne(res, err, ErrStateChanged); err != nil {
			return err
		}
		return s.signalStartTx(tx, sessionID, runID, now)
	})
}

// FailStart records that the run never started. Call it only when nothing of it can still
// come up; otherwise use ReleaseStart.
func (s *Store) FailStart(sessionID, runID string) (Session, error) {
	return s.endStart(sessionID, runID, func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET state='dead', updated_at=? WHERE id=? AND state='pending'`, now, sessionID)
		if err := changedOne(res, err, ErrStateChanged); err != nil {
			return err
		}
		return s.insertEvent(tx, Event{SessionID: sessionID, RunID: runID, Kind: EventLaunchFailed}, "", now)
	})
}

// ReleaseStart gives the lease back but leaves the session pending, since it is unknown
// whether something started. A kill or the next reconcile settles it.
func (s *Store) ReleaseStart(sessionID, runID string) (Session, error) {
	return s.endStart(sessionID, runID, func(*sql.Tx, string) error { return nil })
}

func (s *Store) endStart(sessionID, runID string, settle func(tx *sql.Tx, now string) error) (Session, error) {
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		if err := dropLeaseTx(tx, sessionID, leaseStart, runID); err != nil {
			return err
		}
		if err := settle(tx, now); err != nil {
			return err
		}
		var err error
		out, err = sessionTx(tx, sessionID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// Busy reports whether a start, stop or delete owns the session now.
func (s *Store) Busy(sessionID string) (bool, error) {
	var busy bool
	err := s.write(func(tx *sql.Tx, now string) error {
		err := refuseBusyTx(tx, sessionID, now)
		busy = errors.Is(err, ErrBusy)
		if busy {
			return nil
		}
		return err
	})
	return busy, err
}

// AdoptStart marks a pending session as running after its daemon died between starting the
// pane and saying so. The caller has seen the pane of exactly this run.
func (s *Store) AdoptStart(sessionID, runID string) (Session, error) {
	return s.settleRun(sessionID, runID, StatePending, func(tx *sql.Tx, now string) error {
		if _, err := tx.Exec(`UPDATE sessions SET state='running', updated_at=? WHERE id=?`, now, sessionID); err != nil {
			return err
		}
		return s.signalStartTx(tx, sessionID, runID, now)
	})
}

// MarkMissing marks a session dead whose terminal is proved gone. It does nothing for a
// caller that looked at an older state or run, or while an operation owns the session. A
// pending run was never seen to come up, so it counts as a failed start.
func (s *Store) MarkMissing(sessionID, runID string, from State) (Session, error) {
	return s.settleRun(sessionID, runID, from, func(tx *sql.Tx, now string) error {
		if _, err := tx.Exec(`UPDATE sessions SET state='dead', updated_at=? WHERE id=?`, now, sessionID); err != nil {
			return err
		}
		kind := EventMissing
		if from == StatePending {
			kind = EventLaunchFailed
		}
		return s.insertEvent(tx, Event{SessionID: sessionID, RunID: runID, Kind: kind}, "", now)
	})
}

func (s *Store) settleRun(sessionID, runID string, from State, settle func(tx *sql.Tx, now string) error) (Session, error) {
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		row, err := sessionTx(tx, sessionID)
		if err != nil {
			return err
		}
		latest, err := latestRunTx(tx, sessionID)
		if err != nil {
			return err
		}
		if row.State != from || latest != runID {
			return ErrStateChanged
		}
		if err := refuseBusyTx(tx, sessionID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM session_lifecycle_leases WHERE session_id=?`, sessionID); err != nil {
			return fmt.Errorf("store: drop expired lease: %w", err)
		}
		if err := settle(tx, now); err != nil {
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

// CaptureConversation records the id a fresh Codex run chose for itself. It is written once,
// for the current run only, and never when another session has it.
func (s *Store) CaptureConversation(sessionID, runID, conversationID string) (Session, error) {
	if conversationID == "" {
		return Session{}, errors.New("store: conversation id required")
	}
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		var owner string
		err := tx.QueryRow(`SELECT id FROM sessions WHERE conversation_id=? AND id<>? LIMIT 1`, conversationID, sessionID).Scan(&owner)
		if err == nil {
			return fmt.Errorf("%w: it belongs to session %s", ErrConversationClaimed, owner)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: look up conversation: %w", err)
		}
		res, err := tx.Exec(`UPDATE sessions SET conversation_id=?, updated_at=? WHERE id=? AND state='running' AND conversation_id=''
			AND (SELECT id FROM runs WHERE session_id=sessions.id ORDER BY rowid DESC LIMIT 1)=?`, conversationID, now, sessionID, runID)
		if err := changedOne(res, err, ErrStateChanged); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE runs SET conversation_id=? WHERE id=?`, conversationID, runID); err != nil {
			return fmt.Errorf("store: record run conversation: %w", err)
		}
		out, err = sessionTx(tx, sessionID)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// FollowConversation moves a running session to the conversation its agent switched to. It
// reports false when the session or the conversation is no longer what the caller saw.
func (s *Store) FollowConversation(sessionID, runID, from, to string) (bool, error) {
	if from == "" || to == "" || from == to {
		return false, errors.New("store: a followed conversation needs two different ids")
	}
	err := s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET conversation_id=?, updated_at=? WHERE id=? AND conversation_id=? AND state='running'
			AND (SELECT id FROM runs WHERE session_id=sessions.id ORDER BY rowid DESC LIMIT 1)=?
			AND NOT EXISTS (SELECT 1 FROM sessions other WHERE other.conversation_id=? AND other.id<>sessions.id AND other.state<>'dead')`,
			to, now, sessionID, from, runID, to)
		return changedOne(res, err, ErrStateChanged)
	})
	if errors.Is(err, ErrStateChanged) {
		return false, nil
	}
	return err == nil, err
}
