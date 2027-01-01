package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const runColumns = `id, session_id, kind, argv, conversation_id, started_at`

func scanRun(row scanner) (Run, error) {
	var out Run
	var argv, started string
	err := row.Scan(&out.ID, &out.SessionID, &out.Kind, &argv, &out.ConversationID, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: read run: %w", err)
	}
	if err := json.Unmarshal([]byte(argv), &out.Argv); err != nil {
		return Run{}, fmt.Errorf("store: read run arguments: %w", err)
	}
	if out.StartedAt, err = time.Parse(timeFormat, started); err != nil {
		return Run{}, fmt.Errorf("store: read run time: %w", err)
	}
	return out, nil
}

func insertRun(tx *sql.Tx, run Run, now string) error {
	argv, err := json.Marshal(run.Argv)
	if err != nil {
		return fmt.Errorf("store: encode run arguments: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO runs(`+runColumns+`) VALUES(?,?,?,?,?,?)`,
		run.ID, run.SessionID, run.Kind, string(argv), run.ConversationID, now); err != nil {
		return fmt.Errorf("store: insert run: %w", err)
	}
	return nil
}

// latestRunTx returns the id of the current run. Order is by insertion, not by time: the
// clock can step back.
func latestRunTx(tx *sql.Tx, sessionID string) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM runs WHERE session_id=? ORDER BY rowid DESC LIMIT 1`, sessionID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("store: read latest run: %w", err)
	}
	return id, nil
}

// LatestRun returns the session's current run, or ErrNotFound.
func (s *Store) LatestRun(sessionID string) (Run, error) {
	return scanRun(s.db.QueryRow(`SELECT `+runColumns+` FROM runs WHERE session_id=? ORDER BY rowid DESC LIMIT 1`, sessionID))
}

// GetRun returns one run, or ErrNotFound.
func (s *Store) GetRun(id string) (Run, error) {
	return scanRun(s.db.QueryRow(`SELECT `+runColumns+` FROM runs WHERE id=?`, id))
}

// ListRuns returns the session's runs, oldest first.
func (s *Store) ListRuns(sessionID string) ([]Run, error) {
	rows, err := s.db.Query(`SELECT `+runColumns+` FROM runs WHERE session_id=? ORDER BY rowid`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// insertEvent records what happened to a run, once, and tells others when it ended the run.
func (s *Store) insertEvent(tx *sql.Tx, e Event, requestID, now string) error {
	var code any
	if e.ExitCode != nil {
		code = *e.ExitCode
	}
	res, err := tx.Exec(`INSERT INTO lifecycle_events(id,session_id,run_id,kind,exit_code,signal,request_id,created_at)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		EventID(e.SessionID, e.Kind, e.RunID), e.SessionID, e.RunID, e.Kind, code, e.Signal, requestID, now)
	if err != nil {
		return fmt.Errorf("store: record %s: %w", e.Kind, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return s.signalEndTx(tx, e, requestID, now)
}

// RecordEvent stores an event. A run has one event of each kind; repeating it does nothing.
func (s *Store) RecordEvent(e Event) error {
	if e.SessionID == "" || e.RunID == "" || e.Kind == "" {
		return errors.New("store: incomplete lifecycle event")
	}
	return s.write(func(tx *sql.Tx, now string) error { return s.insertEvent(tx, e, "", now) })
}

// NoteAgain records that an agent runs which the user started in the shell of the run, or that it
// ended. What was told of the end of the run's own agent stands no more.
func (s *Store) NoteAgain(sessionID, runID string, runs bool) error {
	return s.write(func(tx *sql.Tx, now string) error {
		kind := EventAgainEnded
		if runs {
			kind = EventAgentAgain
			if _, err := tx.Exec(`DELETE FROM lifecycle_events WHERE id=?`, EventID(sessionID, EventAgainEnded, runID)); err != nil {
				return fmt.Errorf("store: record %s: %w", kind, err)
			}
			if _, err := tx.Exec(`UPDATE signals SET over=1 WHERE over=0 AND once=?`, "run|"+runID+"|ended"); err != nil {
				return fmt.Errorf("store: end the signals of session %s: %w", sessionID, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO lifecycle_events(id,session_id,run_id,kind,created_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
			EventID(sessionID, kind, runID), sessionID, runID, kind, now); err != nil {
			return fmt.Errorf("store: record %s: %w", kind, err)
		}
		return nil
	})
}

// RunsAgain reports that an agent which the user started in the shell of the run was not seen to end.
func (s *Store) RunsAgain(sessionID, runID string) (bool, error) {
	again, err := s.HasEvent(sessionID, EventAgentAgain, runID)
	if err != nil || !again {
		return false, err
	}
	ended, err := s.HasEvent(sessionID, EventAgainEnded, runID)
	return !ended, err
}

// ListEvents returns the session's lifecycle events, oldest first.
func (s *Store) ListEvents(sessionID string) ([]Event, error) {
	rows, err := s.db.Query(`SELECT id,session_id,run_id,kind,exit_code,signal,created_at FROM lifecycle_events WHERE session_id=? ORDER BY rowid`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var code sql.NullInt64
		var created string
		if err := rows.Scan(&e.ID, &e.SessionID, &e.RunID, &e.Kind, &code, &e.Signal, &created); err != nil {
			return nil, fmt.Errorf("store: read event: %w", err)
		}
		if code.Valid {
			n := int(code.Int64)
			e.ExitCode = &n
		}
		if e.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
			return nil, fmt.Errorf("store: read event time: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
