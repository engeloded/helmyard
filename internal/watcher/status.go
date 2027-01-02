package watcher

import (
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

// Claude writes down at once that it works, waits for the user or asks something. Its hooks say that
// it asks only some seconds later, and never that it goes on. So for a Claude of the app its own status
// goes first, and what the hooks say adds the words.

const (
	// statusSettle is how long a Claude has to ask with nothing else telling what: a question has a hook
	// of its own, and its answer is in the conversation a moment before or after the status changes.
	statusSettle = 500 * time.Millisecond
	// noticeWithin is how long after Claude began to ask its notice can come.
	noticeWithin = 15 * time.Second
	// exitPlanTool is the call with which Claude asks about a plan. It can be missing while it asks.
	exitPlanTool = "ExitPlanMode"
)

// statusSight is what is known of a request that Claude's status tells of.
type statusSight struct {
	since time.Time // by Claude itself
	// alone is since when nothing else tells what it is, zero while something does.
	alone time.Time
	// shown says that it was told. What it was told as stays, since alerts go by that.
	shown   bool
	plan    bool
	preview string
}

func (w *Watcher) process(session Session) harness.ClaudeProcess {
	if w.cfg.Process == nil || session.Conversation == "" {
		return harness.ClaudeProcess{}
	}
	return w.cfg.Process(session.ID, session.Conversation)
}

// requestSince is since when the session's Claude asks something itself, by its status.
func (w *Watcher) requestSince(session Session) (time.Time, bool) {
	p := w.process(session)
	return p.StatusSince(), p.Wait() == harness.ClaudeWaitRequest && !p.StatusSince().IsZero()
}

// overruled reports that a marker of the session's Claude says nothing beside its status: the agent went
// on, or asks what addRequests tells of. An explicit question is never overruled.
func (w *Watcher) overruled(m marker.Marker, session Session) bool {
	if q, ok := m.Explicit(); ok {
		if _, f := w.transcript(m); !f.answered(q) {
			return false
		}
	}
	p := w.process(session)
	later := p.StatusSince().After(m.WrittenAt)
	switch m.Asks {
	case marker.Message:
		// It is busy while Stop hooks run, which can make it go on. Once it gave notice that it waits, only
		// what came after that counts.
		return p.Busy() && (later || !m.Noticed())
	case marker.Dialog:
		since, asks := w.requestSince(session)
		switch {
		case !asks:
			return later && (p.Busy() || !p.IdleSince().IsZero())
		case m.WrittenAt.Before(since):
			return true // it was of an earlier one
		case m.WrittenAt.Before(since.Add(noticeWithin)):
			w.notices[session.Conversation] = m.Prompt
			return true
		}
	}
	return false
}

// addRequests adds what the sessions' Claudes ask by their status, where nothing else tells of it.
func (w *Watcher) addRequests(snap *Snapshot, sessions []Session) {
	for _, session := range sessions {
		if session.Ended || session.Conversation == "" {
			continue
		}
		if guard.Do("looking at what a session asks", func() error { w.addRequest(snap, session); return nil }) != nil {
			snap.hold(session.Conversation)
			snap.Unparseable++
		}
	}
}

func (w *Watcher) addRequest(snap *Snapshot, session Session) {
	since, asks := w.requestSince(session)
	if !asks {
		return
	}
	conversation := session.Conversation
	sight, known := w.requests[conversation]
	if !known || !sight.since.Equal(since) {
		sight = statusSight{since: since, alone: since}
	}
	defer func() { w.requestsSeen[conversation] = sight }()
	if snap.PendingDialogs[conversation] || slices.ContainsFunc(snap.Asks, func(ask Ask) bool {
		return ask.Conversation == conversation && ask.Asks != marker.Message
	}) {
		sight.alone = time.Time{}
		return
	}
	if sight.alone.IsZero() {
		sight.alone = snap.At
	}
	notice, noticed := w.notices[conversation]
	if left := statusSettle - snap.At.Sub(sight.alone); left > 0 && !noticed && !sight.shown {
		snap.hold(conversation) // nothing is typed into it meanwhile
		w.lookAgainIn(left)
		return
	}
	if !sight.shown {
		sight.shown = true
		sight.plan, sight.preview = w.openPlan(session)
	}
	// That a turn ended is no news beside it.
	snap.Asks = slices.DeleteFunc(snap.Asks, func(ask Ask) bool { return ask.Conversation == conversation })
	ask := Ask{Conversation: conversation, SessionID: session.ID, Cwd: session.Cwd, Asks: marker.Dialog, Prompt: notice,
		ID: since.Format(time.RFC3339Nano), Since: since, Unexplained: !noticed}
	if sight.plan {
		ask.Asks, ask.Prompt, ask.PlanPreview = marker.Plan, "", sight.preview
	}
	snap.Asks = append(snap.Asks, ask)
}

// openPlan reports that what the session's Claude asks is about its plan, and how that begins.
func (w *Watcher) openPlan(session Session) (open bool, preview string) {
	path, f := w.transcript(marker.Marker{Conversation: session.Conversation, Harness: store.HarnessClaude, ConfigDir: session.ConfigDir})
	if f.tool.name != "" && f.tool.name != exitPlanTool {
		return false, "" // it is about that call
	}
	file := chat.File{ID: session.Conversation, Path: path, Format: harness.TranscriptFormatClaude}
	plan, err := chat.Proposed(file)
	if err != nil || plan.ID == "" {
		return false, ""
	}
	if answer, err := chat.AnswerTo(file, plan); err != nil || answer != chat.PlanOpen {
		return false, ""
	}
	return true, previewOf(plan)
}

// lookAgainIn asks for another look after that time, for what changes by time alone.
func (w *Watcher) lookAgainIn(pause time.Duration) {
	if w.lookAgain == 0 || pause < w.lookAgain {
		w.lookAgain = pause
	}
}
