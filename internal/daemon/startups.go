package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	// startSettle is how long the input box has to be there before the start is over: an agent
	// can draw it and then ask something after all.
	startSettle = 10 * time.Second
	// startLimit ends the looking at an agent whose screen is never understood.
	startLimit = 10 * time.Minute
	// startFlash is how long after a start a question has to be seen twice. An agent shows
	// that nobody is logged in for a moment before it knows better.
	startFlash = time.Minute
	// startEvery is how often the screen of a start is read at most, and how long a question has to be
	// there to be seen twice. It is a little less than the second between two looks.
	startEvery = 900 * time.Millisecond
	// heldEvery is how often a Claude that has started is looked at for a message it holds back.
	// That question ends by itself after 5 minutes, if nobody answers.
	heldEvery = 5 * time.Second
)

// startup is what is known of the start of one run.
type startup struct {
	over     bool
	boxSince time.Time // since when the input box is there, zero while it is not
	wait     harness.StartWait
	since    time.Time
	seen     time.Time // the last time
	read     time.Time // when the screen was read last, whatever came of it
	// held is since when it asks about a message it holds back, zero while it does not.
	held time.Time
}

// startups looks at the screens of agents that start, for what they ask there, and later at those
// of Claude for a message it holds back. Nothing else tells of that. It only reads: the answer is the user's, in Chat or the terminal.
type startups struct {
	runs map[string]startup // by the run's id
}

type startReader func(ctx context.Context, sessionID string) (screen harness.StartScreen, known bool, err error)

// guarded makes a panic over one screen an error of that session.
func (read startReader) guarded(ctx context.Context, sessionID string) (screen harness.StartScreen, known bool, err error) {
	err = guard.Do("reading the screen of a start", func() (err error) { screen, known, err = read(ctx, sessionID); return err })
	return screen, known, err
}

// look returns what the starting agents wait for. rows and runs belong together. What a hook
// tells of a session goes before its screen, and the screen before what the agent's status tells alone.
// A shell asks nothing.
func (s *startups) look(ctx context.Context, read startReader, rows []store.Session, runs []store.Run, snap watcher.Snapshot) ([]watcher.Ask, error) {
	told := map[string]sessionAsks{}
	for _, ask := range snap.Asks {
		told[ask.SessionID] = told[ask.SessionID].with(ask)
	}
	next := make(map[string]startup, len(rows))
	var asks []watcher.Ask
	var errs []error
	for i, row := range rows {
		run := runs[i]
		one, others := s.runs[run.ID], told[row.ID]
		if row.State == store.StateRunning && !row.Harness.IsShell() && !snap.Ended[row.ID] {
			every, take := startEvery, func(screen harness.StartScreen) startup { return one.after(screen, run.StartedAt, snap.At) }
			begun := one.over
			if begun {
				every, take = heldEvery, func(screen harness.StartScreen) startup { return one.holds(screen, snap.At) }
			}
			if (!begun || row.Harness == store.HarnessClaude) && (snap.At.Sub(one.read) >= every || others.askedSince(one.read)) {
				screen, known, err := read.guarded(ctx, row.ID)
				if err != nil {
					errs = append(errs, fmt.Errorf("the screen of session %s: %w", row.ID, err))
				} else if known {
					one = take(screen)
				}
				one.read = snap.At
			}
			if ask, ok := one.ask(row, run, begun, others, snap); ok {
				asks = append(asks, ask)
			}
		}
		next[run.ID] = one
	}
	s.runs = next
	return asks, errors.Join(errs...)
}

// sessionAsks is what is told of one session already.
type sessionAsks struct {
	any, question bool
	// request is since when its agent says that it asks something, when nothing tells what.
	request time.Time
}

func (a sessionAsks) with(ask watcher.Ask) sessionAsks {
	if ask.Unexplained {
		a.request = ask.Since
		return a
	}
	// That a turn ended is no question, and a held message can come after it.
	a.any, a.question = true, a.question || ask.Asks != marker.Message
	return a
}

// askedSince reports that the agent asks something that a screen read then may not have shown yet.
func (a sessionAsks) askedSince(read time.Time) bool {
	return !a.request.IsZero() && read.Before(a.request.Add(startEvery/2))
}

// ask is what the agent waits for on its screen. begun says that its start was over before this look.
func (s startup) ask(row store.Session, run store.Run, begun bool, others sessionAsks, snap watcher.Snapshot) (watcher.Ask, bool) {
	ask := watcher.Ask{Conversation: row.ConversationID, SessionID: row.ID, Cwd: row.Cwd, Asks: marker.Dialog, Prompt: s.wait.Says}
	if begun {
		ask.ID, ask.Since = run.ID+"|"+harness.HeldKind+"|"+s.held.UTC().Format(time.RFC3339), s.held
		return ask, !s.held.IsZero() && !others.question
	}
	ask.ID, ask.Since, ask.InTerminal = run.ID+"|"+s.wait.Kind, s.since, !s.wait.InChat()
	sure := s.asks(run.StartedAt, snap.At) || s.wait != (harness.StartWait{}) && !others.request.IsZero()
	return ask, sure && !others.any && !snap.PendingDialogs[row.ConversationID]
}

// after is the start once the screen was seen.
func (s startup) after(screen harness.StartScreen, started, now time.Time) startup {
	if screen.Wait != s.wait {
		s.wait, s.since = screen.Wait, now
	}
	s.seen = now
	switch {
	case !screen.Box:
		s.boxSince = time.Time{}
	case s.boxSince.IsZero():
		s.boxSince = now
	}
	settled := !s.boxSince.IsZero() && now.Sub(s.boxSince) >= startSettle
	s.over = s.wait == (harness.StartWait{}) && (settled || now.Sub(started) >= startLimit)
	return s
}

// holds is a start that is over, once the screen was seen again.
func (s startup) holds(screen harness.StartScreen, now time.Time) startup {
	switch {
	case screen.Wait.Kind != harness.HeldKind:
		s.held = time.Time{}
	case s.held.IsZero():
		s.held, s.wait = now, screen.Wait
	}
	return s
}

func (s startup) asks(started, now time.Time) bool {
	return s.wait != (harness.StartWait{}) && (s.seen.Sub(s.since) >= startEvery || now.Sub(started) >= startFlash)
}
