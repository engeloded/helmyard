package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// told is what the signals of a session say, those that stand marked with a star.
func told(t *testing.T, s *Store, f SignalFilter) string {
	t.Helper()
	if f.Limit == 0 {
		f.Limit = 100
	}
	all, _, err := s.Signals(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, one := range all {
		text := string(one.Kind) + ":" + one.Reason
		if one.Stands {
			text += "*"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func must(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

func TestHowARunEndsIsToldOnce(t *testing.T) {
	exit := func(code int) func(*Store, Session, Run) error {
		return func(s *Store, row Session, run Run) error {
			e := Event{SessionID: row.ID, RunID: run.ID, Kind: EventAgentExit, ExitCode: &code}
			return errors.Join(s.RecordEvent(e), s.RecordEvent(e))
		}
	}
	missing := func(s *Store, row Session, run Run) error {
		_, err := s.MarkMissing(row.ID, run.ID, StateRunning)
		return err
	}
	kill := func(s *Store, row Session, _ Run) error {
		_, err := s.AcceptKill(KillRequest{SessionID: row.ID, RequestID: "q", Owner: "o"})
		return err
	}
	complete := func(s *Store, row Session, _ Run) error {
		_, err := s.CompleteKill(row.ID, "o")
		return err
	}
	reboot := func(s *Store, row Session, run Run) error {
		return s.RecordBoot(context.Background(), "boot", []BootRecovery{{SessionID: row.ID, RunID: run.ID, Setting: RecoveryAsk, State: RecoveryListed}})
	}
	for name, c := range map[string]struct {
		steps []func(*Store, Session, Run) error
		want  string
	}{
		"left":        {[]func(*Store, Session, Run) error{exit(0), missing}, "stopped:exited*"},
		"interrupted": {[]func(*Store, Session, Run) error{exit(130)}, "stopped:exited*"},
		"failed":      {[]func(*Store, Session, Run) error{exit(1), missing, kill}, "crashed:failed*"},
		"vanished":    {[]func(*Store, Session, Run) error{missing}, "crashed:terminal_gone*"},
		"stopped":     {[]func(*Store, Session, Run) error{kill, exit(143), complete}, "stopped:requested*"},
		"stopping":    {[]func(*Store, Session, Run) error{kill, exit(143)}, ""},
		"rebooted":    {[]func(*Store, Session, Run) error{reboot, missing}, "stopped:reboot*"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newStore(t)
			row, run := running(t, s, session("a"))
			for _, step := range c.steps {
				must(t, step(s, row, run))
			}
			want := "started:new " + c.want
			if c.want == "" {
				want = "started:new*"
			}
			if got := told(t, s, SignalFilter{}); got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
	s, _ := newStore(t)
	row, run := launch(t, s, session("a"))
	_, err := s.FailStart(row.ID, run.ID)
	must(t, err)
	if got := told(t, s, SignalFilter{}); got != "crashed:start_failed*" {
		t.Error(got)
	}
}

func TestAReturnAfterARebootIsTold(t *testing.T) {
	s, _ := newStore(t)
	row, run := running(t, s, session("a"))
	must(t, s.RecordBoot(context.Background(), "boot", []BootRecovery{{SessionID: "a", RunID: run.ID, Setting: RecoveryResume, State: RecoveryWaiting}}))
	_, err := s.MarkMissing("a", run.ID, StateRunning)
	must(t, err)
	next := Run{ID: "next", SessionID: "a", Kind: RunResume, Argv: []string{"claude"}, ConversationID: row.ConversationID}
	_, err = s.BeginResume(StateDead, next)
	must(t, err)
	_, err = s.FinishStart("a", "next")
	must(t, err, s.EndRecovery("a", RecoveryBack, "", ""), s.EndRecovery("a", RecoveryBack, "", ""))
	if got := told(t, s, SignalFilter{}); got != "started:new stopped:reboot started:resumed recovered:*" {
		t.Error(got)
	}
}

// A question at the start can be seen before the start is on record, or before the return is.
func TestAStartEndsNoWaitOfItsOwn(t *testing.T) {
	s, _ := newStore(t)
	row, run := launch(t, s, session("a"))
	question := []Waiting{{SessionID: "a", Key: "k", Kind: SignalNeedsYou, Reason: "dialog"}}
	must(t, s.RecordBoot(context.Background(), "boot", []BootRecovery{{SessionID: "a", RunID: run.ID, Setting: RecoveryResume, State: RecoveryWaiting}}),
		s.NoteWaiting(question))
	_, err := s.FinishStart(row.ID, run.ID)
	must(t, err, s.EndRecovery("a", RecoveryBack, "", ""))
	if got := told(t, s, SignalFilter{}); got != "needs_you:dialog* started:new recovered:*" {
		t.Error(got)
	}
	_, err = s.MarkMissing("a", run.ID, StateRunning)
	must(t, err)
	if got := told(t, s, SignalFilter{Standing: true}); got != "crashed:terminal_gone*" {
		t.Error("an end ends all: ", got)
	}
}

func TestWhatWaitsIsToldOnceAndEnds(t *testing.T) {
	s, clock := newStore(t)
	running(t, s, session("a"))
	running(t, s, session("b"))
	question := Waiting{SessionID: "a", Key: "k1", Kind: SignalNeedsYou, Reason: "question"}
	finished := Waiting{SessionID: "b", Key: "k2", Kind: SignalFinished}
	gone := Waiting{SessionID: "gone", Key: "k3", Kind: SignalFinished}
	news := s.SignalsChanged()
	must(t, s.NoteWaiting([]Waiting{question, gone}))
	select {
	case <-news:
	default:
		t.Error("nobody was told")
	}
	news = s.SignalsChanged()
	must(t, s.NoteWaiting([]Waiting{question}), s.NoteWaiting(nil))
	if got := told(t, s, SignalFilter{Sessions: []string{"a"}}); got != "started:new* needs_you:question" {
		t.Error(got)
	}
	must(t, s.NoteWaiting([]Waiting{question})) // it could not be seen for a moment
	select {
	case <-news:
		t.Error("it was told again")
	default:
	}
	must(t, s.NoteWaiting([]Waiting{question, finished}))
	if got := told(t, s, SignalFilter{Kinds: []SignalKind{SignalNeedsYou, SignalFinished}, Standing: true}); got != "needs_you:question* finished:*" {
		t.Error(got)
	}
	if got := told(t, s, SignalFilter{Sessions: []string{}}); got != "" {
		t.Error("of no session: ", got)
	}

	must(t, s.NoteWaiting(nil))
	clock.at = clock.at.Add(time.Hour)
	must(t, s.PruneSignals(clock.at))
	if got := told(t, s, SignalFilter{}); got != "started:new* started:new*" {
		t.Error("after the old ones went: ", got)
	}
}

func TestReadingOnMissesNothing(t *testing.T) {
	s, _ := newStore(t)
	for i := range 5 {
		running(t, s, session(fmt.Sprint("s", i)))
	}
	var seen []uint64
	after := uint64(0)
	for {
		got, last, err := s.Signals(context.Background(), SignalFilter{After: after, Limit: 2})
		must(t, err)
		if len(got) == 0 {
			break
		}
		for _, one := range got {
			seen = append(seen, one.ID)
		}
		after = last
	}
	if !slices.Equal(seen, []uint64{1, 2, 3, 4, 5}) {
		t.Fatal(seen)
	}
	// One that matches nothing is passed by all the same.
	if _, last, err := s.Signals(context.Background(), SignalFilter{Kinds: []SignalKind{SignalCrashed}, Limit: 2}); err != nil || last != 5 {
		t.Fatal(last, err)
	}
}

func TestProgressIsOfASessionOrAGroup(t *testing.T) {
	s, _ := newStore(t)
	dead(t, s, session("a"))
	title := func(text string) func(ProgressReport) (ProgressReport, error) {
		return func(p ProgressReport) (ProgressReport, error) { p.Title += text; return p, nil }
	}
	own, group := ProgressOf{SessionID: "a"}, ProgressOf{GroupKey: "name:x"}
	for _, of := range []ProgressOf{own, group, own} {
		if _, err := s.UpdateProgress(of, title("x")); err != nil {
			t.Fatal(err)
		}
	}
	refused := errors.New("refused")
	if _, err := s.UpdateProgress(own, func(ProgressReport) (ProgressReport, error) { return ProgressReport{}, refused }); !errors.Is(err, refused) {
		t.Error(err)
	}
	all, err := s.ListProgress()
	if err != nil || len(all) != 2 || all[0].SessionID != "a" || all[0].Title != "xx" || all[1].GroupKey != "name:x" {
		t.Fatalf("%+v %v", all, err)
	}
	if _, err := s.UpdateProgress(ProgressOf{SessionID: "none"}, title("")); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, err := s.UpdateProgress(ProgressOf{}, title("")); err == nil {
		t.Error("of nobody")
	}
	must(t, s.DropProgress(group), s.BeginDelete("a", "o"), s.FinishDelete("a", "o"))
	if err := s.DropProgress(group); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if count(t, s, "progress")+count(t, s, "signals") != 0 {
		t.Error("a deleted session left something")
	}
}
