package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// maxPushPerLogin bounds what one browser can register.
const maxPushPerLogin = 20

// ErrTooManySubscriptions refuses one more subscription of a login.
var ErrTooManySubscriptions = errors.New("store: too many push subscriptions of this login")

// PushSubscription is a device that asked for alerts. All but the id is a secret.
type PushSubscription struct {
	Endpoint, P256dh, Auth string
}

// AddPushSubscription records a device for a login. A known endpoint takes the new login and
// keys, since it is the same device that subscribes again.
func (s *Store) AddPushSubscription(login string, sub PushSubscription) error {
	return s.write(func(tx *sql.Tx, now string) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM push_subscriptions WHERE login_id=? AND endpoint<>?`, login, sub.Endpoint).Scan(&n); err != nil {
			return fmt.Errorf("store: count push subscriptions: %w", err)
		}
		if n >= maxPushPerLogin {
			return ErrTooManySubscriptions
		}
		_, err := tx.Exec(`INSERT INTO push_subscriptions(id,login_id,endpoint,p256dh,auth,created_at) VALUES(?,?,?,?,?,?)
			ON CONFLICT(endpoint) DO UPDATE SET login_id=excluded.login_id,p256dh=excluded.p256dh,auth=excluded.auth`,
			uuid.NewString(), login, sub.Endpoint, sub.P256dh, sub.Auth, now)
		if err != nil {
			return fmt.Errorf("store: add push subscription: %w", err)
		}
		return nil
	})
}

// RemovePushSubscription forgets a device at the wish of a login. One that is not that
// login's is left, and is no error.
func (s *Store) RemovePushSubscription(login, endpoint string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`DELETE FROM push_subscriptions WHERE login_id=? AND endpoint=?`, login, endpoint); err != nil {
			return fmt.Errorf("store: remove push subscription: %w", err)
		}
		return nil
	})
}

// DropPushSubscription forgets a device that the push service no longer knows.
func (s *Store) DropPushSubscription(endpoint string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`DELETE FROM push_subscriptions WHERE endpoint=?`, endpoint); err != nil {
			return fmt.Errorf("store: drop push subscription: %w", err)
		}
		return nil
	})
}

// PushSubscriptions lists the devices of the logins that are not over.
func (s *Store) PushSubscriptions() ([]PushSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT p.endpoint,p.p256dh,p.auth FROM push_subscriptions p JOIN logins l ON l.id=p.login_id
		WHERE l.last_used_at>? ORDER BY p.endpoint`, formatTime(s.now().Add(-LoginLifetime)))
	if err != nil {
		return nil, fmt.Errorf("store: push subscriptions: %w", err)
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var sub PushSubscription
		if err := rows.Scan(&sub.Endpoint, &sub.P256dh, &sub.Auth); err != nil {
			return nil, fmt.Errorf("store: push subscriptions: %w", err)
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}
