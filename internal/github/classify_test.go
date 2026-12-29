package github

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

// run is a check run of a workflow; started counts minutes before now.
func run(name, status, conclusion string, started int) string {
	at := "null"
	if started >= 0 {
		at = `"` + now.Add(-time.Duration(started)*time.Minute).Format(time.RFC3339) + `"`
	}
	return fmt.Sprintf(`{"__typename":"CheckRun","name":%q,"status":%q,"conclusion":%q,"startedAt":%s,"detailsUrl":"https://ci.example.com/%s",
		"checkSuite":{"app":{"slug":"actions"},"workflowRun":{"event":"pull_request","workflow":{"name":"CI"}}}}`, name, status, conclusion, at, url.PathEscape(name))
}

func ok(name string) string   { return run(name, "COMPLETED", "SUCCESS", 5) }
func bad(name string) string  { return run(name, "COMPLETED", "FAILURE", 5) }
func busy(name string) string { return run(name, "IN_PROGRESS", "", 5) }
func status(name, state string) string {
	return fmt.Sprintf(`{"__typename":"StatusContext","context":%q,"state":%q,"targetUrl":"http://plain.example.com","createdAt":"2026-03-04T11:00:00Z"}`, name, state)
}

type opts struct {
	state, mergeable, decision, permission, rollup string
	draft, queued, auto                            bool
	total                                          int
	reviews                                        string
}

