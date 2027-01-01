package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MessageOutcome is what became of a message to a session.
type MessageOutcome string

const (
	// MessageDelivered means the recipient started a turn on it.
	MessageDelivered MessageOutcome = "delivered"
	// MessageUnconfirmed means it may have been typed, but no turn was seen to start.
	MessageUnconfirmed MessageOutcome = "unconfirmed"
	// MessageRefused means the message was not submitted, or the agent explicitly refused it.
	MessageRefused MessageOutcome = "refused"
	// MessageWaiting means that the daemon keeps a shell line until the agent is free. It is never on
	// record: the record says RefusedShellDropped meanwhile.
	MessageWaiting MessageOutcome = "waiting"
)

// MessageRefusal is why a message was refused.
type MessageRefusal string

const (
	RefusedNotFound MessageRefusal = "not-found"
	RefusedDead     MessageRefusal = "dead"
	RefusedBusy     MessageRefusal = "busy"
	RefusedQuestion MessageRefusal = "question"
	RefusedDraft    MessageRefusal = "draft"
	// RefusedSubagent means the terminal shows a subagent, which would get the keys.
	RefusedSubagent MessageRefusal = "subagent"
	// RefusedSidePane means the terminal is in the pane beside the agent, which would get the keys.
	RefusedSidePane MessageRefusal = "side-pane"
	// RefusedUnchecked means it could not be found out whether the session is idle.
	RefusedUnchecked MessageRefusal = "unchecked"
	// RefusedCommand means the agent does not know the command, and gave the text back.
	RefusedCommand MessageRefusal = "command"
	// RefusedNotSubmitted means the send stopped before asking the agent to submit.
	RefusedNotSubmitted MessageRefusal = "not-submitted"
	// RefusedTerminal means that the command is one for the terminal alone, and RefusedUnsure that the
	// user has to confirm it first.
	RefusedTerminal MessageRefusal = "terminal"
	RefusedUnsure   MessageRefusal = "unsure"
	// RefusedDefault means the same, since the command also counts for new sessions. RefusedModel
	// means that it would choose the model for them, which Chat has a list for.
	RefusedDefault MessageRefusal = "default"
	RefusedModel   MessageRefusal = "model"
	// RefusedStays means that the page on the screen did not close.
	RefusedStays MessageRefusal = "stays"
	// RefusedUnanswered means that the question was still on the screen after its answer.
	RefusedUnanswered MessageRefusal = "unanswered"
	// RefusedUnseen means that the agent has not shown what the last key did.
	RefusedUnseen MessageRefusal = "unseen"
	// RefusedChanged means that the plan is not the one the user read, or that the agent has begun
	// with it.
	RefusedChanged MessageRefusal = "changed"
	// RefusedUnfound means that the agent's screen did not show the message to go back to.
	RefusedUnfound MessageRefusal = "unfound"
	// RefusedShellBusy means that a shell line has to wait until the agent has finished, or another
	// such line.
	RefusedShellBusy MessageRefusal = "shell-busy"
	// RefusedShellWaiting means that another one waits for that already.
	RefusedShellWaiting MessageRefusal = "shell-waiting"
	// RefusedShellMenu means that a menu or a dialog is on the agent's screen in place of its message
	// box, which a shell line waits for. No message is refused for it.
	RefusedShellMenu MessageRefusal = "shell-menu"
	// RefusedShellDropped means that the line waited, and that the daemon or the agent ended before
	// its turn came. RefusedShellCancelled means that the user took it back.
	RefusedShellDropped   MessageRefusal = "shell-dropped"
	RefusedShellCancelled MessageRefusal = "shell-cancelled"
	// RefusedShellUnread means that a shell line could not be read back in full, so nothing ran, and
	// the message box is empty again. RefusedShellLeft means that it is not.
	RefusedShellUnread MessageRefusal = "shell-unread"
	RefusedShellLeft   MessageRefusal = "shell-left"
	// RefusedShellMode means that the message box stands in shell mode, where a message would run.
	RefusedShellMode MessageRefusal = "shell-mode"
	// RefusedAddress means that the address is not where the sign-in to the server ends.
	RefusedAddress MessageRefusal = "address"
	// RefusedAnswered means that the dialog on the screen has its answer already.
	RefusedAnswered MessageRefusal = "answered"
	// RefusedUnkept means that the agent has messages queued, and that what it gives back could not
	// be stored.
	RefusedUnkept MessageRefusal = "unkept"
	// RefusedQueue means that the whole of what the agent has queued is not known, only that it
	// is there.
	RefusedQueue MessageRefusal = "queue"

	// These say more than RefusedBusy, and only of messages between sessions.

	// RefusedTurn means a turn runs.
	RefusedTurn MessageRefusal = "turn"
	// RefusedStopped means the last turn was interrupted or failed: someone has to look first.
	RefusedStopped MessageRefusal = "stopped"
	// RefusedScreen means the input box is not in sight: a dialog or menu, or someone scrolled up.
	RefusedScreen MessageRefusal = "screen"
	// RefusedWithdrawn means the sender took the message back before the first key.
	RefusedWithdrawn MessageRefusal = "withdrawn"
)

