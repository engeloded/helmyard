package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// How a session had ended before the upgrade is told, so that nobody waits for it in vain.
func TestUpgradeTellsHowSessionsHadEnded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	old, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	do := func(query string, args ...any) {
		t.Helper()
		if _, err := old.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	do(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`)
	for i, script := range migrations[:4] {
		do(script)
		do(`INSERT INTO schema_migrations VALUES(?,'')`, i+1)
	}
	at := func(i int) string { return fmt.Sprintf("2026-01-02T03:04:%02d.000000000Z", i) }
	for i, c := range []struct {
		harness, state string
		events         map[EventKind]any // with the exit code
		rebooted       bool
	}{
		{"claude", "running", nil, false},
		{"claude", "dead", map[EventKind]any{EventLaunchFailed: nil}, false},
		{"claude", "dead", map[EventKind]any{EventAgentExit: 143, EventKilled: nil}, false},
		{"claude", "dead", map[EventKind]any{EventMissing: nil}, true},
		{"claude", "running", map[EventKind]any{EventAgentExit: 1}, false},
		{"claude", "dead", map[EventKind]any{EventAgentExit: 130, EventMissing: nil}, false},
		{"shell", "dead", map[EventKind]any{EventAgentExit: 1, EventMissing: nil}, false},
		{"claude", "dead", map[EventKind]any{EventMissing: nil}, false},
	} {
		id := fmt.Sprint("s", i)
		do(`INSERT INTO sessions(id,agent,harness,permission_mode,cwd,tmux_session,state,created_at,updated_at) VALUES(?,'a',?,'ask','/w','t',?,?,?)`, id, c.harness, c.state, at(i), at(59))
		do(`INSERT INTO runs VALUES(?,?,'launch','[]','',?)`, "r"+id, id, at(i))
		for kind, code := range c.events {
			do(`INSERT INTO lifecycle_events VALUES(?,?,?,?,?,'','',?)`, EventID(id, kind, "r"+id), id, "r"+id, kind, code, at(i))
		}
		if c.rebooted {
			do(`INSERT INTO boot_recoveries VALUES(?,'boot',?,'ask','','listed','',0,?)`, id, "r"+id, at(i))
		}
	}
	must(t, old.Close())
	s, err := Open(path)
	must(t, err)
	defer s.Close()
	want := "crashed:start_failed* stopped:requested* stopped:reboot* crashed:failed* stopped:exited* stopped:exited* crashed:terminal_gone*"
	if got := told(t, s, SignalFilter{}); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	// A later look at the same end tells it no second time.
	must(t, s.RecordEvent(Event{SessionID: "s4", RunID: "rs4", Kind: EventMissing}))
	if got := told(t, s, SignalFilter{}); got != want {
		t.Error("told twice: ", got)
	}
}