func pullJSON(o opts, checks ...string) node {
	if o.state == "" {
		o.state = "CLEAN"
	}
	if o.mergeable == "" {
		o.mergeable = "MERGEABLE"
	}
	if o.permission == "" {
		o.permission = "WRITE"
	}
	rollup := "null"
	if len(checks) > 0 || o.rollup != "" {
		total := o.total
		if total == 0 {
			total = len(checks)
		}
		rollup = fmt.Sprintf(`{"state":%q,"contexts":{"totalCount":%d,"nodes":[%s]}}`, o.rollup, total, strings.Join(checks, ","))
	}
	auto := "null"
	if o.auto {
		auto = `{"enabledAt":"2026-03-04T11:00:00Z"}`
	}
	decision := "null"
	if o.decision != "" {
		decision = `"` + o.decision + `"`
	}
	raw := fmt.Sprintf(`{"id":"PR_abc","number":12,"title":"Add a cart","url":"https://github.com/acme/shop/pull/12","state":"OPEN",
		"isDraft":%t,"updatedAt":"2026-03-04T10:00:00Z","headRefName":"feat/cart","headRefOid":"aaa","baseRefName":"main",
		"repository":{"nameWithOwner":"acme/shop","viewerPermission":%q},"author":{"login":"someone"},
		"mergeable":%q,"mergeStateStatus":%q,"reviewDecision":%s,"isInMergeQueue":%t,"autoMergeRequest":%s,
		"latestOpinionatedReviews":{"nodes":[%s]},"commits":{"nodes":[{"commit":{"statusCheckRollup":%s}}]}}`,
		o.draft, o.permission, o.mergeable, o.state, decision, o.queued, auto, o.reviews, rollup)
	var n node
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		panic(err)
	}
	return n
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		o      opts
		checks []string
		group  Group
		reason string
		notes  string
		green  bool
	}{
		{"queued", opts{queued: true}, []string{bad("a")}, GroupWaiting, Queued, "", false},
		{"failed", opts{state: "BLOCKED"}, []string{bad("a"), ok("b"), busy("c")}, GroupFailed, "", "", false},
		{"failed status", opts{state: "BLOCKED"}, []string{status("a", "ERROR")}, GroupFailed, "", "", false},
		{"failed and conflicts", opts{state: "DIRTY", mergeable: "CONFLICTING"}, []string{bad("a")}, GroupFailed, "", Conflict, false},
		{"failed, can merge", opts{state: "UNSTABLE"}, []string{bad("a")}, GroupFailed, "", NoteMergeable, false},
		{"failed draft", opts{draft: true}, []string{bad("a")}, GroupFailed, "", "", false},
		{"timed out", opts{}, []string{run("a", "COMPLETED", "TIMED_OUT", 1)}, GroupFailed, "", "", false},
		{"running", opts{state: "BLOCKED"}, []string{busy("a"), ok("b")}, GroupRunning, "", "", false},
		{"status pending", opts{}, []string{status("a", "PENDING")}, GroupRunning, "", "", false},
		{"status unknown word", opts{}, []string{status("a", "NEW_WORD")}, GroupRunning, "", "", false},
		{"cancelled", opts{}, []string{run("a", "COMPLETED", "CANCELLED", 1), ok("b")}, GroupFailed, "", "", false},
		{"unknown conclusion", opts{}, []string{run("a", "COMPLETED", "NEW_WORD", 1)}, GroupFailed, "", "", false},
		{"draft", opts{draft: true, state: "DRAFT"}, []string{ok("a")}, GroupWaiting, Draft, "", false},
		{"conflict", opts{mergeable: "CONFLICTING"}, []string{ok("a")}, GroupWaiting, Conflict, "", false},
		{"dirty", opts{state: "DIRTY"}, nil, GroupWaiting, Conflict, "", false},
		{"changes asked", opts{decision: "CHANGES_REQUESTED", state: "BLOCKED"}, []string{ok("a")}, GroupWaiting, Changes, "", false},
		{"changes in a review", opts{reviews: `{"state":"CHANGES_REQUESTED"}`}, []string{ok("a")}, GroupWaiting, Changes, "", false},
		{"may not merge", opts{permission: "READ"}, []string{ok("a")}, GroupWaiting, Maintainer, "", false},
		{"may not merge, behind", opts{permission: "TRIAGE", state: "BEHIND"}, []string{ok("a")}, GroupWaiting, Maintainer, "", false},
		{"ready", opts{}, []string{ok("a"), run("b", "COMPLETED", "SKIPPED", 1), status("c", "SUCCESS")}, GroupReady, "", "", true},
		{"ready with hooks", opts{state: "HAS_HOOKS", permission: "ADMIN"}, []string{ok("a")}, GroupReady, "", "", true},
		{"ready without checks", opts{}, nil, GroupReady, "", "", false},
		{"ready, merges itself", opts{auto: true}, []string{ok("a")}, GroupReady, "", "", false},
		{"behind", opts{state: "BEHIND"}, []string{ok("a")}, GroupWaiting, Behind, "", true},
		{"review needed", opts{state: "BLOCKED", decision: "REVIEW_REQUIRED"}, []string{ok("a")}, GroupWaiting, Review, "", false},
		{"unstable", opts{state: "UNSTABLE"}, []string{ok("a")}, GroupWaiting, Unstable, "", false},
		{"blocked", opts{state: "BLOCKED"}, []string{ok("a")}, GroupWaiting, Blocked, "", false},
		{"a new word", opts{state: "SOMETHING"}, []string{ok("a")}, GroupWaiting, Blocked, "", false},
		{"unknown", opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, []string{ok("a")}, GroupWaiting, Checking, "", false},
		{"older failure, newer success", opts{}, []string{run("a", "COMPLETED", "FAILURE", 30), run("a", "COMPLETED", "SUCCESS", 2)}, GroupReady, "", "", true},
		{"newer failure, older success", opts{}, []string{run("a", "COMPLETED", "FAILURE", 2), run("a", "COMPLETED", "SUCCESS", 30)}, GroupFailed, "", "", false},
		{"without a time is newest", opts{}, []string{run("a", "QUEUED", "", -1), run("a", "COMPLETED", "SUCCESS", 2)}, GroupRunning, "", "", false},
		{"over 100, rollup failed", opts{total: 140, rollup: "FAILURE"}, []string{ok("a")}, GroupFailed, "", "", false},
		{"over 100, rollup pending", opts{total: 140, rollup: "PENDING"}, []string{bad("a")}, GroupRunning, "", "", false},
		{"over 100, rollup success", opts{total: 140, rollup: "SUCCESS"}, []string{bad("a")}, GroupReady, "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, shown := classify(pullJSON(c.o, c.checks...), nil, false, time.Time{}, now)
			if !shown || got.Group != c.group || got.Reason != c.reason || strings.Join(got.Notes, ",") != c.notes || got.green != c.green {
				t.Errorf("got %q %q %v green %t, shown %t", got.Group, got.Reason, got.Notes, got.green, shown)
			}
		})
	}
}