// SessionMessage is the record of one message to a session. It does not hold the text.
type SessionMessage struct {
	ID        string
	SessionID string
	Outcome   MessageOutcome
	Reason    MessageRefusal // "" unless refused
	CreatedAt time.Time
}

// ErrMessageKnown means a message with that id is on record already.
var ErrMessageKnown = errors.New("store: the message is on record already")

func checkOutcome(outcome MessageOutcome, reason MessageRefusal) error {
	if (outcome == MessageRefused) != (reason != "") {
		return errors.New("store: a refusal needs a reason, and only a refusal has one")
	}
	return nil
}

// RecordMessage writes the record of a message. ErrMessageKnown means another request with the
// same id came first, and ErrNotFound that there is no such session.
func (s *Store) RecordMessage(m SessionMessage) (SessionMessage, error) {
	if m.ID == "" || m.SessionID == "" {
		return SessionMessage{}, errors.New("store: incomplete session message")
	}
	if err := checkOutcome(m.Outcome, m.Reason); err != nil {
		return SessionMessage{}, err
	}
	err := s.write(func(tx *sql.Tx, now string) error {
		var sessions, known int
		if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM sessions WHERE id=?),(SELECT COUNT(*) FROM session_messages WHERE id=?)`, m.SessionID, m.ID).Scan(&sessions, &known); err != nil {
			return fmt.Errorf("store: record session message: %w", err)
		}
		if known > 0 {
			return ErrMessageKnown
		}
		if sessions == 0 {
			return ErrNotFound
		}
		var err error
		if m.CreatedAt, err = time.Parse(timeFormat, now); err != nil {
			return fmt.Errorf("store: record session message: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO session_messages(id,session_id,outcome,reason,created_at) VALUES(?,?,?,?,?)`, m.ID, m.SessionID, m.Outcome, m.Reason, now); err != nil {
			return fmt.Errorf("store: record session message: %w", err)
		}
		return nil
	})
	if err != nil {
		return SessionMessage{}, err
	}
	return m, nil
}

// SettleMessage replaces the outcome of an unconfirmed message once more is known.
func (s *Store) SettleMessage(id string, outcome MessageOutcome, reason MessageRefusal) error {
	if err := checkOutcome(outcome, reason); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`UPDATE session_messages SET outcome=?,reason=? WHERE id=? AND outcome=?`, outcome, reason, id, MessageUnconfirmed)
		return changedOne(res, err, ErrNotFound)
	})
}

// SettleWaiting replaces the record of a shell line that waits. Unconfirmed is for one that is about
// to be typed.
func (s *Store) SettleWaiting(id string, outcome MessageOutcome, reason MessageRefusal) error {
	if err := checkOutcome(outcome, reason); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`UPDATE session_messages SET outcome=?,reason=? WHERE id=? AND outcome=? AND reason=?`, outcome, reason, id, MessageRefused, RefusedShellDropped)
		return changedOne(res, err, ErrNotFound)
	})
}

// SessionMessage returns the record of one message, or ErrNotFound.
func (s *Store) SessionMessage(id string) (SessionMessage, error) {
	m := SessionMessage{ID: id}
	var created string
	err := s.db.QueryRow(`SELECT session_id,outcome,reason,created_at FROM session_messages WHERE id=?`, id).Scan(&m.SessionID, &m.Outcome, &m.Reason, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionMessage{}, ErrNotFound
	}
	if err == nil {
		m.CreatedAt, err = time.Parse(timeFormat, created)
	}
	if err != nil {
		return SessionMessage{}, fmt.Errorf("store: session message: %w", err)
	}
	return m, nil
}
