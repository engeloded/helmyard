package store

import (
	"database/sql"
	"fmt"
	"time"
)

// SeenTurn is the last turn of a session whose end the user has seen.
type SeenTurn struct {
	ConversationID string
	TurnEndedAt    time.Time
}

// SeeTurn keeps that the user has seen the end of a turn. Within one conversation it never goes back.
// Another conversation replaces what was kept. A session that is gone is left alone.
func (s *Store) SeeTurn(sessionID, conversation string, ended time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		_, err := tx.Exec(`INSERT INTO seen_turns(session_id,conversation_id,turn_ended_at)
			SELECT id,?,? FROM sessions WHERE id=?
			ON CONFLICT(session_id) DO UPDATE SET conversation_id=excluded.conversation_id, turn_ended_at=excluded.turn_ended_at
			WHERE seen_turns.conversation_id<>excluded.conversation_id OR seen_turns.turn_ended_at<excluded.turn_ended_at`,
			conversation, formatTime(ended), sessionID)
		if err != nil {
			return fmt.Errorf("store: see turn: %w", err)
		}
		return nil
	})
}

// SeenTurns gives what has been seen, by session.
func (s *Store) SeenTurns() (map[string]SeenTurn, error) {
	rows, err := s.db.Query(`SELECT session_id,conversation_id,turn_ended_at FROM seen_turns`)
	if err != nil {
		return nil, fmt.Errorf("store: seen turns: %w", err)
	}
	defer rows.Close()
	out := map[string]SeenTurn{}
	for rows.Next() {
		var id, at string
		var seen SeenTurn
		if err := rows.Scan(&id, &seen.ConversationID, &at); err != nil {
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
