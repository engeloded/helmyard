package github

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
)

type rig struct {
	*Cache
	gh     *fakeGH
	at     time.Time
	file   string
	alerts [][]Alert
}

func newRig(t *testing.T, on bool) *rig {
	t.Helper()
	r := &rig{gh: newFake(t), at: now, file: filepath.Join(t.TempDir(), "pulls-cache.json")}
	r.start(on)
	return r
}

func (r *rig) start(on bool) {
	r.Cache = NewCache(Options{
		Client: r.gh.client(), File: r.file, On: on, Now: func() time.Time { return r.at }, Jitter: func() float64 { return 0 },
		Alerts: func(a []Alert) { r.alerts = append(r.alerts, a) },
	})
}

// serve makes gh answer with these pull requests from now on.
func (r *rig) serve(t *testing.T, login string, remaining int, nodes ...node) {
	t.Helper()
	r.gh.reset()
	var ids []string
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	r.gh.write(t, "answer", list(login, len(ids), ids))
	r.gh.write(t, "details", details(remaining, nodes...))
}

// after moves the clock and steps, and reports whether it asked.
func (r *rig) after(d time.Duration) bool {
	before := r.gh.read("calls")
	r.at = r.at.Add(d)
	r.Step(context.Background())
	return r.gh.read("calls") != before
}

func (r *rig) asksAfter(t *testing.T, d time.Duration) {
	t.Helper()
	if r.after(d - time.Second) {
		t.Fatalf("asked before %s", d)
	}
	if !r.after(time.Second) {
		t.Fatalf("did not ask after %s", d)
	}
}

func TestOffAsksNothing(t *testing.T) {
	r := newRig(t, false)
	r.Open()
	r.Retry()
	if r.after(time.Hour) || r.State().On || !r.State().Installed {
		t.Error("asked while off")
	}
}

func TestScheduleAndFile(t *testing.T) {
	r := newRig(t, true)
	quiet := pullJSON(opts{}, bad("test"))
	r.serve(t, "someone", 4000, quiet)
	if !r.after(0) {
		t.Fatal("not asked at once")
	}
	s := r.State()
	if s.Account() != "someone" || len(s.Items) != 1 || s.Items[0].Group != GroupFailed || s.Items[0].Since != nil || s.ChangedAt.IsZero() {
		t.Fatalf("%+v", s)
	}
	if info, err := os.Stat(r.file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", info, err)
	}
	if len(r.alerts) != 1 || said(r.alerts[0]) != "failed(old)" {
		t.Errorf("alerts: %+v", r.alerts)
	}
	changed := s.ChangedAt
	r.asksAfter(t, refreshEvery)
	if !r.State().ChangedAt.Equal(changed) {
		t.Error("changed without a change")
	}

	// Running: soon, until nothing has moved for two hours.
	running := pullJSON(opts{}, busy("test"))
	r.serve(t, "someone", 4000, running)
	r.after(refreshEvery)
	r.asksAfter(t, runningEvery)
	r.after(busyFor)
	r.asksAfter(t, refreshEvery)

	// A new outcome: every 30 s for 3 minutes.
	r.serve(t, "someone", 4000, pullJSON(opts{}, bad("test")))
	r.after(refreshEvery)
	r.asksAfter(t, soonEvery)

	// An unknown mergeability hurries five times only.
	r.serve(t, "someone", 4000, pullJSON(opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, ok("a")))
	r.after(time.Hour)
	for range soonTimes - 1 {
		r.asksAfter(t, soonEvery)
	}
	r.asksAfter(t, soonEvery)
	r.asksAfter(t, refreshEvery)

	// Little quota left.
	r.serve(t, "someone", lowQuota-1, running)
	r.after(refreshEvery)
	r.asksAfter(t, lowEvery)
	// Looking at the page does not hurry it then.
	r.at = r.at.Add(staleOnOpen)
	r.Open()
	if r.State().Refreshing || r.after(0) {
		t.Error("an open page asked although little is left")
	}
}

func TestOpenAndButton(t *testing.T) {
	r := newRig(t, true)
	r.serve(t, "someone", 4000)
	r.after(0)
	r.Open()
	if r.after(staleOnOpen - time.Second) {
		t.Error("a fresh list was read again")
	}
	r.at = r.at.Add(time.Second)
	r.Open()
	if !r.State().Refreshing || !r.after(0) {
		t.Error("opening a stale page did not read")
	}
	r.Retry()
	if !r.after(0) {
		t.Error("the button did nothing")
	}
	r.Retry()
	if r.after(buttonEvery - time.Second) {
		t.Error("the button twice")
	}
}

