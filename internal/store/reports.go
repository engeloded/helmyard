package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// schemaV19 keeps what the agent of a session said last about what it runs with.
const schemaV19 = `
CREATE TABLE session_reports (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	run_id     TEXT NOT NULL,
	model      TEXT NOT NULL,
	usual      TEXT NOT NULL,
	mode       TEXT NOT NULL,
	effort     TEXT NOT NULL
);`

// Report is what the agent of a run said last about what it runs with, in its own words.
type Report struct {
	RunID string
	// Model is the one that runs, by its ID.
	Model string
	// Usual is the ID of what the user's last choice stood for, or that of no choice, "" when that is
	// not known.
	Usual string
	// Mode is the permission mode, and Effort "" when that was not told.
	Mode, Effort string
}

// LastReport is that of the session's newest run that told anything, ErrNotFound for none.
func (s *Store) LastReport(sessionID string) (Report, error) {
	var r Report
	err := s.db.QueryRow(`SELECT run_id, model, usual, mode, effort FROM session_reports WHERE session_id=?`, sessionID).
		Scan(&r.RunID, &r.Model, &r.Usual, &r.Mode, &r.Effort)
	if errors.Is(err, sql.ErrNoRows) {
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, fmt.Errorf("store: read report: %w", err)
	}
	return r, nil
}

// ForgetUsual is for a session whose last choice stands for a model that nobody told.
func (s *Store) ForgetUsual(sessionID string) error {
	err := s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`UPDATE session_reports SET usual='' WHERE session_id=?`, sessionID)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: forget the usual model: %w", err)
	}
	return nil
}

// SetReport keeps a report of the session's newest run, and refuses one of another with ErrRunChanged.
func (s *Store) SetReport(sessionID string, r Report) error {
	err := s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`INSERT INTO session_reports(session_id, run_id, model, usual, mode, effort)
			SELECT session_id, id, ?, ?, ?, ? FROM runs
			WHERE session_id=? AND id=? AND rowid=(SELECT MAX(rowid) FROM runs WHERE session_id=?)
			ON CONFLICT(session_id) DO UPDATE SET run_id=excluded.run_id, model=excluded.model,
				usual=excluded.usual, mode=excluded.mode, effort=excluded.effort`,
			r.Model, r.Usual, r.Mode, r.Effort, sessionID, r.RunID, sessionID)
		return changedOne(res, err, ErrRunChanged)
	})
	if err != nil {
		return fmt.Errorf("store: keep report: %w", err)
	}
	return nil
}
