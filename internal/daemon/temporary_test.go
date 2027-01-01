package daemon

import (
	"slices"
	"testing"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/watcher"
)

func TestWhichTemporarySessionsLookDone(t *testing.T) {
	finished := func(id string) watcher.Ask { return watcher.Ask{SessionID: id, Asks: marker.Message} }
	session := store.Session{ID: "a", Harness: store.HarnessClaude, State: store.StateRunning, Temporary: true}
	child := store.Session{ID: "b", Harness: store.HarnessCodex, State: store.StateRunning, ParentSessionID: "a"}
	normal, shell := session, child
	normal.Temporary = false
	shell.Harness = store.HarnessShell
	for name, tc := range map[string]struct {
		rows []store.Session
		snap watcher.Snapshot
		want bool
	}{
		"its turn finished":    {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, true},
		"it is a normal one":   {[]store.Session{normal}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, false},
		"it works":             {[]store.Session{session}, watcher.Snapshot{}, false},
		"it asks as well":      {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a"), {SessionID: "a", Asks: marker.Question}}}, false},
		"a limit stopped it":   {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Paused: map[string]harness.Limit{"a": {}}}, false},
		"its background works": {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Background: map[string]bool{"a": true}}, false},
		"its agent has ended":  {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Ended: map[string]bool{"a": true}}, false},
		"its helper works":     {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, false},
		"its helper is done":   {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a"), finished("b")}}, true},
		"its helper has ended": {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Ended: map[string]bool{"b": true}}, true},
		"it has a shell":       {[]store.Session{session, shell}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := slices.Contains(temporaryDone(tc.rows, tc.snap), "a"); got != tc.want {
				t.Errorf("done %v, want %v", got, tc.want)
			}
		})
	}
}
