package store

import (
	"context"
	"testing"
	"time"
)

func TestHowRunsEnded(t *testing.T) {
	s, clock := newStore(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.RecordBoot(context.Background(), "boot", nil))
	clock.advance(time.Hour)
	exit := func(id string, code int) {
		t.Helper()
		check(s.RecordEvent(Event{SessionID: id, RunID: id + "-run1", Kind: EventAgentExit, ExitCode: &code}))
	}
	stop := func(id string) {
		t.Helper()
		_, err := s.AcceptKill(KillRequest{SessionID: id, RequestID: "k-" + id, Owner: "o"})
		check(err)
		_, err = s.CompleteKill(id, "o")
		check(err)
	}
	shell := session("shell")
	shell.Harness, shell.PermissionMode = HarnessShell, ""
	for _, in := range []Session{session("runs"), session("left"), session("crashed"), session("interrupted"), session("stopped"), session("ended before"), shell} {
		running(t, s, in)
	}
	dead(t, s, session("lost"))
	_, run := launch(t, s, session("failed"))
	_, err := s.FailStart("failed", run.ID)
	check(err)
	exit("left", 0)
	exit("crashed", 1)
	exit("interrupted", 130)
	exit("shell", 1)
	exit("stopped", 143)
	exit("ended before", 2)
	clock.advance(time.Second)
	stop("stopped")
	clock.advance(time.Hour)
	stop("ended before")
	check(s.RecordBoot(context.Background(), "next boot", nil))
	dead(t, s, session("rebooted"))

	want := map[string]Outcome{"runs": "", "left": OutcomeFinished, "crashed": OutcomeCrashed, "interrupted": OutcomeFinished, "stopped": OutcomeStopped,
		"ended before": OutcomeCrashed, "shell": OutcomeFinished, "lost": OutcomeLost, "failed": OutcomeNotStarted, "rebooted": OutcomeRebooted}
	runs, err := s.RecentRuns(50)
	check(err)
	if len(runs) != len(want) || runs[0].SessionID != "rebooted" {
		t.Errorf("%d runs, first %+v", len(runs), runs[0])
	}
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.SessionID)
		got := Outcome("")
		if r.End != nil {
			got = r.End.Outcome
		}
		if got != want[r.SessionID] {
			t.Errorf("%s: %q, not %q", r.SessionID, got, want[r.SessionID])
		}
	}
	// Those that ended last are there however long ago they started.
	runs, err = s.RecentRuns(1)
	check(err)
	if len(runs) != 1 || runs[0].SessionID != "rebooted" {
		t.Errorf("the last one: %+v", runs)
	}

	_, err = s.BeginResume(StateDead, resumeRun("lost", "lost-run2"))
	check(err)
	last, err := s.LastRuns(ids)
	check(err)
	if len(last) != len(want) || last["lost"].ID != "lost-run2" || last["lost"].End != nil || last["crashed"].End.Outcome != OutcomeCrashed || *last["crashed"].End.ExitCode != 1 {
		t.Errorf("last runs: %+v", last)
	}
	if runs, err := s.SessionRuns("lost", 10); err != nil || len(runs) != 2 || runs[0].Kind != RunResume || runs[1].End == nil {
		t.Errorf("runs of one: %+v, %v", runs, err)
	}
	if none, err := s.LastRuns(nil); err != nil || len(none) != 0 {
		t.Errorf("of none: %v, %v", none, err)
	}
}

func TestFoldersAndStarts(t *testing.T) {
	s, clock := newStore(t)
	began := clock.at
	in := func(id, cwd string) Session { one := session(id); one.Cwd = cwd; return one }
	dead(t, s, in("a", "/one"))
	clock.advance(time.Hour)
	running(t, s, in("b", "/two"))
	clock.advance(time.Hour)
	running(t, s, in("c", "/one"))
	got, err := s.Folders(5)
	if err != nil || len(got) != 2 || got[0].Cwd != "/one" || got[0].Sessions != 2 || got[0].Live != 1 || !got[0].LastUsed.Equal(clock.at) {
		t.Errorf("%+v, %v", got, err)
	}
	starts, err := s.StartedSince(began.Add(time.Minute), 10)
	if err != nil || len(starts) != 2 || !starts[1].Equal(clock.at) {
		t.Errorf("%v, %v", starts, err)
	}
	if starts, err = s.StartedSince(began, 1); err != nil || len(starts) != 1 || !starts[0].Equal(clock.at) {
		t.Errorf("the last one: %v, %v", starts, err)
	}
}

func TestSearchAndOrder(t *testing.T) {
	s, clock := newStore(t)
	one := session("0a1b2c3d")
	one.Model, one.ConversationID = "opus", "ffee0011"
	dead(t, s, one)
	clock.advance(time.Minute)
	two := session("99999999")
	two.Agent, two.Cwd = "helper", "/work/other"
	running(t, s, two)
	for text, want := range map[string]int{"opu": 1, "helper": 1, "0a1b": 1, "0a1": 0, "1b2c": 0, "ffee00": 1, "t-0a1b2c3d": 1, "t-": 0, "%": 0, "work": 2} {
		if n, err := s.CountSessions(Filter{Search: text}); err != nil || n != want {
			t.Errorf("%q: %d, %v", text, n, err)
		}
	}
	for _, f := range []Filter{{Agent: "helper"}, {Cwd: "/work/other"}} {
		if n, err := s.CountSessions(f); err != nil || n != 1 {
			t.Errorf("%+v: %d, %v", f, n, err)
		}
	}
	clock.advance(time.Minute)
	if _, err := s.Rename(one.ID, "touched", nil); err != nil {
		t.Fatal(err)
	}
	for changed, first := range map[bool]string{false: two.ID, true: one.ID} {
		if rows, err := s.ListSessions(Filter{LastChanged: changed}, 0, 0); err != nil || rows[0].ID != first {
			t.Errorf("changed %v: %+v, %v", changed, rows, err)
		}
	}
}
