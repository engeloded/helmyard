package github

import (
	"strings"
	"testing"
	"time"
)

// watch applies reads one after the other as the Cache does, and returns the alerts of each.
type watch struct {
	memory memory
	last   map[string]*Pull
	at     time.Time
}

func (w *watch) read(t *testing.T, after time.Duration, complete bool, nodes ...node) []Alert {
	t.Helper()
	w.at = w.at.Add(after)
	silent := w.memory == nil
	before := w.memory
	if silent {
		before, w.last = memory{}, map[string]*Pull{}
	}
	seen := memory{}
	var alerts []Alert
	for _, n := range nodes {
		headSince := before.headSince(n, silent, w.at)
		old := w.last[n.ID]
		c, ok := classify(n, old, old != nil && before[n.ID].Head == n.HeadOid, headSince, w.at)
		if n.OpenState == "REVIEW" {
			c, ok = basic(n, RoleReview)
		}
		if !ok {
			t.Fatal("not shown")
		}
		e := before.note(c, headSince, silent, w.at)
		seen[n.ID] = e
		w.last[n.ID] = &c.Pull
		if a, ok := alertOf(c.Pull, e, w.at); ok {
			alerts = append(alerts, a)
		}
	}
	w.memory = before.merge(seen, complete, w.at)
	return alerts
}

// keys says kind and whether it is old, of each alert.
func said(alerts []Alert) string {
	var out []string
	for _, a := range alerts {
		word := a.Kind
		if a.Old {
			word += "(old)"
		}
		out = append(out, word)
	}
	return strings.Join(out, " ")
}

func started() *watch {
	w := &watch{at: now}
	w.memory, w.last = memory{}, map[string]*Pull{}
	return w
}

func head(n node, oid string) node { n.HeadOid = oid; return n }

func TestFailureRingsOnceForEachHeadAndRun(t *testing.T) {
	w := started()
	failed := pullJSON(opts{}, bad("test"), busy("lint"))
	first := w.read(t, 0, true, failed)
	if said(first) != "failed" || first[0].Title != "Checks failed: acme/shop #12" || first[0].Message != "Add a cart: test" {
		t.Fatalf("%+v", first)
	}
	second := w.read(t, time.Minute, true, pullJSON(opts{}, bad("test"), bad("lint")))
	if second[0].Key != first[0].Key {
		t.Error("a second check of the same commit rings")
	}
	// A run again, which fails again.
	w.read(t, time.Minute, true, pullJSON(opts{}, busy("test")))
	again := w.read(t, time.Minute, true, failed)
	if again[0].Key == first[0].Key {
		t.Error("a re-run that fails again does not ring")
	}
	if pushed := w.read(t, time.Minute, true, head(failed, "bbb")); pushed[0].Key == again[0].Key {
		t.Error("a new commit that fails does not ring")
	}
}

func TestReadyWaitsAndRingsOncePerCommit(t *testing.T) {
	w := started()
	green := pullJSON(opts{}, ok("test"))
	if got := w.read(t, 0, true, green); len(got) != 0 {
		t.Fatalf("at once: %+v", got)
	}
	// A failed read between: nothing was noted, so the time goes on.
	first := w.read(t, settleReady, true, green)
	if said(first) != "ready" || first[0].Title != "Ready to merge: acme/shop #12" || first[0].Message != "Add a cart" {
		t.Fatalf("%+v", first)
	}
	w.read(t, time.Second, true, pullJSON(opts{}, ok("test"), busy("late")))
	w.read(t, time.Second, true, green)
	for _, n := range []node{pullJSON(opts{state: "BEHIND"}, ok("test")), pullJSON(opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, ok("test"))} {
		got := w.read(t, settleReady, true, n)
		if len(got) != 1 || got[0].Key != first[0].Key {
			t.Errorf("another key: %+v", got)
		}
	}
	behind := w.read(t, time.Second, true, pullJSON(opts{state: "BEHIND"}, ok("test")))
	if behind[0].Title != "Checks passed: acme/shop #12" || behind[0].Message != "Add a cart, but it is behind main" {
		t.Errorf("%+v", behind)
	}
	// A push within the 90 s starts them again.
	if got := w.read(t, time.Second, true, head(green, "bbb")); len(got) != 0 {
		t.Errorf("a new head rings at once: %+v", got)
	}
	if got := w.read(t, settleReady, true, head(green, "bbb")); len(got) != 1 || got[0].Key == first[0].Key {
		t.Errorf("a new head: %+v", got)
	}
}

