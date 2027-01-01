package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Preferences are what the user chose on a page and what counts at once, of those whose name
// starts with prefix.
func (s *Store) Preferences(prefix string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Not LIKE, to which % and _ say something.
	rows, err := s.db.Query(`SELECT name,value FROM preferences WHERE substr(name,1,length(?1))=?1`, prefix)
	if err != nil {
		return nil, fmt.Errorf("store: preferences: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, fmt.Errorf("store: preferences: %w", err)
		}
		out[name] = value
	}
	return out, rows.Err()
}

const setPreference = `INSERT INTO preferences(name,value,updated_at) VALUES(?,?,?)
	ON CONFLICT(name) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`

// SetPreference keeps one choice.
func (s *Store) SetPreference(name, value string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		if _, err := tx.Exec(setPreference, name, value, now); err != nil {
			return fmt.Errorf("store: set preference: %w", err)
		}
		return nil
	})
}

// ChangePreference makes a new value from the one that is kept, "" for none, and returns it. No other
// change comes in between. Nothing is written when change fails.
func (s *Store) ChangePreference(name string, change func(old string) (string, error)) (string, error) {
	var value string
	err := s.write(func(tx *sql.Tx, now string) error {
		var old string
		if err := tx.QueryRow(`SELECT value FROM preferences WHERE name=?`, name).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: change preference: %w", err)
		}
		var err error
		if value, err = change(old); err != nil {
			return err
		}
		if _, err := tx.Exec(setPreference, name, value, now); err != nil {
			return fmt.Errorf("store: change preference: %w", err)
		}
		return nil
	})
	return value, err
}
