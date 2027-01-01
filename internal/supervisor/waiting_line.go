package supervisor

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// lineLook is how often to look whether the agent is free, while a shell line waits for that.
var lineLook = 2 * time.Second

// WaitingLine is a shell line of the user that waits until the agent is free. The daemon keeps it,
// not the agent: Claude would run a line in its queue as soon as somebody stops it, and writes it
// down like a message there. Codex would run it within the turn, where nobody can stop it any more
// once the turn is over.
type WaitingLine struct {
	ID    string    `json:"id"` // of the message
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
	// Why is what it waited for at the last look: RefusedShellBusy for the agent's work.
	Why store.MessageRefusal `json:"why"`
}

// heldLine is a WaitingLine with what the daemon knows of it. Its record says RefusedShellDropped
// all the time it waits, so that it holds true whenever the daemon ends.
type heldLine struct {
	WaitingLine
	runID string
	// again is the agent that the user started after the one of the run, see agentPane.
	again procfs.Process
	// firstTry says that it may still run at once, so it does not show as one that waits.
	firstTry bool
	// entering says that it is being typed, and dropped that the user does not want it any more.
	entering, dropped bool
	gone              chan struct{}
}

// heldLines has one line for a session at most, from before the first try to enter it.
type heldLines struct {
	mu   sync.Mutex
	line map[string]*heldLine
}

func (h *heldLines) of(id string) *WaitingLine {
	h.mu.Lock()
	defer h.mu.Unlock()
	if held := h.line[id]; held != nil && !held.firstTry {
		shown := held.WaitingLine
		return &shown
	}
	return nil
}

// add keeps the line, unless the session has one. The record then says at once that it does not run
// if the daemon ends.
func (h *heldLines) add(ledger *store.Store, id string, held *heldLine) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.line[id] != nil {
		return false, nil
	}
	if err := ledger.SettleMessage(held.ID, store.MessageRefused, store.RefusedShellDropped); err != nil {
		return false, err
	}
	if h.line == nil {
		h.line = map[string]*heldLine{}
	}
	h.line[id] = held
	return true, nil
}

func (h *heldLines) waitsFor(held *heldLine, why store.MessageRefusal) {
	h.mu.Lock()
	defer h.mu.Unlock()
	held.Why = why
}

// lineWaits reports that the message is a shell line that waits for the agent, or is being entered.
func (s *Supervisor) lineWaits(id, messageID string) bool {
	s.lines.mu.Lock()
	defer s.lines.mu.Unlock()
	held := s.lines.line[id]
	return held != nil && held.ID == messageID
}

// CancelLine drops the session's shell line that waits, the one of that message or any for "". It
// reports that the line does not run: one that is being typed can.
func (s *Supervisor) CancelLine(id, messageID string) (bool, error) {
	line, err := s.dropLine(id, messageID)
	return line != nil, err
}

// dropLine is CancelLine that returns the line, nil when none was dropped.
func (s *Supervisor) dropLine(id, messageID string) (*WaitingLine, error) {
	s.lines.mu.Lock()
	defer s.lines.mu.Unlock()
	held := s.lines.line[id]
	if held == nil || messageID != "" && held.ID != messageID {
		return nil, nil
	}
	held.dropped = true
	if held.entering {
		return nil, nil // the last look before the Enter sees it
	}
	delete(s.lines.line, id)
	close(held.gone)
	line := held.WaitingLine
	return &line, s.cfg.Store.SettleWaiting(held.ID, store.MessageRefused, store.RefusedShellCancelled)
}

// isOver reports that the agent the line was for is no more.
func (held *heldLine) isOver(to recipient) bool {
	return to.runID != held.runID || to.agent.again != held.again
}

// isFor notes which agent of the run the line is for.
func (h *heldLines) isFor(held *heldLine, to recipient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	held.again = to.agent.again
}