func TestSilentFirstRead(t *testing.T) {
	w := &watch{at: now}
	green := named(pullJSON(opts{}, ok("test")), 1)
	red := named(pullJSON(opts{}, bad("test")), 2)
	if got := said(w.read(t, 0, true, green, red)); got != "failed(old)" {
		t.Errorf("first: %q", got)
	}
	// An old green that turns 90 s old stays old.
	if got := said(w.read(t, 2*settleReady, true, green, red)); got != "ready(old) failed(old)" {
		t.Errorf("later: %q", got)
	}
	// Repaired and broken again is news.
	w.read(t, time.Minute, true, green, named(pullJSON(opts{}, ok("test")), 2))
	if got := said(w.read(t, time.Minute, true, green, red)); got != "ready(old) failed" {
		t.Errorf("again: %q", got)
	}
}

func TestNothingRings(t *testing.T) {
	w := started()
	for name, n := range map[string]node{
		"cancelled":  pullJSON(opts{}, run("a", "COMPLETED", "CANCELLED", 1)),
		"running":    pullJSON(opts{}, busy("a")),
		"no checks":  pullJSON(opts{}),
		"auto merge": pullJSON(opts{auto: true}, ok("a")),
		"draft":      pullJSON(opts{draft: true}, ok("a")),
		"queued":     pullJSON(opts{queued: true}, ok("a")),
	} {
		w.read(t, settleReady, true, n)
		if got := w.read(t, settleReady, true, n); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAbsence(t *testing.T) {
	asked := pullJSON(opts{})
	asked.ID, asked.OpenState, asked.Title = "PR_r", "REVIEW", "Fix it"
	mine := pullJSON(opts{}, bad("test"))
	w := started()
	first := w.read(t, 0, true, asked, mine)
	if said(first) != "review failed" || first[0].Message != "Fix it, by someone" {
		t.Fatalf("%+v", first)
	}
	// Missing from a partial answer: remembered, and no second ring.
	w.read(t, time.Hour, false)
	back := w.read(t, time.Minute, true, asked, mine)
	if back[0].Key != first[0].Key || back[1].Key != first[1].Key {
		t.Errorf("rings again: %+v", back)
	}
	w.read(t, forgetAsked, true)
	later := w.read(t, time.Minute, true, asked, mine)
	if later[0].Key == first[0].Key {
		t.Error("a second request does not ring")
	}
	if later[1].Key != first[1].Key {
		t.Error("the failure rings again")
	}
	w.read(t, keepGone, true)
	if len(w.memory) != 0 {
		t.Errorf("kept: %+v", w.memory)
	}
}

// While GitHub works out whether it can be merged, what the checks say still counts.
func TestUnknownMergeabilityDoesNotHideTheChecks(t *testing.T) {
	unknown := opts{state: "UNKNOWN", mergeable: "UNKNOWN"}
	w := started()
	green := pullJSON(opts{}, ok("test"))
	w.read(t, 0, true, green)
	if got := said(w.read(t, settleReady, true, pullJSON(unknown, ok("test"), busy("late")))); got != "" {
		t.Errorf("ready while a check runs: %q", got)
	}

	w = started()
	failed := pullJSON(opts{}, bad("test"))
	first := w.read(t, 0, true, failed)
	if got := said(w.read(t, time.Minute, true, pullJSON(unknown, busy("test")))); got != "" {
		t.Errorf("still failed while it runs again: %q", got)
	}
	again := w.read(t, time.Minute, true, pullJSON(unknown, bad("test")))
	if said(again) != "failed" || again[0].Key == first[0].Key {
		t.Errorf("the second failure: %+v", again)
	}
}

func TestGreenNotYetWorkedOutAtTheSilentReadStaysQuiet(t *testing.T) {
	unknown := pullJSON(opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, ok("test"))
	green := pullJSON(opts{}, ok("test"))
	w := &watch{at: now}
	w.read(t, 0, true, unknown)
	w.read(t, time.Minute, true, unknown)
	w.read(t, time.Minute, true, green)
	if got := said(w.read(t, settleReady, true, green)); got != "ready(old)" {
		t.Errorf("%q", got)
	}
	// One that turns out to be held rings when it gets free.
	w = &watch{at: now}
	w.read(t, 0, true, unknown)
	w.read(t, time.Minute, true, pullJSON(opts{state: "BLOCKED"}, ok("test")))
	w.read(t, time.Minute, true, green)
	if got := said(w.read(t, settleReady, true, green)); got != "ready" {
		t.Errorf("after it was held: %q", got)
	}
}

// Not knowing at the silent read whether it is ready hides no failure that comes after.
func TestFailureAfterAnUnsettledSilentReadRings(t *testing.T) {
	w := &watch{at: now}
	w.read(t, 0, true, pullJSON(opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, ok("test")))
	if got := said(w.read(t, time.Minute, true, pullJSON(opts{}, ok("test"), bad("late")))); got != "failed" {
		t.Errorf("%q", got)
	}
}
