package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

// A database of the version before shells keeps every row, their order and what refers to them.
func TestUpgradeKeepsWhatIsThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	old, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-01-02T03:04:05.000000000Z"
	insert := `INSERT INTO sessions(rowid,id,agent,harness,permission_mode,cwd,tmux_session,conversation_id,state,label,group_name,recovery,created_at,updated_at)
		VALUES(?,?,'a','claude','yolo','/w','t','c-'||?2,'running','name','g','ask','` + at + `','` + at + `')`
	for _, step := range [][]any{
		{`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`},
		{schemaV1}, {schemaV2}, {`INSERT INTO schema_migrations VALUES(1,''),(2,'')`},
		{insert, 7, "z"}, {insert, 9, "b"},
		{`INSERT INTO runs VALUES('r','z','launch','[]','','` + at + `')`},
		{`INSERT INTO lifecycle_events VALUES('e','z','r','agent_exit',1,'','','` + at + `')`},
		{`INSERT INTO session_owners VALUES('b','z','` + at + `')`},
		{`INSERT INTO boot_recoveries VALUES('b','boot','r','ask','','listed','',0,'` + at + `')`},
		{`INSERT INTO session_messages VALUES('m','z','delivered','','` + at + `')`},
	} {
		if _, err := old.Exec(step[0].(string), step[1:]...); err != nil {
			t.Fatalf("%v: %v", step, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	for range 2 { // the second time there is nothing to do
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.ListSessions(Filter{}, 0, 0)
		if err != nil || len(rows) != 2 || rows[0].ID != "b" || rows[1].ID != "z" {
			t.Fatalf("%+v %v", rows, err)
		}
		z := rows[1]
		if z.ConversationID != "c-z" || z.PermissionMode != PermissionYolo || z.Label != "name" || z.GroupName != "g" || z.Recovery != RecoveryAsk || z.TicketKey != "" {
			t.Errorf("%+v", z)
		}
		for table, want := range map[string]int{"runs": 1, "lifecycle_events": 1, "session_owners": 1, "boot_recoveries": 1, "session_messages": 1} {
			if n := count(t, s, table); n != want {
				t.Errorf("%s: %d rows", table, n)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var indexes int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND tbl_name='sessions' AND name LIKE 'idx_%'`).Scan(&indexes); err != nil || indexes != 4 {
		t.Errorf("%d indexes, %v", indexes, err)
	}
	// References are enforced again, and follow the new table.
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE id='z'`); err != nil || count(t, s, "runs")+count(t, s, "session_messages") != 0 {
		t.Errorf("a deleted session left something: %v", err)
	}
	if count(t, s, "signals")+count(t, s, "progress") != 0 {
		t.Error("something is told of a session that was deleted")
	}
	shell := Session{ID: "s", Agent: "shell", Harness: HarnessShell, Cwd: "/w", TmuxSession: "t-s"}
	launch(t, s, shell)
	agent := session("bad")
	agent.PermissionMode = ""
	if _, err := s.CreateLaunch(agent, Run{ID: "x", SessionID: "bad", Kind: RunLaunch}, nil); err == nil {
		t.Error("an agent without a permission mode")
	}
}

func count(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The status of a shell is that of its last command. Only one whose terminal vanished crashed.
func TestAShellThatWasLeftDidNotCrash(t *testing.T) {
	s, _ := newStore(t)
	code := 1
	for _, id := range []string{"left", "vanished"} {
		row, run := running(t, s, Session{ID: id, Agent: "shell", Harness: HarnessShell, Cwd: "/w", TmuxSession: id})
		if id == "left" {
			if err := s.RecordEvent(Event{SessionID: id, RunID: run.ID, Kind: EventAgentExit, ExitCode: &code}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.MarkMissing(id, run.ID, row.State); err != nil {
			t.Fatal(err)
		}
	}
	crashed, err := s.CrashedSessions(context.Background())
	if err != nil || len(crashed) != 1 || crashed[0].ID != "vanished" {
		t.Errorf("%+v %v", crashed, err)
	}
}

func TestSessionsOfBeforeHaveNoEffort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	oldDatabase(t, path, 7)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if z, err := s.GetSession("z"); err != nil || z.Effort != "" {
		t.Errorf("%+v %v", z, err)
	}
	if z, err := s.SetSettings("z", Settings{Model: "m", Effort: "high", PermissionMode: PermissionAsk}); err != nil || z.Model != "m" || z.Effort != "high" {
		t.Errorf("%+v %v", z, err)
	}
	one := session("new")
	one.Effort = "max"
	launch(t, s, one)
	if got, err := s.GetSession("new"); err != nil || got.Effort != "max" {
		t.Errorf("%+v %v", got, err)
	}
}

// The step that admits plan and auto keeps the sessions, their order, what they have and what
// refers to them, from the versions with and without own_subagents.
func TestUpgradeToMorePermissionModes(t *testing.T) {
	for _, version := range []int{5, 6} {
		path := filepath.Join(t.TempDir(), "ledger.db")
		oldDatabase(t, path, version)
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		all := strs(t, s.db, `SELECT rowid||' '||id||' '||permission_mode||' '||own_subagents FROM sessions ORDER BY rowid`)
		want := []string{"7 z yolo 0", "8 sh  0"}
		if version == 6 {
			want = append(want, "12 cx ask 1")
		}
		if !slices.Equal(all, want) {
			t.Errorf("from %d: %q", version, all)
		}
		if n := count(t, s, "runs") + count(t, s, "signals") + count(t, s, "progress"); n < 3 {
			t.Errorf("from %d: %d rows refer to a session", version, n)
		}
		for _, mode := range []PermissionMode{PermissionPlan, PermissionAuto} {
			one := session("new-" + string(mode))
			one.PermissionMode = mode
			launch(t, s, one)
			if got, err := s.GetSession(one.ID); err != nil || got.PermissionMode != mode {
				t.Errorf("%s: %+v, %v", mode, got, err)
			}
		}
		if _, err := s.db.Exec(`UPDATE sessions SET permission_mode='other' WHERE id='z'`); err == nil {
			t.Error("a mode that nobody knows")
		}
		if _, err := s.db.Exec(`DELETE FROM sessions WHERE id='z'`); err != nil || count(t, s, "runs") != 2 || count(t, s, "progress") != 0 {
			t.Errorf("a deleted session left something: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
