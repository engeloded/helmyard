package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLaunchThenRunning(t *testing.T) {
	s, _ := newStore(t)
	row, run := launch(t, s, session("a"))
	if row.State != StatePending {
		t.Fatalf("state %s", row.State)
	}
	if busy, err := s.Busy("a"); err != nil || !busy {
		t.Fatalf("a start under way is not busy: %v", err)
	}
	row, err := s.FinishStart("a", run.ID)
	if err != nil || row.State != StateRunning {
		t.Fatalf("%+v %v", row, err)
	}
	if busy, err := s.Busy("a"); err != nil || busy {
		t.Fatalf("still busy: %v", err)
	}
	_, err = s.FinishStart("a", run.ID)
	wantErr(t, err, ErrLeaseLost)
}

func TestFailedStartIsDeadAndCanBeResumed(t *testing.T) {
	s, _ := newStore(t)
	_, run := launch(t, s, session("a"))
	row, err := s.FailStart("a", run.ID)
	if err != nil || row.State != StateDead {
		t.Fatalf("%+v %v", row, err)
	}
	events, err := s.ListEvents("a")
	if err != nil || len(events) != 1 || events[0].Kind != EventLaunchFailed {
		t.Fatalf("%+v %v", events, err)
	}
	if _, err := s.BeginResume(StateDead, resumeRun("a", "r2")); err != nil {
		t.Fatal(err)
	}
}

func TestResumeIsClaimedOnce(t *testing.T) {
	s, _ := newStore(t)
	dead(t, s, session("a"))
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			_, err := s.BeginResume(StateDead, resumeRun("a", "r"+string(rune('a'+i))))
			results <- err
		})
	}
	wg.Wait()
	close(results)
	won := 0
	for err := range results {
		if err == nil {
			won++
			continue
		}
		wantErr(t, err, ErrStateChanged)
	}
	if runs, err := s.ListRuns("a"); err != nil || won != 1 || len(runs) != 2 {
		t.Fatalf("%d winners, %d runs, %v", won, len(runs), err)
	}
}

func TestOneConversationHasOneLiveSession(t *testing.T) {
	s, _ := newStore(t)
	a := session("a")
	a.ConversationID = "conv"
	dead(t, s, a)
	b := session("b")
	b.ConversationID = "conv"
	launch(t, s, b)
	_, err := s.BeginResume(StateDead, resumeRun("a", "r2"))
	wantErr(t, err, ErrConversationClaimed)
	c := session("c")
	c.ConversationID = "conv"
	_, err = s.CreateLaunch(c, Run{ID: "c1", SessionID: "c", Kind: RunLaunch}, nil)
	wantErr(t, err, ErrConversationClaimed)
	if row, err := s.FindByConversation("conv"); err != nil || row.ID != "b" {
		t.Fatalf("found %q, %v", row.ID, err)
	}
}

func TestMissingIsOnlyForTheRunThatWasProbed(t *testing.T) {
	s, _ := newStore(t)
	_, run := running(t, s, session("a"))
	_, err := s.MarkMissing("a", "older", StateRunning)
	wantErr(t, err, ErrStateChanged)
	_, err = s.MarkMissing("a", run.ID, StatePending)
	wantErr(t, err, ErrStateChanged)
	if row, err := s.MarkMissing("a", run.ID, StateRunning); err != nil || row.State != StateDead {
		t.Fatalf("%+v %v", row, err)
	}
}

func TestAStartUnderWayIsNotMissingUntilItsLeaseEnds(t *testing.T) {
	s, clock := newStore(t)
	_, run := launch(t, s, session("a"))
	_, err := s.MarkMissing("a", run.ID, StatePending)
	wantErr(t, err, ErrBusy)
	clock.advance(LeaseDuration / 2)
	if err := s.RenewStart("a", run.ID); err != nil {
		t.Fatal(err)
	}
	clock.advance(LeaseDuration * 3 / 4)
	_, err = s.MarkMissing("a", run.ID, StatePending)
	wantErr(t, err, ErrBusy)
	clock.advance(LeaseDuration)
	if _, err := s.MarkMissing("a", run.ID, StatePending); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.RenewStart("a", run.ID), ErrLeaseLost)
}

