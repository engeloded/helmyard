package store

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// released are the schema steps that a release has. An installed database is never changed by an
// edit of one of them, so an edit is always a mistake: add the next step, and its sum here.
var released = []string{
	"a671274757ce957f", "dea17ff6964f49f3", "485e3e0f9b4b44a4", "1ddb1f98d136dac4",
}

func TestReleasedStepsAreNeverEdited(t *testing.T) {
	for i, want := range released {
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(migrations[i])))[:16]; got != want {
			t.Errorf("step %d was edited: its sum is %s, not %s", i+1, got, want)
		}
	}
}

const oldTime = "2026-01-02T03:04:05.000000000Z"

// oldRows puts a row into every table that the version has.
var oldRows = [][]string{
	{
		`INSERT INTO sessions(rowid,id,agent,harness,permission_mode,cwd,tmux_session,conversation_id,state,created_at,updated_at)
			VALUES(7,'z','a','claude','yolo','/w','t','c-z','running','` + oldTime + `','` + oldTime + `')`,
		`INSERT INTO runs VALUES('r','z','launch','[]','','` + oldTime + `')`,
		`INSERT INTO session_lifecycle_leases(session_id,lease_kind,owner_token,run_id,expires_at,updated_at) VALUES('z','start','o','r','` + oldTime + `','` + oldTime + `')`,
		`INSERT INTO session_terminal_actions VALUES('z','delete','o','` + oldTime + `','` + oldTime + `')`,
		`INSERT INTO lifecycle_events VALUES('e','z','r','agent_exit',1,'','','` + oldTime + `')`,
		`INSERT INTO session_owners VALUES('z','me','` + oldTime + `')`,
		`INSERT INTO host_boot VALUES(1,'boot','` + oldTime + `')`,
		`INSERT INTO boot_recoveries VALUES('z','boot','r','ask','','listed','',0,'` + oldTime + `')`,
		`INSERT INTO bell_events VALUES(5,'{}')`,
		`INSERT INTO logins VALUES('l','hash','` + oldTime + `','` + oldTime + `')`,
		`INSERT INTO push_subscriptions VALUES('p','l','https://push.example','k','a','` + oldTime + `')`,
	},
	{`INSERT INTO session_messages VALUES('m','z','delivered','','` + oldTime + `')`},
	{`INSERT INTO sessions(id,agent,harness,permission_mode,cwd,tmux_session,state,created_at,updated_at) VALUES('sh','shell','shell','','/w','t2','dead','` + oldTime + `','` + oldTime + `')`},
	{`INSERT INTO mail(id,kind,recipient,body,tell,state,created_at,expires_at,updated_at) VALUES('q','message','z','hello',1,'waiting','` + oldTime + `','` + oldTime + `','` + oldTime + `')`},
	{`INSERT INTO signals(session_id,kind,reason,once,created_at) VALUES('z','started','','once','` + oldTime + `')`,
		`INSERT INTO progress(session_id,report,updated_at) VALUES('z','{}','` + oldTime + `')`},
	{`INSERT INTO sessions(rowid,id,agent,harness,permission_mode,cwd,tmux_session,state,created_at,updated_at,own_subagents) VALUES(12,'cx','b','codex','ask','/w','t3','running','` + oldTime + `','` + oldTime + `',1)`},
	{`INSERT INTO sessions(rowid,id,agent,harness,permission_mode,cwd,tmux_session,state,created_at,updated_at) VALUES(13,'pl','a','claude','plan','/w','t4','dead','` + oldTime + `','` + oldTime + `')`},
	{`UPDATE sessions SET effort='high' WHERE id='pl'`},
	{`INSERT INTO servers(key,server_id,name,transport,address,credential,created_at) VALUES('boxbox','id','box','ssh','box','own_key','` + oldTime + `')`},
	{`UPDATE servers SET bell_mark=7 WHERE key='boxbox'`},
	{`UPDATE logins SET name='a browser' WHERE id='l'`},
	{`INSERT INTO preferences VALUES('test-choice','on','` + oldTime + `')`},
	{`INSERT INTO seen_turns VALUES('z','c-z','` + oldTime + `')`},
	{`INSERT INTO editor_folders VALUES('z','/w')`},
	{`INSERT INTO agent_names(session_id, seen) VALUES('z','agent title')`},
	{`INSERT INTO session_pulls(session_id, url) VALUES('z','https://example.test/pull/1')`},
	{`UPDATE seen_turns SET unread=1 WHERE session_id='z'`},
	{`UPDATE sessions SET temporary=1 WHERE id='z'`},
	{`INSERT INTO session_reports VALUES('z','r','m','u','ask','` + oldTime + `')`,
		`INSERT INTO sessions(rowid,id,agent,harness,permission_mode,cwd,tmux_session,state,ticket_key,created_at,updated_at) VALUES(14,'ti','a','claude','ask','/w','t5','dead','AB-1','` + oldTime + `','` + oldTime + `')`},
}

