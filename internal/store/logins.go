package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// LoginLifetime is how long a browser stays logged in after it last used its login.
	LoginLifetime = 90 * 24 * time.Hour
	// LoginUseEvery is how often a use is written down, so that not every request writes.
	LoginUseEvery = time.Hour
)

// AddLogin records a browser's login by the hash of its secret, and removes those that are over
// and those with a replaced hash.
func (s *Store) AddLogin(id, hash string, replaced ...string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		if _, err := tx.Exec(`DELETE FROM logins WHERE last_used_at<=?`, formatTime(s.now().Add(-LoginLifetime))); err != nil {
			return fmt.Errorf("store: remove old logins: %w", err)
		}
		for _, old := range replaced {
			if _, err := tx.Exec(`DELETE FROM logins WHERE hash=?`, old); err != nil {
				return fmt.Errorf("store: replace login: %w", err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO logins(id,hash,created_at,last_used_at) VALUES(?,?,?,?)`, id, hash, now, now); err != nil {
			return fmt.Errorf("store: add login: %w", err)
		}
		return nil
	})
}

// UseLogin returns the id of the login with this hash and notes that it was used.
// ErrNotFound means there is none, or not any more.
func (s *Store) UseLogin(hash string) (string, error) {
	var id, used string
	now := s.now()
	err := s.db.QueryRow(`SELECT id,last_used_at FROM logins WHERE hash=? AND last_used_at>?`, hash, formatTime(now.Add(-LoginLifetime))).Scan(&id, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: login: %w", err)
	}
	if used > formatTime(now.Add(-LoginUseEvery)) {
		return id, nil
	}
	err = s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE logins SET last_used_at=? WHERE id=?`, now, id)
		return changedOne(res, err, ErrNotFound) // it can have ended since it was read
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// HasLogin reports that the login has not been ended.
func (s *Store) HasLogin(id string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM logins WHERE id=?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("store: login: %w", err)
	}
	return n > 0, nil
}

// DeleteLogin ends one login. One that is gone already is no error.
func (s *Store) DeleteLogin(id string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`DELETE FROM logins WHERE id=?`, id); err != nil {
			return fmt.Errorf("store: delete login: %w", err)
		}
		return nil
	})
}

// DeleteLogins ends every login and returns how many there were.
func (s *Store) DeleteLogins() (int64, error) {
	var n int64
	err := s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`DELETE FROM logins`)
		if err != nil {
			return fmt.Errorf("store: delete logins: %w", err)
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}