func TestProblems(t *testing.T) {
	r := newRig(t, true)
	r.serve(t, "someone", 4000, pullJSON(opts{}, ok("a")))
	r.after(0)
	alerts := len(r.alerts)
	r.gh.reset()
	r.gh.write(t, "code", "1")
	r.after(refreshEvery)
	s := r.State()
	if s.Problem == nil || s.Problem.Reason != ReasonUnreachable || len(s.Items) != 1 || len(r.alerts) != alerts {
		t.Fatalf("%+v", s)
	}
	since := s.Problem.Since
	r.asksAfter(t, firstBackoff)
	r.asksAfter(t, 2*firstBackoff)
	if p := r.State().Problem; !p.Since.Equal(since) || p.MustWait {
		t.Errorf("%+v", p)
	}
	r.gh.write(t, "answer", "HTTP/2.0 429 No\r\nRetry-After: 600\r\n\r\n")
	r.after(time.Hour)
	r.Retry()
	if r.after(time.Minute) || !r.State().Problem.MustWait {
		t.Error("asked although GitHub said to wait")
	}
	r.asksAfter(t, 9*time.Minute)
	r.gh.reset()
	r.gh.write(t, "code", "4")
	r.after(10 * time.Minute)
	r.asksAfter(t, fixedWait)
	r.serve(t, "someone", 4000, pullJSON(opts{}, ok("a")))
	r.after(fixedWait)
	if r.State().Problem != nil {
		t.Error("the problem stays")
	}
}

func TestRestartAndAnotherLogin(t *testing.T) {
	r := newRig(t, true)
	r.serve(t, "someone", 4000, pullJSON(opts{}, ok("a")))
	r.after(0)
	r.start(true)
	if s := r.State(); len(s.Items) != 1 || s.ChangedAt.IsZero() || s.Account() != "someone" {
		t.Fatalf("not from the file: %+v", s)
	}
	r.alerts = nil
	r.serve(t, "someone", 4000, pullJSON(opts{}, bad("a")))
	r.after(0)
	if said(r.alerts[0]) != "failed" {
		t.Errorf("a failure while the daemon was off: %q", said(r.alerts[0]))
	}
	// A stop between the file and the alert: the same key again, so it rings once.
	key := r.alerts[0][0].Key
	r.start(true)
	r.alerts = nil
	r.after(0)
	if r.alerts[0][0].Key != key {
		t.Error("another key after a restart")
	}
	r.serve(t, "another", 4000, pullJSON(opts{}, bad("a")))
	r.alerts = nil
	r.after(refreshEvery)
	if said(r.alerts[0]) != "failed(old)" {
		t.Errorf("another login: %q", said(r.alerts[0]))
	}
}

