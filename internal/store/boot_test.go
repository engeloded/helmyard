package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func closedIDs(t *testing.T, s *Store, bootedAt time.Time) []string {
	t.Helper()
	rows, err := s.ClosedByReboot(context.Background(), bootedAt)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}

func TestClosedByReboot(t *testing.T) {
	s, clock := newStore(t)
	exit := func(id, runID string) {
		t.Helper()
		code := 1
		if err := s.RecordEvent(Event{SessionID: id, RunID: runID, Kind: EventAgentExit, ExitCode: &code}); err != nil {
			t.Fatal(err)
		}
	}
	missing := func(id, runID string, from State) {
		t.Helper()
		if _, err := s.MarkMissing(id, runID, from); err != nil {
			t.Fatal(err)
		}
	}
	kill := func(id string) {
		t.Helper()
		if _, err := s.AcceptKill(KillRequest{SessionID: id, RequestID: "r-" + id, Owner: "o"}); err != nil {
			t.Fatal(err)
		}
	}
	running(t, s, session("open"))
	_, swept := running(t, s, session("swept")) // found gone by a reconcile after the boot
	_, starting := launch(t, s, session("starting"))
	launch(t, s, session("pending"))
	_, down := running(t, s, session("down")) // its agent ended with the host
	_, crashed := running(t, s, session("crashed"))
	exit("crashed", crashed.ID)
	dead(t, s, session("gone"))
	running(t, s, session("stopping"))
	kill("stopping")
	running(t, s, session("stopped"))
	kill("stopped")
	if _, err := s.CompleteKill("stopped", "o"); err != nil {
		t.Fatal(err)
	}
	clock.advance(2 * LeaseDuration)
	bootedAt := clock.now()
	clock.advance(time.Second)
	missing("swept", swept.ID, StateRunning)
	missing("starting", starting.ID, StatePending)
	exit("down", down.ID)
	missing("down", down.ID, StateRunning)
	missing("crashed", crashed.ID, StateRunning)
	dead(t, s, session("new")) // began and ended in this boot
	if got, want := closedIDs(t, s, bootedAt), []string{"open", "swept", "starting", "pending", "down"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// What waits from this boot is still owed after the next.
	if err := s.RecordBoot(context.Background(), "b", []BootRecovery{
		{SessionID: "swept", RunID: swept.ID, Setting: RecoveryResume, State: RecoveryWaiting},
		{SessionID: "starting", RunID: starting.ID, Setting: RecoveryAsk, State: RecoveryListed},
	}); err != nil {
		t.Fatal(err)
	}
	clock.advance(time.Hour)
	if got, want := closedIDs(t, s, clock.now()), []string{"open", "swept", "pending"}; !slices.Equal(got, want) {
		t.Fatalf("the next boot: got %v, want %v", got, want)
	}
	rows, err := s.CrashedSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if want := []string{"down", "crashed", "gone", "new"}; !slices.Equal(ids, want) {
		t.Fatalf("crashed: %v, want %v", ids, want)
	}
}

func TestBootRecoveryRows(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	_, run := dead(t, s, session("a"))
	if err := s.RecordBoot(ctx, "", nil); err == nil {
		t.Fatal("recorded a boot without an id")
	}
	if err := s.RecordBoot(ctx, "b", []BootRecovery{{SessionID: "a", RunID: run.ID, Setting: RecoveryResume, State: RecoveryWaiting}}); err != nil {
		t.Fatal(err)
	}
	if last, err := s.LastBoot(ctx); err != nil || last != "b" {
		t.Fatalf("%q %v", last, err)
	}
	if err := s.NoteRecoveryFailure("a", "", "no network"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BeginRecoveryAttempt("a"); err != nil || got.Attempts != 1 || got.Reason != "no network" || got.RunID != run.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.EndRecovery("a", RecoveryListed, "", "gave up"); err != nil {
		t.Fatal(err)
	}
	if err := s.EndRecovery("a", RecoveryBack, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginRecoveryAttempt("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a settled one is tried again: %v", err)
	}
	unopened := func(want int) {
		t.Helper()
		if got, err := s.UnopenedRecoveries(ctx); err != nil || len(got) != want || want == 1 && got[0].Reason != "gave up" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	unopened(1)
	for i, end := range []func(string, string) (Session, error){s.FailStart, s.FinishStart} {
		runID := []string{"failed", "opened"}[i]
		if _, err := s.BeginResume(StateDead, resumeRun("a", runID)); err != nil {
			t.Fatal(err)
		}
		if _, err := end("a", runID); err != nil {
			t.Fatal(err)
		}
		unopened(1 - i)
	}
}

// Stopping a session that is dead already means: do not offer or reopen it.
func TestStoppingADeadSessionDismissesIt(t *testing.T) {
	s, clock := newStore(t)
	ctx := context.Background()
	closed := map[string]RecoveryState{"waiting": RecoveryWaiting, "listed": RecoveryListed, "retried": RecoveryWaiting}
	var items []BootRecovery
	for id, state := range closed {
		_, run := dead(t, s, session(id))
		items = append(items, BootRecovery{SessionID: id, RunID: run.ID, Setting: RecoveryResume, State: state})
	}
	if err := s.RecordBoot(ctx, "b", items); err != nil {
		t.Fatal(err)
	}
	// Its last attempt failed, so its latest run is not the one that recovery saved.
	if _, err := s.BeginResume(StateDead, resumeRun("retried", "failed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FailStart("retried", "failed"); err != nil {
		t.Fatal(err)
	}
	dead(t, s, session("crashed"))
	for _, id := range []string{"waiting", "listed", "retried", "crashed"} {
		for range 2 {
			kill, err := s.AcceptKill(KillRequest{SessionID: id, RequestID: "r-" + id, Owner: "o"})
			if err != nil || kill.Status != KillSettled || kill.Session.State != StateDead {
				t.Fatalf("%+v %v", kill, err)
			}
		}
		if _, err := s.BeginRecoveryAttempt(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s is still reopened: %v", id, err)
		}
	}
	if got, err := s.UnopenedRecoveries(ctx); err != nil || len(got) != 0 {
		t.Errorf("still listed: %+v %v", got, err)
	}
	if got, err := s.CrashedSessions(ctx); err != nil || len(got) != 0 {
		t.Errorf("still listed as crashed: %+v %v", got, err)
	}
	clock.advance(time.Hour)
	if got := closedIDs(t, s, clock.now()); len(got) != 0 {
		t.Errorf("reopened after the next reboot: %v", got)
	}
	// Repeating the request does not stop a later run.
	if _, err := s.BeginResume(StateDead, resumeRun("waiting", "again")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishStart("waiting", "again"); err != nil {
		t.Fatal(err)
	}
	if kill, err := s.AcceptKill(KillRequest{SessionID: "waiting", RequestID: "r-waiting", Owner: "o"}); err != nil || kill.Session.State != StateRunning {
		t.Fatalf("%+v %v", kill, err)
	}
}
