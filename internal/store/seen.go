package store

import (
	"database/sql"
	"fmt"
	"time"
)

// SeenTurn is the last turn of a session whose end the user has seen.
// Unread marks a turn put back in Finished without announcing it again.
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

// ReopenSeenTurn puts an acknowledged turn back in Finished while it is still the one read.
func (s *Store) ReopenSeenTurn(id string, seen SeenTurn) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		result, err := tx.Exec(`UPDATE seen_turns SET unread=1
			WHERE session_id=? AND conversation_id=? AND turn_ended_at=?
			AND EXISTS (SELECT 1 FROM sessions WHERE id=? AND conversation_id=? AND state=?)`,
			id, seen.ConversationID, formatTime(seen.TurnEndedAt), id, seen.ConversationID, StateRunning)
		if err != nil {
			return fmt.Errorf("store: reopen seen turn: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: reopen seen turn: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		return nil
	})
}
