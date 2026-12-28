package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// AgentName is what is known of the name that a session's agent has for its conversation.
type AgentName struct {
	// Conversation is the one that Seen is of, "" when nothing was read of any.
	Conversation string
	// Seen is the last name read from the agent.
	Seen string
	// Wanted is the name that the agent still has to get, "" for nothing to hand over.
	Wanted string
}

// AgentName returns what is known of the session's, false when nobody has looked yet.
func (s *Store) AgentName(sessionID string) (AgentName, bool, error) {
	var out AgentName
	err := s.db.QueryRow(`SELECT conversation_id, seen, wanted FROM agent_names WHERE session_id=?`, sessionID).
		Scan(&out.Conversation, &out.Seen, &out.Wanted)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentName{}, false, nil
	}
	if err != nil {
		return AgentName{}, false, fmt.Errorf("store: read the agent's name: %w", err)
	}
	return out, true, nil
}

// PendingNames are the sessions whose agent still has to get a name.
func (s *Store) PendingNames() ([]string, error) {
	rows, err := s.db.Query(`SELECT session_id FROM agent_names WHERE wanted<>'' ORDER BY session_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list names to hand over: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: list names to hand over: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Rename is the user's new name of a session, with what is then known of the agent's: both or
// neither. name is nil for a session whose agent has no names.
func (s *Store) Rename(id, label string, name *AgentName) (Session, error) {
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET label=?, updated_at=? WHERE id=?`, label, now, id)
		if err := changedOne(res, err, ErrNotFound); err != nil {
			return err
		}
		if name != nil {
			if err := putAgentNameTx(tx, id, *name); err != nil {
				return err
			}
		}
		out, err = sessionTx(tx, id)
		return err
	})
	if err != nil {
		return Session{}, fmt.Errorf("store: rename: %w", err)
	}
	return out, nil
}

// NoteAgentName records what was read of an agent's name, and the label that follows from it, if
// any. It writes only when what was known is still was, nil for nothing: otherwise it returns
// ErrStateChanged, and the next look decides anew. A label taken from an agent does not count as a
// change of the session, which keeps its place in lists.
func (s *Store) NoteAgentName(id string, was *AgentName, now AgentName, label *string) error {
	err := s.write(func(tx *sql.Tx, _ string) error {
		var have AgentName
		err := tx.QueryRow(`SELECT conversation_id, seen, wanted FROM agent_names WHERE session_id=?`, id).
			Scan(&have.Conversation, &have.Seen, &have.Wanted)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if was != nil {
				return ErrStateChanged
			}
		case err != nil:
			return err
		case was == nil || have != *was:
			return ErrStateChanged
		}
		if err := putAgentNameTx(tx, id, now); err != nil {
			return err
		}
		if label == nil {
			return nil
		}
		res, err := tx.Exec(`UPDATE sessions SET label=? WHERE id=?`, *label, id)
		return changedOne(res, err, ErrNotFound)
	})
	if err != nil {
		return fmt.Errorf("store: note the agent's name: %w", err)
	}
	return nil
}

func putAgentNameTx(tx *sql.Tx, sessionID string, name AgentName) error {
	_, err := tx.Exec(`INSERT INTO agent_names(session_id,conversation_id,seen,wanted) VALUES(?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET conversation_id=excluded.conversation_id, seen=excluded.seen, wanted=excluded.wanted`,
		sessionID, name.Conversation, name.Seen, name.Wanted)
	if err != nil {
		return fmt.Errorf("store: keep the agent's name: %w", err)
	}
	return nil
}
