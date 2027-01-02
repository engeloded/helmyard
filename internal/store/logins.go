package store

import (
	"cmp"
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

// Login is a browser that is logged in. Its hash stays in here.
type Login struct {
	// Name is untrusted text, "" for a login from before there were names.
	ID, Name string
	// LastUsedAt can be up to LoginUseEvery behind.
	CreatedAt, LastUsedAt time.Time
}

// AddLogin records a browser's login by the hash of its secret, and removes those that are over
// and those with a replaced hash. It returns the ids of the replaced ones that were still good. The
// login keeps the name of the one it replaces, which the user may have given.
func (s *Store) AddLogin(id, name, hash string, replaced ...string) (ended []string, err error) {
	err = s.write(func(tx *sql.Tx, now string) error {
		ended = nil
		if _, err := tx.Exec(`DELETE FROM logins WHERE last_used_at<=?`, formatTime(s.now().Add(-LoginLifetime))); err != nil {
			return fmt.Errorf("store: remove old logins: %w", err)
		}
		for _, old := range replaced {
			var oldID, oldName string
			err := tx.QueryRow(`DELETE FROM logins WHERE hash=? RETURNING id,name`, old).Scan(&oldID, &oldName)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("store: replace login: %w", err)
			}
			ended, name = append(ended, oldID), cmp.Or(oldName, name)
		}
		if _, err := tx.Exec(`INSERT INTO logins(id,name,hash,created_at,last_used_at) VALUES(?,?,?,?,?)`, id, name, hash, now, now); err != nil {
			return fmt.Errorf("store: add login: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ended, nil
}

// Logins lists those that are not over, the newest first.
func (s *Store) Logins() ([]Login, error) {
	rows, err := s.db.Query(`SELECT id,name,created_at,last_used_at FROM logins WHERE last_used_at>? ORDER BY created_at DESC,rowid DESC`,
		formatTime(s.now().Add(-LoginLifetime)))
	if err != nil {
		return nil, fmt.Errorf("store: logins: %w", err)
	}
	defer rows.Close()
	var out []Login
	for rows.Next() {
		var one Login
		var created, used string
		if err := rows.Scan(&one.ID, &one.Name, &created, &used); err != nil {
			return nil, fmt.Errorf("store: logins: %w", err)
		}
		if one.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
			return nil, fmt.Errorf("store: logins: %w", err)
		}
		if one.LastUsedAt, err = time.Parse(timeFormat, used); err != nil {
			return nil, fmt.Errorf("store: logins: %w", err)
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// RenameLogin gives a login a name of the user's. ErrNotFound means there is none, or not any more.
func (s *Store) RenameLogin(id, name string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`UPDATE logins SET name=? WHERE id=? AND last_used_at>?`, name, id, formatTime(s.now().Add(-LoginLifetime)))
		return changedOne(res, err, ErrNotFound)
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

// HasLogin reports that the login has not been ended and is not over.
func (s *Store) HasLogin(id string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM logins WHERE id=? AND last_used_at>?`, id, formatTime(s.now().Add(-LoginLifetime))).Scan(&n); err != nil {
		return false, fmt.Errorf("store: login: %w", err)
	}
	return n > 0, nil
}

// DeleteLogin ends one login. ErrNotFound means there is none, or not any more.
func (s *Store) DeleteLogin(id string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`DELETE FROM logins WHERE id=?`, id)
		return changedOne(res, err, ErrNotFound)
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