// oldDatabase makes the database as a program of that version left it.
func oldDatabase(t *testing.T, path string, version int) {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	run := func(script string) {
		if _, err := db.Exec(script); err != nil {
			t.Fatalf("%.80s: %v", script, err)
		}
	}
	run(`PRAGMA journal_mode=WAL`)
	run(`PRAGMA foreign_keys=OFF`) // as an upgrade does
	run(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`)
	for i := range version {
		run(migrations[i])
		run(fmt.Sprintf(`INSERT INTO schema_migrations VALUES(%d,'')`, i+1))
		for _, row := range oldRows[i] {
			run(row)
		}
	}
}

func rawOpen(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func strs(t *testing.T, db *sql.DB, query string) (out []string) {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const (
	tableNames = `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name<>'schema_migrations' ORDER BY name`
	// SQLite quotes the name of a table that was renamed.
	schemaText = `SELECT replace(sql,'"','') FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type,name`
)

func counts(t *testing.T, db *sql.DB, tables []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range tables {
		out[table] = strs(t, db, `SELECT COUNT(*) FROM `+table)[0]
	}
	return out
}

// Whatever version a database is of, an upgrade keeps every row, ends at the schema of a new one
// and leaves a copy of what was there.
func TestUpgradeFromEveryVersion(t *testing.T) {
	fresh, _ := newStore(t)
	want := strings.Join(strs(t, fresh.db, schemaText), "\n")
	if len(oldRows) != len(migrations)-1 {
		t.Fatalf("rows for %d old versions, but there are %d", len(oldRows), len(migrations)-1)
	}
	for version := 1; version < len(migrations); version++ {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ledger.db")
			oldDatabase(t, path, version)
			old := rawOpen(t, path)
			tables := strs(t, old, tableNames)
			before := counts(t, old, tables)
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(strs(t, s.db, schemaText), "\n"); got != want {
				t.Errorf("the schema differs from a new one:\n%s\n--- new:\n%s", got, want)
			}
			check := func(where string, db *sql.DB) {
				for table, n := range counts(t, db, tables) {
					if n != before[table] || n == "0" {
						t.Errorf("%s: %s has %s rows, not %s", where, table, n, before[table])
					}
				}
			}
			check("upgraded", s.db)
			if row, err := s.GetSession("z"); err != nil || row.ConversationID != "c-z" {
				t.Errorf("%+v %v", row, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}

			copies := backups(t, path)
			if len(copies) != 1 || !strings.Contains(copies[0], fmt.Sprintf(".backup-v%d-", version)) {
				t.Fatalf("copies: %v", copies)
			}
			if info, err := os.Stat(copies[0]); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%v %v", info.Mode(), err)
			}
			copied := rawOpen(t, copies[0])
			check("the copy", copied)
			if got := strs(t, copied, `SELECT MAX(version) FROM schema_migrations`)[0]; got != fmt.Sprint(version) {
				t.Errorf("the copy is of version %s", got)
			}
			if err := copied.Close(); err != nil {
				t.Fatal(err)
			}

			// Nothing to upgrade, so no other copy.
			if s, err = Open(path); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil || len(backups(t, path)) != 1 {
				t.Errorf("%v %v", backups(t, path), err)
			}
		})
	}
}

func backups(t *testing.T, path string) []string {
	t.Helper()
	found, err := filepath.Glob(path + BackupMark + "*")
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestANewDatabaseHasNoBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if found := backups(t, path); len(found) > 0 {
		t.Errorf("%v", found)
	}
}

// However often an upgrade fails and copies again, the copies of other versions stay.
func TestTheNewestBackupOfEachVersionStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	oldDatabase(t, path, 3)
	names := []string{"v1-20200101T000000.000000000Z", "v2-20200102T000000.000000000Z", "v2-20200103T000000.000000000Z", "v3-20200109T000000.000000000Z.part", "mine"}
	for day := 4; day < 12; day++ {
		names = append(names, fmt.Sprintf("v3-202001%02dT000000.000000000Z", day))
	}
	for _, name := range names {
		if err := os.WriteFile(path+BackupMark+name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s, err := OpenWithClock(path, func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var left []string
	for _, found := range backups(t, path) {
		left = append(left, strings.TrimPrefix(found, path+BackupMark))
	}
	if want := []string{"mine", "v1-20200101T000000.000000000Z", "v2-20200103T000000.000000000Z", "v3-20260102T030405.000000000Z"}; !slices.Equal(left, want) {
		t.Errorf("%v", left)
	}
}

func TestAnOldBackupThatCannotBeRemovedStopsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	oldDatabase(t, path, 1)
	// Folders with something in them, which cannot be removed as files are.
	for _, name := range []string{"v1-20200101T000000.000000000Z", "v1-20200102T000000.000000000Z.part"} {
		if err := os.MkdirAll(filepath.Join(path+BackupMark+name, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
}

func TestWithoutACopyNothingIsUpgraded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	oldDatabase(t, path, 1)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	// Something is in the way of the copy.
	if err := os.Mkdir(path+BackupMark+"v1-20260102T030405.000000000Z"+unfinished, 0o700); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenWithClock(path, func() time.Time { return at }); err == nil {
		s.Close()
		t.Fatal("it was upgraded")
	}
	db := rawOpen(t, path)
	defer db.Close()
	if got := strs(t, db, `SELECT MAX(version) FROM schema_migrations`)[0]; got != "1" {
		t.Errorf("version %s", got)
	}
}