func TestBrokenFileIsSilent(t *testing.T) {
	r := newRig(t, true)
	if err := os.WriteFile(r.file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(filepath.Dir(r.file), tempPrefix+"1")
	if err := os.WriteFile(leftover, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.start(true)
	r.serve(t, "someone", 4000, pullJSON(opts{}, bad("a")))
	r.after(0)
	if said(r.alerts[0]) != "failed(old)" {
		t.Errorf("%q", said(r.alerts[0]))
	}
	if _, err := os.Stat(leftover); err == nil {
		t.Error("a leftover stays")
	}
}

func TestTurn(t *testing.T) {
	r := newRig(t, true)
	r.serve(t, "someone", 4000, pullJSON(opts{}, bad("a")))
	r.after(0)
	r.alerts = nil
	r.Turn(false)
	r.Turn(false)
	if _, err := os.Stat(r.file); !os.IsNotExist(err) {
		t.Error("the file stays")
	}
	if s := r.State(); s.On || len(s.Items) != 0 || s.Account() != "" {
		t.Errorf("%+v", s)
	}
	if len(r.alerts) != 1 || len(r.alerts[0]) != 0 {
		t.Errorf("the alerts are not withdrawn: %+v", r.alerts)
	}
	r.alerts = nil
	r.Turn(true)
	r.after(0)
	if said(r.alerts[0]) != "failed(old)" {
		t.Errorf("after turning on: %q", said(r.alerts[0]))
	}
}

// Off while gh runs: it is ended, and nothing of its answer is taken.
func TestTurnedOffWhileARequestRuns(t *testing.T) {
	r := newRig(t, true)
	r.gh.write(t, "sleep", "")
	done := make(chan struct{})
	go func() { r.Step(context.Background()); close(done) }()
	for r.gh.read("child") == "" {
		time.Sleep(10 * time.Millisecond)
	}
	r.Turn(false)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("gh was not ended")
	}
	if s := r.State(); s.Problem != nil || s.Refreshing || strings.Contains(s.Account(), "s") {
		t.Errorf("%+v", s)
	}
}

func TestRunEnds(t *testing.T) {
	r := newRig(t, true)
	r.serve(t, "someone", 4000)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	for r.State().FetchedAt.IsZero() {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

// What a first read did not hold is not news when it shows up, unless it was opened since.
func TestAfterAnIncompleteFirstRead(t *testing.T) {
	old := named(pullJSON(opts{}, bad("a")), 1)
	old.CreatedAt = now.Add(-time.Hour)
	young := named(pullJSON(opts{}, bad("a")), 2)
	young.CreatedAt = now.Add(time.Minute)
	for name, first := range map[string]func(r *rig){
		"truncated": func(r *rig) { r.gh.write(t, "answer", list("someone", wanted+1, nil)) },
		"partial": func(r *rig) {
			r.gh.write(t, "answer", strings.Replace(list("someone", 0, nil), `{"data"`, `{"errors":[{"type":"FORBIDDEN"}],"data"`, 1))
		},
	} {
		r := newRig(t, true)
		first(r)
		r.after(0)
		r.start(true) // it is remembered over a restart
		r.alerts = nil
		r.serve(t, "someone", 4000, old, young)
		r.after(refreshEvery)
		if len(r.alerts) == 0 || said(r.alerts[len(r.alerts)-1]) != "failed(old) failed" {
			t.Errorf("%s: %+v", name, r.alerts)
		}
	}
}

// An older request for a review that a partial first read did not hold is not news. Once a read held
// all of them, one that shows up is.
func TestReviewsAfterAPartialFirstRead(t *testing.T) {
	asked := func(i int) node {
		n := named(pullJSON(opts{}), i)
		n.CreatedAt = now.Add(-time.Hour)
		return n
	}
	r := newRig(t, true)
	answer := func(partial bool, reviews ...node) {
		r.gh.reset()
		text := list("someone", 0, nil, reviews...)
		if partial {
			text = strings.Replace(text, `{"data"`, `{"errors":[{"type":"FORBIDDEN"}],"data"`, 1)
		}
		r.gh.write(t, "answer", text)
	}
	answer(true)
	r.after(0)
	r.start(true) // it is remembered over a restart
	answer(false, asked(1))
	r.after(refreshEvery)
	if got := said(r.alerts[len(r.alerts)-1]); got != "review(old)" {
		t.Errorf("an older one: %q", got)
	}
	answer(false, asked(1), asked(2))
	r.after(refreshEvery)
	if got := said(r.alerts[len(r.alerts)-1]); got != "review(old) review" {
		t.Errorf("after a whole read: %q", got)
	}
}

// What panics is a read that failed: the page says so, and it is tried again.
func TestAPanicIsAReadThatFailed(t *testing.T) {
	for name, breaks := range map[string]func(*rig) (mend func()){
		"reading": func(r *rig) func() {
			program := r.client.Program
			r.client.Program = func() (string, error) { panic("the title of a pull request") }
			return func() { r.client.Program = program }
		},
		"the alerts": func(r *rig) func() {
			alerts := r.Cache.alerts
			r.Cache.alerts = func([]Alert) { panic("the title of a pull request") }
			return func() { r.Cache.alerts = alerts }
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, true)
			r.serve(t, "someone", 4000, pullJSON(opts{}, bad("test")))
			mend := breaks(r)
			if err := guard.Do("a test", func() error { r.Step(context.Background()); return nil }); err != nil {
				t.Error(err)
			}
			mend()
			if s := r.State(); s.Refreshing || s.Problem == nil || s.Problem.Reason != ReasonBadAnswer {
				t.Fatalf("%+v", s)
			}
			r.asksAfter(t, firstBackoff)
			if s := r.State(); s.Problem != nil || len(s.Items) != 1 || len(r.alerts) != 1 {
				t.Errorf("%+v, alerts %+v", s, r.alerts)
			}
		})
	}
}
