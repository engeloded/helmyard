package supervisor

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// How long after the typing an agent can have written a message down for it to count, as one that
// first compacts its conversation, runs a slow hook or finishes a long step.
var lateWait = 30 * time.Minute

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
func (s *Supervisor) doubt(sessionID string, e errand, d delivery) {
	cause := "no receipt"
	if d.err != nil {
		cause = d.err.Error()
	}
	log.Printf("message %s to session %s: unconfirmed: %s (agent %s, box %s, %d photos, %d characters)",
		e.messageID, sessionID, cause, d.to.row.Harness, d.saw, len(e.photos), utf8.RuneCountInString(e.text))
	if e.shell || d.to.row.ID == "" {
		return
	}
	s.doubts.Lock()
	defer s.doubts.Unlock()
	if s.doubts.bySession == nil {
		s.doubts.bySession = map[string]doubt{}
	}
	s.doubts.bySession[sessionID] = doubt{messageID: e.messageID, to: d.to, text: e.text, photos: len(e.photos), since: time.Now()}
}

func (s *Supervisor) doubtOf(sessionID string) (doubt, bool) {
	s.doubts.Lock()
	defer s.doubts.Unlock()
	held, ok := s.doubts.bySession[sessionID]
	return held, ok
}

// lookLate looks again for a message that is on record as unconfirmed, and returns its record.
// It looks only when somebody asks, by the same rule as the delivery did.
func (s *Supervisor) lookLate(m store.SessionMessage) (store.SessionMessage, error) {
	held, ok := s.doubtOf(m.SessionID)
	if !ok || held.messageID != m.ID || held.to.twin {
		return m, nil
	}
	talks := s.withNewTalks(held.to)
	for i := range talks {
		talks[i].until = held.since.Add(lateWait)
	}
	if !received(talks, held.text, held.photos) {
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

// endDoubt is called before a message is typed. It looks a last time for the one in doubt and
// forgets it. It reports that an equal message is still on its way: that one, or one that the
// agent has queued.
func (s *Supervisor) endDoubt(ctx context.Context, to recipient, e errand) (twin bool) {
	message := UserMessage{Text: e.text, Photos: e.photos}
	if held, ok := s.doubtOf(to.row.ID); ok {
		m, err := s.cfg.Store.SessionMessage(held.messageID)
		if err == nil && m.Outcome == store.MessageUnconfirmed {
			m, err = s.lookLate(m)
		}
		if err != nil {
			log.Printf("message %s to session %s: not looked at again: %v", held.messageID, to.row.ID, err)
		}
		twin = m.Outcome != store.MessageDelivered && len(e.photos) == held.photos && harness.Bare(e.text) == harness.Bare(held.text)
		s.doubts.Lock()
		delete(s.doubts.bySession, to.row.ID)
		s.doubts.Unlock()
	}
	if twin || e.shell || to.queue.FromLine == nil && to.queue.FromScreen == nil {
		return twin
	}
	queued, err := s.queueOf(ctx, to)
	// A queue that cannot be read can hold anything.
	return err != nil || slices.ContainsFunc(queued, func(q harness.Queued) bool { return sameMessage(q, message) })
}
