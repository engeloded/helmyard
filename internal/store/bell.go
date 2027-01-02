package store

import (
	"database/sql"
	"fmt"
)

// LastBellID is the highest bell id ever saved, kept even when its event is gone.
func (s *Store) LastBellID() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var last uint64
	err := s.db.QueryRow(`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='bell_events'),0)`).Scan(&last)
	if err != nil {
		return 0, fmt.Errorf("store: last bell id: %w", err)
	}
	return last, nil
}

// LoadBell returns the newest keep bell events, oldest first, as their ids and bodies.
func (s *Store) LoadBell(keep int) ([]uint64, [][]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT id,body FROM (SELECT id,body FROM bell_events ORDER BY id DESC LIMIT ?) ORDER BY id`, keep)
	if err != nil {
		return nil, nil, fmt.Errorf("store: load bell: %w", err)
	}
	defer rows.Close()
	var ids []uint64
	var bodies [][]byte
	for rows.Next() {
		var id uint64
		var body []byte
		if err := rows.Scan(&id, &body); err != nil {
			return nil, nil, fmt.Errorf("store: load bell: %w", err)
		}
		ids, bodies = append(ids, id), append(bodies, body)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("store: load bell: %w", err)
	}
	return ids, bodies, nil
}

// AddBell records a bell event and drops all but the newest keep.
func (s *Store) AddBell(id uint64, body []byte, keep int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: add bell: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if err := addBell(tx, id, body, keep); err != nil {
		return err
	}
	return tx.Commit()
}

func addBell(tx *sql.Tx, id uint64, body []byte, keep int) error {
	if _, err := tx.Exec(`INSERT INTO bell_events(id,body) VALUES(?,?)`, id, body); err != nil {
		return fmt.Errorf("store: add bell: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM bell_events WHERE id NOT IN (SELECT id FROM bell_events ORDER BY id DESC LIMIT ?)`, keep); err != nil {
		return fmt.Errorf("store: trim bell: %w", err)
	}
	return nil
}

// DeleteBell removes one bell event.
func (s *Store) DeleteBell(id uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM bell_events WHERE id=?`, id); err != nil {
		return fmt.Errorf("store: delete bell: %w", err)
	}
	return nil
}

// ClearBell removes every bell event.
func (s *Store) ClearBell() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM bell_events`); err != nil {
		return fmt.Errorf("store: clear bell: %w", err)
	}
	return nil
}
