package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestSinceWhenWorkIsLeftRunning(t *testing.T) {
	since := time.UnixMilli(1_900_000_000_000).UTC()
	written := since.Add(-time.Minute)
	codex := runningClaude
	codex.Harness = store.HarnessCodex
	says := func(status string) harness.ClaudeProcess {
		return harness.ClaudeProcess{Status: status, StatusUpdatedAt: since.UnixMilli()}
	}
	command, subagent := supervisor.Left{Command: true, Since: written}, supervisor.Left{Subagent: true, Since: written}
	for name, c := range map[string]struct {
		row     store.Session
		left    supervisor.Left
		claude  harness.ClaudeProcess
		since   time.Time
		running bool
	}{
		"nothing":                  {runningClaude, supervisor.Left{}, says("idle"), time.Time{}, false},
		"Claude says so itself":    {runningClaude, supervisor.Left{}, says("shell"), since, true},
		"a command of an idle one": {runningClaude, command, says("idle"), since, true},
		"a command of a busy one":  {runningClaude, command, says("busy"), time.Time{}, true},
		"a busy one":               {runningClaude, supervisor.Left{}, says("busy"), time.Time{}, true},
		"a command, while it asks": {runningClaude, command, says("waiting"), time.Time{}, true},
		"a subagent without end":   {runningClaude, subagent, says("idle"), time.Time{}, false},
		"a command, no status":     {runningClaude, command, harness.ClaudeProcess{}, written, true},
		"a subagent":               {runningClaude, subagent, says("shell"), time.Time{}, true},
		"a command of a Codex":     {codex, command, harness.ClaudeProcess{}, written, true},
		"nothing of a Codex":       {codex, supervisor.Left{}, harness.ClaudeProcess{}, time.Time{}, false},
	} {
		b := newBackground(func(context.Context, store.Session) (supervisor.Left, error) { return c.left, nil },
			func(string, string) harness.ClaudeProcess { return c.claude })
		b.begin(context.Background(), []store.Session{c.row})
		got, running := b.of(watcher.Session{ID: c.row.ID, Conversation: c.row.ConversationID})
		if !got.Equal(c.since) || running != c.running {
			t.Errorf("%s: %v %v, want %v %v", name, got, running, c.since, c.running)
		}
	}
}

// It is looked at no more than once a second, and what was found stands a while when a look fails.
func TestTheLastAnswerAboutWorkStandsAWhile(t *testing.T) {
	type look struct {
		after   time.Duration
		status  string // of Claude
		left    supervisor.Left
		err     error
		crash   bool
		running bool
		looks   int // so far
	}
	command, subagent, nothing := supervisor.Left{Command: true}, supervisor.Left{Subagent: true}, supervisor.Left{}
	failed := errors.New("made up")
	for name, looks := range map[string][]look{
		"a look that fails": {
			{left: command, running: true, looks: 1},
			{after: 100 * time.Millisecond, running: true, looks: 1},
			{after: time.Second, err: failed, running: true, looks: 2},
			{after: time.Second, crash: true, running: true, looks: 3},
			{after: holdActivity, err: failed, looks: 4},
			{after: time.Second, left: command, running: true, looks: 5},
		},
		"busy, then idle while looks fail": {
			{status: "shell", left: command, running: true, looks: 1},
			{after: time.Second, status: "busy", running: true, looks: 1}, // not looked at, so nothing is learned
			{after: time.Second, status: "idle", err: failed, running: true, looks: 2},
			{after: holdActivity, status: "idle", err: failed, looks: 3},
		},
		"busy for long, then idle while looks fail": {
			{status: "idle", left: command, running: true, looks: 1},
			{after: time.Hour, status: "busy", running: true, looks: 1},
			{after: time.Second, status: "idle", err: failed, looks: 2},
		},
		"a subagent, and no look for commands works": {
			{left: subagent, err: failed, running: true, looks: 1},
			{after: time.Hour, left: subagent, err: failed, running: true, looks: 2},
			{after: time.Second, left: nothing, running: false, looks: 3},
			{after: time.Second, left: subagent, err: failed, running: true, looks: 4},
		},
	} {
		t.Run(name, func(t *testing.T) {
			at, made := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), 0
			var now look
			b := newBackground(func(context.Context, store.Session) (supervisor.Left, error) {
				if made++; now.crash {
					panic("made up")
				}
				return now.left, now.err
			}, func(string, string) harness.ClaudeProcess { return harness.ClaudeProcess{Status: now.status} })
			b.now = func() time.Time { return at }
			for i, one := range looks {
				now, at = one, at.Add(one.after)
				b.begin(context.Background(), []store.Session{runningClaude})
				if _, running := b.of(watcher.Session{ID: runningClaude.ID}); running != one.running || made != one.looks {
					t.Errorf("%d: running %v after %d looks, want %v after %d", i, running, made, one.running, one.looks)
				}
			}
		})
	}
}
