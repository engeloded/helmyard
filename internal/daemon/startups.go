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
	seen     int // times in a row
	// held is since when it asks about a message it holds back, zero while it does not, and
	// looked when that was last looked for.
	held, looked time.Time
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
// tells of a session goes before its screen. A shell asks nothing.
func (s *startups) look(ctx context.Context, read startReader, rows []store.Session, runs []store.Run, snap watcher.Snapshot) ([]watcher.Ask, error) {
	told, asked := map[string]bool{}, map[string]bool{}
	for _, ask := range snap.Asks {
		told[ask.SessionID] = true
		// That a turn ended is no question, and a held message can come after it.
		asked[ask.SessionID] = asked[ask.SessionID] || ask.Asks != marker.Message
	}
	next := make(map[string]startup, len(rows))
	var asks []watcher.Ask
	var errs []error
	for i, row := range rows {
		run := runs[i]
		one := s.runs[run.ID]
		begun := one.over
		if row.State == store.StateRunning && !row.Harness.IsShell() && !one.over && !snap.Ended[row.ID] {
			screen, known, err := read.guarded(ctx, row.ID)
			if err != nil {
				errs = append(errs, fmt.Errorf("the screen of session %s: %w", row.ID, err))
			} else if known {
				one = one.after(screen, run.StartedAt, snap.At)
			}
			if one.asks(run.StartedAt, snap.At) && !told[row.ID] && !snap.PendingDialogs[row.ConversationID] {
				asks = append(asks, watcher.Ask{
					Conversation: row.ConversationID, SessionID: row.ID, Cwd: row.Cwd,
					ID: run.ID + "|" + one.wait.Kind, Asks: marker.Dialog, Prompt: one.wait.Says, Since: one.since, InTerminal: !one.wait.InChat(),
				})
			}
		}
		if row.State == store.StateRunning && row.Harness == store.HarnessClaude && begun && !snap.Ended[row.ID] {
			if snap.At.Sub(one.looked) >= heldEvery {
				screen, known, err := read.guarded(ctx, row.ID)
				if one.looked = snap.At; err != nil {
					errs = append(errs, fmt.Errorf("the screen of session %s: %w", row.ID, err))
				} else if known {
					one = one.holds(screen, snap.At)
				}
			}
			if !one.held.IsZero() && !asked[row.ID] {
				asks = append(asks, watcher.Ask{
					Conversation: row.ConversationID, SessionID: row.ID, Cwd: row.Cwd,
					ID: run.ID + "|" + harness.HeldKind + "|" + one.held.UTC().Format(time.RFC3339), Asks: marker.Dialog, Prompt: one.wait.Says, Since: one.held,
				})
			}
		}
		next[run.ID] = one
	}
	s.runs = next
	return asks, errors.Join(errs...)
}

// after is the start once the screen was seen.
func (s startup) after(screen harness.StartScreen, started, now time.Time) startup {
	if screen.Wait != s.wait {
		s.wait, s.since, s.seen = screen.Wait, now, 0
	}
	s.seen++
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
	return s.wait != (harness.StartWait{}) && (s.seen > 1 || now.Sub(started) >= startFlash)
}
