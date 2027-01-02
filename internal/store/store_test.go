package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// testClock is a clock the test moves by hand.
type testClock struct{ at time.Time }

func (c *testClock) now() time.Time          { return c.at }
func (c *testClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func newStore(t *testing.T) (*Store, *testClock) {
	t.Helper()
	clock := &testClock{at: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	s, err := OpenWithClock(filepath.Join(t.TempDir(), "ledger.db"), clock.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, clock
}

func session(id string) Session {
	return Session{ID: id, Agent: "claude-work", Harness: HarnessClaude, PermissionMode: PermissionAsk, Cwd: "/work", TmuxSession: "t-" + id}
}

func launch(t *testing.T, s *Store, in Session) (Session, Run) {
	t.Helper()
	run := Run{ID: in.ID + "-run1", SessionID: in.ID, Kind: RunLaunch, Argv: []string{"claude"}, ConversationID: in.ConversationID}
	row, err := s.CreateLaunch(in, run, nil)
	if err != nil {
		t.Fatal(err)
	}
	return row, run
}

func running(t *testing.T, s *Store, in Session) (Session, Run) {
	t.Helper()
	_, run := launch(t, s, in)
	row, err := s.FinishStart(in.ID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return row, run
}

func dead(t *testing.T, s *Store, in Session) (Session, Run) {
	t.Helper()
	_, run := running(t, s, in)
	row, err := s.MarkMissing(in.ID, run.ID, StateRunning)
	if err != nil {
		t.Fatal(err)
	}
	return row, run
}

func resumeRun(id, runID string) Run {
	return Run{ID: runID, SessionID: id, Kind: RunResume, Argv: []string{"claude", "--resume"}}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error %v, want %v", err, want)
	}
}

func TestOpenIsExclusiveAndPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "ledger.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Open(path)
	wantErr(t, err, ErrInUse)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("database mode %v, %v", info.Mode(), err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	second.Close()
}

// A child between fork and exec has a copy of every descriptor. It must not keep the ledger locked.
func TestCloseUnlocksForACopiedDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := syscall.Dup(int(first.lock.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(copied)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Error(err)
	}
}

func TestOpenRefusesANewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO schema_migrations VALUES(999,'')`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(path); err == nil {
		t.Fatal("opened a database from a newer program")
	}
}

func TestSessionFieldsRoundTrip(t *testing.T) {
	s, _ := newStore(t)
	launch(t, s, session("parent"))
	in := session("a")
	in.Model, in.Label, in.TicketKey, in.GroupName, in.ParentSessionID = "opus", "My work", "ABC-1", "group", "parent"
	in.Action, in.Recovery, in.ConversationID, in.PermissionMode = "build", RecoveryContinue, "conv", PermissionYolo
	in.ConfigDir = "/other/claude"
	launch(t, s, in)
	got, err := s.GetSession("a")
	if err != nil {
		t.Fatal(err)
	}
	in.State, in.CreatedAt, in.UpdatedAt = StatePending, got.CreatedAt, got.UpdatedAt
	if got != in {
		t.Fatalf("got  %+v\nwant %+v", got, in)
	}
	var nulls int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id='parent' AND ticket_key IS NULL AND group_name IS NULL
		AND parent_session_id IS NULL AND recovery IS NULL AND action IS NULL`).Scan(&nulls); err != nil || nulls != 1 {
		t.Fatalf("unset fields are not NULL: %d, %v", nulls, err)
	}
}

func TestFirstOwnerStands(t *testing.T) {
	s, _ := newStore(t)
	for _, id := range []string{"a", "b", "c"} {
		launch(t, s, session(id))
	}
	for _, owner := range []string{"b", "c"} {
		if err := s.SetSessionOwner("a", owner); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.SessionOwner(context.Background(), "a")
	row, getErr := s.GetSession("a")
	if err != nil || getErr != nil || owner != "b" || row.ParentSessionID != "b" {
		t.Fatalf("owner %q, parent %q, %v %v", owner, row.ParentSessionID, err, getErr)
	}
	wantErr(t, s.SetSessionOwner("a", "missing"), ErrNotFound)
	if err := s.SetSessionOwner("a", "a"); err == nil {
		t.Fatal("a session became its own owner")
	}
}

func TestListAndCount(t *testing.T) {
	s, _ := newStore(t)
	a := session("a")
	a.TicketKey = "ABC-1"
	b := session("b")
	b.Label = "100% done"
	running(t, s, a)
	launch(t, s, b)
	for name, tc := range map[string]struct {
		filter Filter
		want   int
	}{
		"all":       {want: 2},
		"state":     {filter: Filter{States: []State{StateRunning, StateDead}}, want: 1},
		"ticket":    {filter: Filter{TicketKey: "ABC-1"}, want: 1},
		"search":    {filter: Filter{Search: "0% d"}, want: 1},
		"no wild":   {filter: Filter{Search: "%"}, want: 1},
		"no match":  {filter: Filter{Search: "zzz"}},
		"by folder": {filter: Filter{Search: "/wor"}, want: 2},
	} {
		n, err := s.CountSessions(tc.filter)
		rows, listErr := s.ListSessions(tc.filter, 0, 0)
		if err != nil || listErr != nil || n != tc.want || len(rows) != tc.want {
			t.Errorf("%s: count %d, rows %d, want %d (%v %v)", name, n, len(rows), tc.want, err, listErr)
		}
	}
	rows, err := s.ListSessions(Filter{}, 1, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != "a" {
		t.Fatalf("second page %+v, %v", rows, err)
	}
}

func TestSetters(t *testing.T) {
	s, _ := newStore(t)
	launch(t, s, session("a"))
	if row, err := s.Rename("a", "x", nil); err != nil || row.Label != "x" {
		t.Fatalf("%+v %v", row, err)
	}
	if row, err := s.SetGroup("a", "g"); err != nil || row.GroupName != "g" {
		t.Fatalf("%+v %v", row, err)
	}
	if row, err := s.SetRecovery("a", RecoveryOff); err != nil || row.Recovery != RecoveryOff {
		t.Fatalf("%+v %v", row, err)
	}
	if _, err := s.SetRecovery("a", "sometimes"); err == nil {
		t.Fatal("accepted an unknown recovery setting")
	}
	for _, on := range []bool{true, false} {
		if row, err := s.SetTemporary("a", on); err != nil || row.Temporary != on {
			t.Fatalf("temporary %v: %+v %v", on, row, err)
		}
	}
	_, err := s.SetTemporary("missing", true)
	wantErr(t, err, ErrNotFound)
	_, err = s.Rename("missing", "x", nil)
	wantErr(t, err, ErrNotFound)
}

func TestBellKeepsItsLastID(t *testing.T) {
	s, _ := newStore(t)
	for id := uint64(1); id <= 3; id++ {
		if err := s.AddBell(id, []byte{byte(id)}, 2); err != nil {
			t.Fatal(err)
		}
	}
	ids, bodies, err := s.LoadBell(10)
	if err != nil || len(ids) != 2 || ids[0] != 2 || bodies[1][0] != 3 {
		t.Fatalf("%v %v %v", ids, bodies, err)
	}
	if err := s.DeleteBell(2); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearBell(); err != nil {
		t.Fatal(err)
	}
	if last, err := s.LastBellID(); err != nil || last != 3 {
		t.Fatalf("last id %d, %v", last, err)
	}
}

func TestOldLinksGetTheirProjectOnce(t *testing.T) {
	s, _ := newStore(t)
	for id, key := range map[string]string{"old": "AB-1", "none": NoTicket, "free": ""} {
		if err := s.write(func(tx *sql.Tx, now string) error {
			return insertSession(tx, Session{ID: id, Agent: "a", Harness: HarnessClaude, PermissionMode: PermissionAsk, Cwd: "/w", TmuxSession: id, State: StateDead, TicketKey: key}, now)
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{"", "shop", "other"} {
		if err := s.AdoptTickets(func(Session) string { return project }); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"old": "shop", "none": "", "free": ""} {
		if row, err := s.GetSession(id); err != nil || row.TicketProject != want {
			t.Errorf("%s: %+v %v", id, row, err)
		}
	}
}

func TestAWriteIsToldOnce(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	told := func() bool {
		select {
		case <-s.Changed():
			return true
		default:
			return false
		}
	}
	told() // opening it wrote
	for _, value := range []string{"one", "two"} {
		if err := s.SetPreference("x", value); err != nil {
			t.Fatal(err)
		}
	}
	if !told() || told() {
		t.Error("two writes are one change, until that is read")
	}
	if _, err := s.Preferences("x"); err != nil || told() {
		t.Errorf("a read is no change: %v", err)
	}
	if err := s.write(func(*sql.Tx, string) error { return errors.New("no") }); err == nil || told() {
		t.Error("a write that failed is no change")
	}
}