func TestAdoptStart(t *testing.T) {
	s, clock := newStore(t)
	_, run := launch(t, s, session("a"))
	clock.advance(2 * LeaseDuration)
	_, err := s.AdoptStart("a", "other")
	wantErr(t, err, ErrStateChanged)
	if row, err := s.AdoptStart("a", run.ID); err != nil || row.State != StateRunning {
		t.Fatalf("%+v %v", row, err)
	}
}

func TestKillTakesOverAStart(t *testing.T) {
	s, _ := newStore(t)
	_, run := launch(t, s, session("a"))
	kill, err := s.AcceptKill(KillRequest{SessionID: "a", RequestID: "q", Owner: "k"})
	if err != nil || kill.Status != KillOwned || kill.RunID != run.ID || kill.Session.State != StateStopping {
		t.Fatalf("%+v %v", kill, err)
	}
	_, err = s.FinishStart("a", run.ID)
	wantErr(t, err, ErrLeaseLost)
	_, err = s.FailStart("a", run.ID)
	wantErr(t, err, ErrLeaseLost)
}

func TestKillSurvivesItsOwner(t *testing.T) {
	s, clock := newStore(t)
	running(t, s, session("a"))
	if _, err := s.AcceptKill(KillRequest{SessionID: "a", RequestID: "q", Owner: "k1"}); err != nil {
		t.Fatal(err)
	}
	other := KillRequest{SessionID: "a", RequestID: "q2", Owner: "k2"}
	if kill, err := s.AcceptKill(other); err != nil || kill.Status != KillHeld || kill.RequestID != "q" {
		t.Fatalf("%+v %v", kill, err)
	}
	clock.advance(2 * LeaseDuration)
	// The promise outlives the lease: nothing but a kill may touch the session.
	_, err := s.BeginResume(StateRunning, resumeRun("a", "r2"))
	wantErr(t, err, ErrStateChanged)
	if pending, err := s.ListPendingKills(); err != nil || len(pending) != 1 || pending[0].RequestID != "q" {
		t.Fatalf("%+v %v", pending, err)
	}
	if kill, err := s.AcceptKill(other); err != nil || kill.Status != KillOwned || kill.RequestID != "q" {
		t.Fatalf("%+v %v", kill, err)
	}
	_, err = s.CompleteKill("a", "k1")
	wantErr(t, err, ErrLeaseLost)
	if row, err := s.CompleteKill("a", "k2"); err != nil || row.State != StateDead {
		t.Fatalf("%+v %v", row, err)
	}
}