// begin claims the line for typing. After it the record says that nobody knows whether it ran.
func (h *heldLines) begin(ledger *store.Store, held *heldLine, to recipient) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if held.dropped || held.isOver(to) {
		return errors.New("supervisor: the shell line is not wanted any more")
	}
	if err := ledger.SettleWaiting(held.ID, store.MessageUnconfirmed, ""); err != nil {
		return err
	}
	held.entering = true
	return nil
}

func (h *heldLines) wanted(held *heldLine) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !held.dropped
}

// sendShellLine runs the line, or keeps it until the agent is free. It is there for Stop and Cancel
// from before the first look at the agent.
func (s *Supervisor) sendShellLine(ctx context.Context, m store.SessionMessage, line string, e errand, deliver func(errand) delivery) (store.SessionMessage, error) {
	run, err := s.cfg.Store.LatestRun(m.SessionID)
	if err != nil {
		log.Printf("message %s to session %s: %v", m.ID, m.SessionID, err)
		return s.settleMessage(m, refused(store.RefusedUnchecked)), nil
	}
	held := &heldLine{
		WaitingLine: WaitingLine{ID: m.ID, Text: line, Since: time.Now(), Why: store.RefusedShellBusy},
		runID:       run.ID, firstTry: true, gone: make(chan struct{}),
	}
	if ok, err := s.lines.add(s.cfg.Store, m.SessionID, held); err != nil {
		return m, err
	} else if !ok {
		return s.settleMessage(m, refused(store.RefusedShellWaiting)), nil
	}
	// Only then, since this look takes a moment in which Stop has to find the line.
	// The delivery finds out what is wrong when it fails.
	_ = guard.Do("the first look for a shell line", func() error {
		to, refusal, err := s.recipientOf(ctx, m.SessionID)
		if err == nil && refusal == "" {
			s.lines.isFor(held, to)
		}
		return err
	})
	e.begin = func(to recipient) error { return s.lines.begin(s.cfg.Store, held, to) }
	e.wanted = func() bool { return s.lines.wanted(held) }
	d := deliver(e)
	if d.why != store.RefusedShellBusy || !s.waitOn(m, held) {
		return s.endLine(m, held, d), nil
	}
	go s.keepLine(ctx, m, held, e, lineLook)
	m.Outcome = store.MessageWaiting
	return m, nil
}

// canWait are the refusals that go by themselves, or when the user has done something.
var canWait = []store.MessageRefusal{store.RefusedShellBusy, store.RefusedBusy, store.RefusedQuestion, store.RefusedDraft, store.RefusedShellMode, store.RefusedSubagent, store.RefusedSidePane, store.RefusedUnchecked}

// keepLine is runWhenFree that ends the line after a panic: nobody knows then whether it ran.
func (s *Supervisor) keepLine(ctx context.Context, m store.SessionMessage, held *heldLine, e errand, look time.Duration) {
	if guard.Do("a shell line that waits", func() error { s.runWhenFree(ctx, m, held, e, look); return nil }) != nil {
		s.endLine(m, held, delivery{outcome: store.MessageUnconfirmed})
	}
}

// runWhenFree enters the line once, when the agent is free, or drops it with its session.
func (s *Supervisor) runWhenFree(ctx context.Context, m store.SessionMessage, held *heldLine, e errand, look time.Duration) {
	for {
		select {
		case <-held.gone:
			return
		case <-time.After(look):
		}
		// Most looks end here: they take no key from anybody.
		var why store.MessageRefusal
		var over bool
		if guard.Do("the look for a shell line", func() error { why, over = s.lookForLine(ctx, held, m.SessionID); return nil }) != nil {
			why = store.RefusedUnchecked
		}
		if over {
			s.endLine(m, held, refused(store.RefusedShellDropped))
			return
		}
		if why == "" {
			d := s.deliver(ctx, m.SessionID, e)
			if agentGone(d.why) { // it ended since the look
				d.why = store.RefusedShellDropped
			}
			if why = d.why; !slices.Contains(canWait, why) || !s.waitOn(m, held) {
				s.endLine(m, held, d)
				return
			}
		}
		s.lines.waitsFor(held, why)
	}
}

