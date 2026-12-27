package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MailKind tells a message from the daemon's notice of what became of one.
type MailKind string

const (
	MailMessage MailKind = "message"
	MailNotice  MailKind = "notice"
)

// MailState is where a message between sessions is.
type MailState string

const (
	// MailWaiting means nothing was typed yet.
	MailWaiting MailState = "waiting"
	// MailTyping means it is being typed. One that is found so at a start was cut off.
	MailTyping MailState = "typing"
	// MailDelivered means the recipient started a turn on it, not that it did the work.
	MailDelivered MailState = "delivered"
	// MailUnclear means it may have been typed. It is never tried again.
	MailUnclear MailState = "unclear"
	// MailRefused, MailExpired and MailCancelled mean nothing was typed, and nothing will be.
	MailRefused   MailState = "refused"
	MailExpired   MailState = "expired"
	MailCancelled MailState = "cancelled"
)

// Ended reports that nothing more becomes of the message.
func (s MailState) Ended() bool { return s != MailWaiting && s != MailTyping }

// Mail is one message to a session from another one, or from a program outside any.
type Mail struct {
	ID        string
	Kind      MailKind
	Recipient string
	// Sender is the session that sent it, "" for a program outside any and for a notice.
	Sender     string
	SenderName string
	// Body is "" once the message has ended.
	Body string
	// Tell says that the sender is told how it ended.
	Tell  bool
	State MailState
	// Reason is why it waits, or why it was refused.
	Reason    string
	CreatedAt time.Time
	ExpiresAt time.Time
	UpdatedAt time.Time
}

var (
	// ErrMailKnown means a message with that id is there already.
	ErrMailKnown = errors.New("store: there is a message with that id")
	// ErrMailFull means too many messages wait for the recipient.
	ErrMailFull = errors.New("store: too many messages wait for this session")
	// ErrMailMoved means the message is no longer in the state the caller acted on.
	ErrMailMoved = errors.New("store: the message is being typed, or has ended")
)

// maxWaitingMail bounds the queue of one recipient, for senders that never stop.
const maxWaitingMail = 100

const mailColumns = `id,kind,recipient,sender,sender_name,body,tell,state,reason,created_at,expires_at,updated_at`

func scanMail(row scanner) (m Mail, err error) {
	var created, expires, updated string
	err = row.Scan(&m.ID, &m.Kind, &m.Recipient, &m.Sender, &m.SenderName, &m.Body, &m.Tell, &m.State, &m.Reason, &created, &expires, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Mail{}, ErrNotFound
	}
	for _, t := range []struct {
		from string
		to   *time.Time
	}{{created, &m.CreatedAt}, {expires, &m.ExpiresAt}, {updated, &m.UpdatedAt}} {
		if err == nil {
			*t.to, err = time.Parse(timeFormat, t.from)
		}
	}
	if err != nil {
		return Mail{}, fmt.Errorf("store: read mail: %w", err)
	}
	return m, nil
}

func insertMail(tx *sql.Tx, now string, m Mail) error {
	if _, err := tx.Exec(`INSERT INTO mail(`+mailColumns+`) VALUES(?,?,?,?,?,?,?,?,'',?,?,?)`,
		m.ID, m.Kind, m.Recipient, m.Sender, m.SenderName, m.Body, m.Tell, MailWaiting, now, formatTime(m.ExpiresAt), now); err != nil {
		return fmt.Errorf("store: add mail: %w", err)
	}
	return nil
}

