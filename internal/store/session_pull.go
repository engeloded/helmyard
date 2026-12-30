package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// NULL uses automatic detection. An empty URL records a manual removal.
const schemaV16 = `CREATE TABLE session_pulls (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	url        TEXT,
	scan       TEXT NOT NULL DEFAULT ''
);`

type SessionPullState struct {
	URL  sql.NullString
	Scan string
}

func (s *Store) SessionPull(id string) (SessionPullState, error) {
	var state SessionPullState
	err := s.db.QueryRow(`SELECT url, scan FROM session_pulls WHERE session_id=?`, id).Scan(&state.URL, &state.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionPullState{}, nil
	}
	if err != nil {
		return SessionPullState{}, fmt.Errorf("store: read session pull request: %w", err)
	}
	return state, nil
}

// AdvanceSessionPull saves derived evidence if another read has not already advanced it and
// the user has not made a manual choice.
func (s *Store) AdvanceSessionPull(id, previous, next string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`INSERT INTO session_pulls(session_id, scan)
			SELECT id, ? FROM sessions WHERE id=?
			ON CONFLICT(session_id) DO UPDATE SET scan=excluded.scan
			WHERE session_pulls.url IS NULL AND session_pulls.scan=?`, next, id, previous)
		return err
	})
}

func (s *Store) SetSessionPull(id, url string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		result, err := tx.Exec(`INSERT INTO session_pulls(session_id, url)
			SELECT id, ? FROM sessions WHERE id=?
			ON CONFLICT(session_id) DO UPDATE SET url=excluded.url, scan=''`, url, id)
		if err != nil {
			return fmt.Errorf("store: save session pull request: %w", err)
		}
		if count, err := result.RowsAffected(); count == 0 && err == nil {
			return ErrNotFound
		} else {
			return err
		}
	})
}