// agentGone reports that a refusal says that there is no agent any more.
func agentGone(why store.MessageRefusal) bool {
	return why == store.RefusedDead || why == store.RefusedNotFound
}

// lookForLine tells what the line waits for, "" when the agent is done with its work and its message
// box is there and empty. Whoever reads further up in the terminal is not disturbed for this look,
// as they are for the line. over says that this agent is no more.
func (s *Supervisor) lookForLine(ctx context.Context, held *heldLine, id string) (why store.MessageRefusal, over bool) {
	to, refusal, err := s.recipientOf(ctx, id)
	if err == nil && refusal == "" && held.isOver(to) {
		return "", true
	}
	if agentGone(refusal) {
		return refusal, true
	}
	if err == nil && refusal == "" {
		var asks bool
		if asks, err = s.asksAnything(to.talks, true); err == nil && asks {
			return store.RefusedQuestion, false
		}
	}
	if err == nil && refusal == "" {
		var busy bool
		if busy, err = s.hasWork(ctx, to); err == nil && busy {
			return store.RefusedShellBusy, false
		}
	}
	if err == nil && refusal == "" {
		var shown harness.Screen
		shown, err = s.input.View(ctx, to.pane)
		if err == nil {
			return boxTakesLine(to, shown), false
		}
	}
	if err != nil {
		log.Printf("shell line: session=%s: %v", id, err)
		return store.RefusedUnchecked, false
	}
	return refusal, false
}

// boxTakesLine tells what of the agent's screen is in the way of a shell line, "" for nothing.
func boxTakesLine(to recipient, shown harness.Screen) store.MessageRefusal {
	shown.Scrolled = false // what the agent shows is all there
	switch harness.ReadComposer(shown) {
	case harness.ComposerElsewhere:
		return elsewhere(shown)
	case harness.ComposerDraft:
		if harness.InShellMode(shown) {
			return store.RefusedShellMode
		}
		return store.RefusedDraft
	case harness.ComposerMissing:
		if shown.Side == harness.SideUnsure {
			return store.RefusedUnchecked
		}
		return store.RefusedShellMenu
	}
	// The queue is not looked for in a terminal that is scrolled up.
	if to.queue.FromScreen != nil && len(to.queue.FromScreen(shown.Rows())) > 0 {
		return store.RefusedShellBusy
	}
	return ""
}

// waitOn has a line that was not entered wait again, unless the user dropped it meanwhile.
func (s *Supervisor) waitOn(m store.SessionMessage, held *heldLine) bool {
	s.lines.mu.Lock()
	defer s.lines.mu.Unlock()
	if held.dropped {
		return false
	}
	if held.entering {
		if err := s.cfg.Store.SettleMessage(m.ID, store.MessageRefused, store.RefusedShellDropped); err != nil {
			log.Printf("shell line: id=%s: %v", m.ID, err)
			return false
		}
		held.entering = false
	}
	held.firstTry = false
	return true
}

// endLine records what became of the line, and returns that. Until then it counts as one that waits.
func (s *Supervisor) endLine(m store.SessionMessage, held *heldLine, d delivery) store.SessionMessage {
	s.lines.mu.Lock()
	defer s.lines.mu.Unlock()
	if s.lines.line[m.SessionID] != held { // cancelled, and recorded so
		m.Outcome, m.Reason = store.MessageRefused, store.RefusedShellCancelled
		return m
	}
	delete(s.lines.line, m.SessionID)
	if held.dropped && d.outcome == store.MessageRefused {
		d = refused(store.RefusedShellCancelled)
	}
	if held.entering {
		return s.settleMessage(m, d)
	}
	if d.why != store.RefusedShellDropped {
		if err := s.cfg.Store.SettleWaiting(m.ID, d.outcome, d.why); err != nil {
			log.Printf("shell line: id=%s: %v", m.ID, err) // on record it was dropped, so it did not run either
		}
	}
	m.Outcome, m.Reason = d.outcome, d.why
	return m
}
