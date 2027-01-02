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
		"a command, no status":     {runningClaude, command, harness.ClaudeProcess{}, written, true},
		"a subagent":               {runningClaude, subagent, says("shell"), time.Time{}, true},
		"a command of a Codex":     {codex, command, harness.ClaudeProcess{}, written, true},
		"nothing of a Codex":       {codex, supervisor.Left{}, harness.ClaudeProcess{}, time.Time{}, false},
	} {
		b := newBackground(func(context.Context, store.Session, bool) (supervisor.Left, error) { return c.left, nil },
			func(string, string) harness.ClaudeProcess { return c.claude })
		b.begin(context.Background(), []store.Session{c.row})
		got, running, _ := b.of(watcher.Session{ID: c.row.ID, Conversation: c.row.ConversationID})
		if !got.Equal(c.since) || running != c.running {
			t.Errorf("%s: %v %v, want %v %v", name, got, running, c.since, c.running)
		}
	}
}

// It is looked at no more than once a second, and what was found stands a while when a look fails.
func TestTheLastAnswerAboutWorkStandsAWhile(t *testing.T) {
	at, looks := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), 0
	var failing error
	b := newBackground(func(context.Context, store.Session, bool) (supervisor.Left, error) {
		looks++
		return supervisor.Left{Command: failing == nil}, failing
	}, func(string, string) harness.ClaudeProcess { return harness.ClaudeProcess{} })
	b.now = func() time.Time { return at }
	check := func(after time.Duration, want bool, wantLooks int) {
		t.Helper()
		at = at.Add(after)
		b.begin(context.Background(), []store.Session{runningClaude})
		if _, running, err := b.of(watcher.Session{ID: runningClaude.ID}); running != want || (err != nil) == want || looks != wantLooks {
			t.Errorf("running %v, %v after %d looks, want %v after %d", running, err, looks, want, wantLooks)
		}
	}
	check(0, true, 1)
	check(100*time.Millisecond, true, 1)
	failing = errors.New("made up")
	check(time.Second, true, 2)
	check(leftStands, false, 3)
}
