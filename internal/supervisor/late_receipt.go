package supervisor

import (
	"errors"
	"log"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/engeloded/helmyard/internal/store"
)

// How long after its delivery a message can still be seen to have arrived. An agent can write it
// down late, as one that first compacts its conversation or runs a slow hook.
var lateWait = 10 * time.Minute

// doubt is a message of the user that was typed and not seen to arrive.
type doubt struct {
	messageID string
	to        recipient
	text      string
	photos    int
	since     time.Time
}

// doubts has the last one of each session. They are kept in memory only: after a restart they stay
// unconfirmed, as nobody knows what was typed since.
type doubts struct {
	sync.Mutex
	bySession map[string]doubt
}

// doubt logs why nobody knows what became of the message, and keeps it so that a later look can
// tell. The log never holds the text.
func (s *Supervisor) doubt(sessionID, messageID string, e errand, d delivery) {
	cause := "no receipt"
	if d.err != nil {
		cause = d.err.Error()
	}
	log.Printf("message %s to session %s: unconfirmed: %s (agent %s, box %s, %d photos, %d characters)",
		messageID, sessionID, cause, d.to.row.Harness, d.saw, len(e.photos), utf8.RuneCountInString(e.text))
	if e.shell || d.to.row.ID == "" {
		return
	}
	s.doubts.Lock()
	defer s.doubts.Unlock()
	if s.doubts.bySession == nil {
		s.doubts.bySession = map[string]doubt{}
	}
	s.doubts.bySession[sessionID] = doubt{messageID: messageID, to: d.to, text: e.text, photos: len(e.photos), since: time.Now()}
}

func (s *Supervisor) doubtOf(sessionID string) (doubt, bool) {
	s.doubts.Lock()
	defer s.doubts.Unlock()
	held, ok := s.doubts.bySession[sessionID]
	if ok && time.Since(held.since) > lateWait {
		delete(s.doubts.bySession, sessionID)
		return doubt{}, false
	}
	return held, ok
}

// lookLate looks again for a message that is on record as unconfirmed, and returns its record.
// It looks only when somebody asks, by the same rule as the delivery did.
func (s *Supervisor) lookLate(m store.SessionMessage) (store.SessionMessage, error) {
	held, ok := s.doubtOf(m.SessionID)
	if !ok || held.messageID != m.ID || !received(s.withNewTalks(held.to), held.text, held.photos) {
		return m, nil
	}
	err := s.cfg.Store.SettleMessage(m.ID, store.MessageDelivered, "")
	if errors.Is(err, store.ErrNotFound) { // settled by another request
		return s.cfg.Store.SessionMessage(m.ID)
	}
	if err != nil {
		return m, err
	}
	log.Printf("message %s to session %s: delivered, seen %s after it was given up", m.ID, m.SessionID, time.Since(held.since).Round(time.Second))
	m.Outcome, m.Reason = store.MessageDelivered, ""
	return m, nil
}

// endDoubt looks a last time, and forgets the message: what is typed next can hold the same words.
func (s *Supervisor) endDoubt(sessionID string) {
	held, ok := s.doubtOf(sessionID)
	if !ok {
		return
	}
	m, err := s.cfg.Store.SessionMessage(held.messageID)
	if err == nil && m.Outcome == store.MessageUnconfirmed {
		_, err = s.lookLate(m)
	}
	if err != nil {
		log.Printf("message %s to session %s: not looked at again: %v", held.messageID, sessionID, err)
	}
	s.doubts.Lock()
	defer s.doubts.Unlock()
	delete(s.doubts.bySession, sessionID)
}
