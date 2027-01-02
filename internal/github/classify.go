package github

import (
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/notifier"
)

const (
	maxTitle = 300
	maxName  = 100
	// justPushed is how long a head without any check is taken for one whose checks are to come.
	justPushed = 3 * time.Minute
	// maxContexts is how many checks of a commit one answer holds.
	maxContexts = 100
)

// idShape is that of GitHub's node ids, which go into addresses and keys.
var idShape = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,100}$`)

// classified is a pull request and what the memory needs to know of it.
type classified struct {
	Pull
	head string
	// green says that it is one to tell of once it stays so.
	green bool
	// unknown says that GitHub has not yet worked out whether it can be merged.
	unknown bool
	// signature changes when a check changes.
	signature string
}

type tally struct {
	Checks
	signature string
}

// classify says what a pull request of the user's own is. before is what was said of it last, and
// headSince when its head was first seen while watching; zero for one that was not.
func classify(n node, before *Pull, sameHead bool, headSince, now time.Time) (classified, bool) {
	out, ok := basic(n, RoleMine)
	if !ok {
		return out, false
	}
	t := countChecks(n)
	out.signature = t.signature
	out.Checks = &t.Checks
	out.unknown = n.Mergeable == "UNKNOWN" || n.State == "UNKNOWN"
	conflict := n.Mergeable == "CONFLICTING" || n.State == "DIRTY"
	clean := n.State == "CLEAN" || n.State == "HAS_HOOKS"
	mayMerge := slices.Contains([]string{"WRITE", "MAINTAIN", "ADMIN"}, n.Repository.Permission)
	changes := n.Decision == "CHANGES_REQUESTED" || slices.ContainsFunc(n.Reviews.Nodes, func(r reviewNode) bool { return r.State == "CHANGES_REQUESTED" })

	wait := func(reason string) { out.Group, out.Reason = GroupWaiting, reason }
	switch {
	case n.InQueue:
		wait(Queued)
	case t.Failed > 0:
		out.Group = GroupFailed
		if conflict {
			out.Notes = append(out.Notes, Conflict)
		}
		if n.State == "UNSTABLE" {
			out.Notes = append(out.Notes, NoteMergeable)
		}
	case t.Running > 0:
		out.Group = GroupRunning
	case t.Stopped > 0:
		out.Group = GroupFailed
	case t.Total == 0 && !headSince.IsZero() && now.Sub(headSince) < justPushed:
		wait(Checking)
	case n.IsDraft:
		wait(Draft)
	case conflict:
		wait(Conflict)
	case changes:
		wait(Changes)
	case !mayMerge && (clean || n.State == "UNSTABLE" || n.State == "BEHIND"):
		wait(Maintainer)
	case clean:
		out.Group = GroupReady
	case n.State == "BEHIND":
		wait(Behind)
	case n.State == "BLOCKED" && n.Decision == "REVIEW_REQUIRED":
		wait(Review)
	case n.State == "UNSTABLE":
		wait(Unstable)
	case n.State == "UNKNOWN" || n.State == "":
		// What was said before holds only while the checks are those it was said of.
		if before != nil && sameHead && before.Group != "" && before.Checks != nil && reflect.DeepEqual(*before.Checks, t.Checks) {
			out.Group, out.Reason = before.Group, before.Reason
		} else {
			wait(Checking)
		}
	default:
		wait(Blocked)
	}
	out.green = !n.IsDraft && !n.InQueue && n.AutoMerge == nil && t.Passed > 0 && t.Failed == 0 && t.Running == 0 && t.Stopped == 0 &&
		(out.Group == GroupReady || out.Group == GroupWaiting && out.Reason == Behind)
	return out, true
}

// basic is what any pull request shows, cleaned. It reports whether it can be shown at all.
func basic(n node, role string) (classified, bool) {
	out := classified{head: n.HeadOid}
	if !idShape.MatchString(n.ID) || n.Number < 1 || n.Repository.Name == "" {
		return out, false
	}
	out.Pull = Pull{
		ID: n.ID, Role: role, Repo: notifier.Plain(n.Repository.Name, maxName*2), Number: n.Number,
		Title: notifier.Plain(n.Title, maxTitle), URL: webURL(n.URL), Branch: notifier.Plain(n.HeadRef, maxName),
		Base: notifier.Plain(n.BaseRef, maxName), Draft: n.IsDraft, AutoMerge: n.AutoMerge != nil, UpdatedAt: n.UpdatedAt,
	}
	if n.Author != nil {
		out.Author = notifier.Plain(n.Author.Login, maxName)
	}
	return out, true
}

// webURL keeps an address that a page can link to: https, without a user in it.
func webURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(raw) > 2000 {
		return ""
	}
	return u.String()
}

type verdict int

const (
	passed verdict = iota
	failedCheck
	runningCheck
	stoppedCheck
)

func verdictOf(c contextNode) verdict {
	if c.Type == "StatusContext" {
		switch c.State {
		case "SUCCESS":
			return passed
		case "FAILURE", "ERROR":
			return failedCheck
		}
		return runningCheck
	}
	if c.Status != "COMPLETED" {
		return runningCheck
	}
	switch c.Conclusion {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return passed
	case "FAILURE", "TIMED_OUT", "STARTUP_FAILURE", "ACTION_REQUIRED":
		return failedCheck
	}
	return stoppedCheck
}

// newest keeps the latest run of each check: a commit holds older runs beside newer ones. One without
// a time counts as the newest.
func newest(all []contextNode) []contextNode {
	at := map[string]int{}
	var out []contextNode
	for _, c := range all {
		key := c.key()
		i, seen := at[key]
		switch {
		case !seen:
			at[key] = len(out)
			out = append(out, c)
		case newer(c.time(), out[i].time()):
			out[i] = c
		}
	}
	return out
}

func newer(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() && !b.IsZero()
	}
	return a.After(b)
}

// countChecks counts the checks of the head commit. With more of them than were read the newest run of
// each is not known, so that GitHub's own word for all of them decides.
func countChecks(n node) tally {
	var out tally
	if len(n.Commits.Nodes) == 0 {
		return out
	}
	rollup := n.Commits.Nodes[0].Commit.Rollup
	if rollup == nil {
		return out
	}
	read := slices.DeleteFunc(slices.Clone(rollup.Contexts.Nodes), func(c contextNode) bool { return c.Type == "" })
	all := newest(read)
	var words []string
	for _, c := range all {
		v := verdictOf(c)
		out.Total++
		switch v {
		case passed:
			out.Passed++
		case failedCheck:
			out.Failed++
			if len(out.Failures) < maxFailures {
				out.Failures = append(out.Failures, Check{Name: notifier.Plain(c.name(), maxName), URL: webURL(c.link())})
			}
		case runningCheck:
			out.Running++
		default:
			out.Stopped++
		}
		words = append(words, c.key()+"="+c.Status+c.State+c.Conclusion)
	}
	if rollup.Contexts.Total > maxContexts {
		out.More = true
		out.Total = rollup.Contexts.Total
		switch rollup.State {
		case "FAILURE", "ERROR":
			out.Failed = max(out.Failed, 1)
		case "PENDING", "EXPECTED":
			out.Failed, out.Stopped, out.Failures = 0, 0, nil
			out.Running = max(out.Running, 1)
		case "SUCCESS":
			out.Failed, out.Running, out.Stopped, out.Failures = 0, 0, 0, nil
			out.Passed = out.Total
		}
	}
	slices.Sort(words)
	out.signature = strings.Join(words, "\n")
	return out
}