func TestClassifyWatched(t *testing.T) {
	got, _ := classify(pullJSON(opts{}), nil, false, now.Add(-time.Minute), now)
	if got.Reason != Checking {
		t.Errorf("a fresh head without checks: %q %q", got.Group, got.Reason)
	}
	got, _ = classify(pullJSON(opts{}), nil, false, now.Add(-time.Hour), now)
	if got.Group != GroupReady {
		t.Errorf("an old head without checks: %q", got.Group)
	}
	before := &Pull{Group: GroupReady, Checks: &Checks{Total: 1, Passed: 1}}
	unknown := pullJSON(opts{state: "UNKNOWN", mergeable: "UNKNOWN"}, ok("a"))
	if got, _ = classify(unknown, before, true, time.Time{}, now); got.Group != GroupReady || !got.unknown {
		t.Errorf("unknown with the same head: %q %q", got.Group, got.Reason)
	}
	// Checks that changed since are not those the group was said of.
	for _, group := range []Group{GroupRunning, GroupFailed} {
		old := &Pull{Group: group, Checks: &Checks{Total: 1, Running: 1}}
		if got, _ = classify(unknown, old, true, time.Time{}, now); got.Group != GroupWaiting || got.Reason != Checking {
			t.Errorf("unknown after %s, checks changed: %q %q", group, got.Group, got.Reason)
		}
	}
	if got, _ = classify(unknown, before, false, time.Time{}, now); got.Reason != Checking {
		t.Errorf("unknown with a new head: %q %q", got.Group, got.Reason)
	}
}

func TestClassifyCleansAndRefuses(t *testing.T) {
	n := pullJSON(opts{}, bad("a\u202eb\nc"), status("s", "FAILURE"))
	n.Title = "A <b>\n  title\u0007 " + strings.Repeat("x", 400)
	n.URL = "http://plain.example.com"
	n.Author = nil
	got, _ := classify(n, nil, false, time.Time{}, now)
	if strings.ContainsAny(got.Title, "\n\u0007") || len([]rune(got.Title)) > maxTitle || got.URL != "" || got.Author != "" {
		t.Errorf("not cleaned: %q %q %q", got.Title, got.URL, got.Author)
	}
	if got.Checks.Failures[0].Name != "a b c" || got.Checks.Failures[1].URL != "" {
		t.Errorf("checks: %+v", got.Checks.Failures)
	}
	for _, address := range []string{"https://user@example.com/x", "javascript:alert(1)", "https:///x", "://"} {
		if webURL(address) != "" {
			t.Errorf("kept %q", address)
		}
	}
	for _, id := range []string{"", "a b", "../x", strings.Repeat("a", 101)} {
		n.ID = id
		if _, shown := classify(n, nil, false, time.Time{}, now); shown {
			t.Errorf("id %q is shown", id)
		}
	}
}

func TestFiveFailuresAreNamed(t *testing.T) {
	var checks []string
	for i := range 9 {
		checks = append(checks, bad(fmt.Sprintf("c%d", i)))
	}
	got, _ := classify(pullJSON(opts{}, append(checks, `null`)...), nil, false, time.Time{}, now)
	if got.Checks.Failed != 9 || got.Checks.Total != 9 || len(got.Checks.Failures) != maxFailures {
		t.Errorf("%+v", got.Checks)
	}
}