// AddMail puts a message at the end of the queue. With ErrMailKnown it returns the one that is
// there.
func (s *Store) AddMail(m Mail) (Mail, error) {
	if m.ID == "" || m.Recipient == "" || m.Body == "" || m.ExpiresAt.IsZero() {
		return Mail{}, errors.New("store: incomplete mail")
	}
	var out Mail
	known := false
	err := s.write(func(tx *sql.Tx, now string) error {
		read := func() (Mail, error) {
			return scanMail(tx.QueryRow(`SELECT `+mailColumns+` FROM mail WHERE id=?`, m.ID))
		}
		var err error
		if out, err = read(); err == nil {
			known = true
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		var waiting int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM mail WHERE recipient=? AND state=? AND kind=?`, m.Recipient, MailWaiting, MailMessage).Scan(&waiting); err != nil {
			return fmt.Errorf("store: add mail: %w", err)
		}
		if waiting >= maxWaitingMail {
			return ErrMailFull
		}
		if err := insertMail(tx, now, m); err != nil {
			return err
		}
		out, err = read()
		return err
	})
	if err == nil && known {
		err = ErrMailKnown
	}
	return out, err
}

// Mail returns one message, or ErrNotFound.
func (s *Store) Mail(id string) (Mail, error) {
	return scanMail(s.db.QueryRow(`SELECT `+mailColumns+` FROM mail WHERE id=?`, id))
}

// OpenMail lists the messages that have not ended, in the order in which they came.
func (s *Store) OpenMail() ([]Mail, error) {
	return s.listMail(`SELECT ` + mailColumns + ` FROM mail WHERE state IN ('waiting','typing') ORDER BY seq`)
}

// RecentMail lists the newest messages, oldest first: all, or those to and from one session.
func (s *Store) RecentMail(session string, limit int) ([]Mail, error) {
	return s.listMail(`SELECT `+mailColumns+` FROM (SELECT * FROM mail WHERE ?1='' OR recipient=?1 OR sender=?1 ORDER BY seq DESC LIMIT ?2) ORDER BY seq`, session, limit)
}

func (s *Store) listMail(query string, args ...any) ([]Mail, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list mail: %w", err)
	}
	defer rows.Close()
	var out []Mail
	for rows.Next() {
		m, err := scanMail(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// HoldMail notes why the messages wait.
func (s *Store) HoldMail(ids []string, reason string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		_, err := tx.Exec(`UPDATE mail SET reason=?,updated_at=? WHERE state='waiting' AND reason<>? AND id IN (`+places(ids)+`)`, args(ids, reason, now, reason)...)
		return err
	})
}

// ClaimMail marks waiting messages as being typed, all or none. It comes before the first key,
// so none is ever typed twice. ErrMailMoved means one of them was cancelled meanwhile.
func (s *Store) ClaimMail(ids []string) error {
	return s.write(func(tx *sql.Tx, now string) error { return moveMail(tx, now, ids, MailWaiting, MailTyping, "") })
}

// EndMail records what became of messages that are in the state from, and adds the notices of it
// in the same step. ErrMailMoved means one of them was not in that state, and nothing changed.
func (s *Store) EndMail(ids []string, from, to MailState, reason string, notices []Mail) error {
	if from.Ended() || !to.Ended() {
		return fmt.Errorf("store: mail does not end from %s as %s", from, to)
	}
	return s.write(func(tx *sql.Tx, now string) error {
		if err := moveMail(tx, now, ids, from, to, reason); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail SET body='' WHERE id IN (`+places(ids)+`)`, args(ids)...); err != nil {
			return fmt.Errorf("store: end mail: %w", err)
		}
		for _, n := range notices {
			if err := insertMail(tx, now, n); err != nil {
				return err
			}
		}
		return nil
	})
}

func moveMail(tx *sql.Tx, now string, ids []string, from, to MailState, reason string) error {
	res, err := tx.Exec(`UPDATE mail SET state=?,reason=?,updated_at=? WHERE state=? AND id IN (`+places(ids)+`)`, args(ids, to, reason, now, from)...)
	if err != nil {
		return fmt.Errorf("store: move mail: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: move mail: %w", err)
	} else if n != int64(len(ids)) {
		return ErrMailMoved
	}
	return nil
}

// PruneMail forgets the messages that ended before that time.
func (s *Store) PruneMail(before time.Time) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec(`DELETE FROM mail WHERE state NOT IN ('waiting','typing') AND updated_at<?`, formatTime(before)); err != nil {
			return fmt.Errorf("store: prune mail: %w", err)
		}
		return nil
	})
}

func places(ids []string) string { return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") }

// args are the values of a statement, those of its list of ids last.
func args(ids []string, first ...any) []any {
	for _, id := range ids {
		first = append(first, id)
	}
	return first
}
