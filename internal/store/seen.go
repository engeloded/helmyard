package store

import (
	"database/sql"
	"fmt"
	"time"
)

// SeenTurn is the last turn of a session whose end the user has seen.
// Unread says that the user marked the conversation unread, as of TurnEndedAt: it is in Finished again once
// the session is idle, and is not announced again.
type SeenTurn struct {
	ConversationID string
	TurnEndedAt    time.Time
	Unread         bool
}

// SeeTurn keeps that the user has seen the end of a turn. Within one conversation it never goes back.
// Another conversation replaces what was kept. A session that is gone is left alone.
func (s *Store) SeeTurn(sessionID, conversation string, ended time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`INSERT INTO seen_turns(session_id,conversation_id,turn_ended_at)
			SELECT id,?,? FROM sessions WHERE id=?
			ON CONFLICT(session_id) DO UPDATE SET conversation_id=excluded.conversation_id, turn_ended_at=excluded.turn_ended_at, unread=0
			WHERE seen_turns.conversation_id<>excluded.conversation_id OR seen_turns.turn_ended_at<excluded.turn_ended_at
				OR (seen_turns.turn_ended_at=excluded.turn_ended_at AND seen_turns.unread=1)`,
			conversation, formatTime(ended), sessionID)
		if err != nil {
			return fmt.Errorf("store: see turn: %w", err)
		}
		return nil
	})
}

// SeenTurns gives what has been seen, by session.
func (s *Store) SeenTurns() (map[string]SeenTurn, error) {
	rows, err := s.db.Query(`SELECT session_id,conversation_id,turn_ended_at,unread FROM seen_turns`)
	if err != nil {
		return nil, fmt.Errorf("store: seen turns: %w", err)
	}
	defer rows.Close()
	out := map[string]SeenTurn{}
	for rows.Next() {
		var id, at string
		var seen SeenTurn
		if err := rows.Scan(&id, &seen.ConversationID, &at, &seen.Unread); err != nil {
			return nil, fmt.Errorf("store: seen turns: %w", err)
		}
		if seen.TurnEndedAt, err = time.Parse(timeFormat, at); err != nil {
			return nil, fmt.Errorf("store: seen turns: %w", err)
		}
		out[id] = seen
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: seen turns: %w", err)
	}
	return out, nil
}

const schemaV17 = `ALTER TABLE seen_turns ADD COLUMN unread INTEGER NOT NULL DEFAULT 0 CHECK (unread IN (0, 1));`

// ClearUnread takes a mark of a conversation away for good, once its agent works again.
func (s *Store) ClearUnread(id, conversation string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`UPDATE seen_turns SET unread=0 WHERE session_id=? AND conversation_id=?`, id, conversation); err != nil {
			return fmt.Errorf("store: clear unread: %w", err)
		}
		return nil
	})
}

// MarkUnread puts the conversation of a running session back in Finished, as of at, whether a turn of
// it was seen or not. Within one conversation the time never goes back.
func (s *Store) MarkUnread(id, conversation string, at time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		result, err := tx.Exec(`INSERT INTO seen_turns(session_id,conversation_id,turn_ended_at,unread)
			SELECT id,?,?,1 FROM sessions WHERE id=? AND conversation_id=? AND state=?
			ON CONFLICT(session_id) DO UPDATE SET conversation_id=excluded.conversation_id, unread=1,
				turn_ended_at=CASE WHEN seen_turns.conversation_id=excluded.conversation_id AND seen_turns.turn_ended_at>excluded.turn_ended_at
					THEN seen_turns.turn_ended_at ELSE excluded.turn_ended_at END`,
			conversation, formatTime(at), id, conversation, StateRunning)
		if err != nil {
			return fmt.Errorf("store: mark unread: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: mark unread: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		return nil
	})
}