func TestPostponedKillIsFreeAtOnce(t *testing.T) {
	s, _ := newStore(t)
	running(t, s, session("a"))
	if _, err := s.AcceptKill(KillRequest{SessionID: "a", RequestID: "q", Owner: "k1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PostponeKill("a", "k1", "no answer"); err != nil {
		t.Fatal(err)
	}
	pending, err := s.ListPendingKills()
	if err != nil || len(pending) != 1 || pending[0].Attempts != 1 || pending[0].Reason != "no answer" {
		t.Fatalf("%+v %v", pending, err)
	}
}

func TestRepeatedKillRequestSparesALaterRun(t *testing.T) {
	s, _ := newStore(t)
	_, run := running(t, s, session("a"))
	req := KillRequest{SessionID: "a", RequestID: "q", Owner: "k"}
	if _, err := s.AcceptKill(req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteKill("a", "k"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginResume(StateDead, resumeRun("a", "r2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishStart("a", "r2"); err != nil {
		t.Fatal(err)
	}
	if kill, err := s.AcceptKill(req); err != nil || kill.Status != KillSettled {
		t.Fatalf("%+v %v", kill, err)
	}
	_, err := s.AcceptKill(KillRequest{SessionID: "a", RequestID: "q9", Owner: "k", RunID: run.ID})
	wantErr(t, err, ErrRunChanged)
}

func TestDelete(t *testing.T) {
	s, clock := newStore(t)
	_, run := running(t, s, session("a"))
	wantErr(t, s.BeginDelete("a", "d"), ErrStateChanged)
	if _, err := s.MarkMissing("a", run.ID, StateRunning); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginDelete("a", "d"); err != nil {
		t.Fatal(err)
	}
	_, err := s.BeginResume(StateDead, resumeRun("a", "r2"))
	wantErr(t, err, ErrBusy)
	wantErr(t, s.BeginDelete("a", "d2"), ErrBusy)
	wantErr(t, s.FinishDelete("a", "d2"), ErrLeaseLost)
	clock.advance(2 * LeaseDuration) // its owner died
	if err := s.BeginDelete("a", "d2"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishDelete("a", "d2"); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetSession("a")
	wantErr(t, err, ErrNotFound)
	for _, table := range []string{"runs", "lifecycle_events", "session_terminal_actions"} {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s keeps %d rows, %v", table, n, err)
		}
	}
}

func TestAbortedDeleteCanBeResumed(t *testing.T) {
	s, _ := newStore(t)
	dead(t, s, session("a"))
	if err := s.BeginDelete("a", "d"); err != nil {
		t.Fatal(err)
	}
	if err := s.AbortDelete("a", "d"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginResume(StateDead, resumeRun("a", "r2")); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureConversation(t *testing.T) {
	s, _ := newStore(t)
	in := session("a")
	in.Harness = HarnessCodex
	_, run := running(t, s, in)
	other := session("b")
	other.ConversationID = "taken"
	dead(t, s, other)
	_, err := s.CaptureConversation("a", run.ID, "taken")
	wantErr(t, err, ErrConversationClaimed)
	_, err = s.CaptureConversation("a", "older", "mine")
	wantErr(t, err, ErrStateChanged)
	if row, err := s.CaptureConversation("a", run.ID, "mine"); err != nil || row.ConversationID != "mine" {
		t.Fatalf("%+v %v", row, err)
	}
	if got, err := s.GetRun(run.ID); err != nil || got.ConversationID != "mine" {
		t.Fatalf("%+v %v", got, err)
	}
	_, err = s.CaptureConversation("a", run.ID, "second")
	wantErr(t, err, ErrStateChanged)
}

func TestFollowConversation(t *testing.T) {
	for name, tc := range map[string]struct {
		from, runID string
		held        bool
		want        bool
	}{
		"its own":              {from: "old", runID: "a-run1", want: true},
		"from another one":     {from: "older", runID: "a-run1"},
		"as an earlier run":    {from: "old", runID: "r0"},
		"to one held by other": {from: "old", runID: "a-run1", held: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newStore(t)
			in := session("a")
			in.ConversationID = "old"
			running(t, s, in)
			if tc.held {
				b := session("b")
				b.ConversationID = "new"
				running(t, s, b)
			}
			if got, err := s.FollowConversation("a", tc.runID, tc.from, "new"); err != nil || got != tc.want {
				t.Fatalf("followed %v, %v", got, err)
			}
		})
	}
}

func TestEventsAreRecordedOnce(t *testing.T) {
	s, _ := newStore(t)
	_, run := running(t, s, session("a"))
	code := 143
	for range 2 {
		if err := s.RecordEvent(Event{SessionID: "a", RunID: run.ID, Kind: EventAgentExit, ExitCode: &code, Signal: "SIGTERM"}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.ListEvents("a")
	if err != nil || len(events) != 1 || *events[0].ExitCode != 143 || events[0].Signal != "SIGTERM" {
		t.Fatalf("%+v %v", events, err)
	}
}

func TestLatestRunIgnoresTheClock(t *testing.T) {
	s, clock := newStore(t)
	dead(t, s, session("a"))
	clock.advance(-time.Hour)
	if _, err := s.BeginResume(StateDead, resumeRun("a", "r2")); err != nil {
		t.Fatal(err)
	}
	if run, err := s.LatestRun("a"); err != nil || run.ID != "r2" {
		t.Fatalf("%+v %v", run, err)
	}
}

// Only one process has the ledger, so what a lease found at the start belonged to is gone.
func TestOpenEndsTheLeasesOfAnEarlierProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	launch(t, s, session("starting"))
	running(t, s, session("stopping"))
	if _, err := s.AcceptKill(KillRequest{SessionID: "stopping", RequestID: "q", Owner: "old"}); err != nil {
		t.Fatal(err)
	}
	if busy, err := s.Busy("starting"); err != nil || !busy {
		t.Fatalf("%v %v", busy, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if busy, err := s.Busy("starting"); err != nil || busy {
		t.Fatalf("%v %v", busy, err)
	}
	kill, err := s.AcceptKill(KillRequest{SessionID: "stopping", RequestID: "r", Owner: "new"})
	if err != nil || kill.Status != KillOwned {
		t.Fatalf("%+v %v", kill, err)
	}
}
