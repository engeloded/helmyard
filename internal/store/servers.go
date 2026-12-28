package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Transports by which a server is reached, and what lets this one in there.
const (
	TransportSSH = "ssh"

	CredentialOwnKey  = "own_key"  // a key for this connection only
	CredentialUserSSH = "user_ssh" // whatever the user's own SSH setup has
)

// ErrServerKnown refuses a server that is there already, or a second one of a name.
var ErrServerKnown = errors.New("store: this server or its name is there already")

// Server is another Helmyard that this one reaches.
type Server struct {
	Key, ServerID, Name            string
	Transport, Address, Credential string
	CreatedAt                      time.Time
	SeenAt                         time.Time // zero before the first connection
}

// AddServer records a server.
func (s *Store) AddServer(one Server) error {
	return s.write(func(tx *sql.Tx, now string) error {
		var same int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM servers WHERE key=? OR server_id=? OR name=?`, one.Key, one.ServerID, one.Name).Scan(&same); err != nil {
			return fmt.Errorf("store: add server: %w", err)
		}
		if same > 0 {
			return ErrServerKnown
		}
		if _, err := tx.Exec(`INSERT INTO servers(key,server_id,name,transport,address,credential,created_at) VALUES(?,?,?,?,?,?,?)`,
			one.Key, one.ServerID, one.Name, one.Transport, one.Address, one.Credential, now); err != nil {
			return fmt.Errorf("store: add server: %w", err)
		}
		return nil
	})
}

// Servers lists them in the order in which they were added.
func (s *Store) Servers() ([]Server, error) {
	rows, err := s.db.Query(`SELECT key,server_id,name,transport,address,credential,created_at,seen_at FROM servers ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("store: servers: %w", err)
	}
	defer rows.Close()
	var out []Server
	for rows.Next() {
		var one Server
		var created, seen string
		if err := rows.Scan(&one.Key, &one.ServerID, &one.Name, &one.Transport, &one.Address, &one.Credential, &created, &seen); err != nil {
			return nil, fmt.Errorf("store: servers: %w", err)
		}
		if one.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
			return nil, fmt.Errorf("store: servers: %w", err)
		}
		if seen != "" {
			if one.SeenAt, err = time.Parse(timeFormat, seen); err != nil {
				return nil, fmt.Errorf("store: servers: %w", err)
			}
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// SawServer notes that a server was connected at that time.
func (s *Store) SawServer(key string, at time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`UPDATE servers SET seen_at=? WHERE key=?`, formatTime(at), key)
		return changedOne(res, err, ErrNotFound)
	})
}

// RemoveServer forgets a server.
func (s *Store) RemoveServer(key string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`DELETE FROM servers WHERE key=?`, key)
		return changedOne(res, err, ErrNotFound)
	})
}
