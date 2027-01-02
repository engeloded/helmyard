//go:build githublive

package github

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// liveEnv names a repository that is there for this test only. See CONTRIBUTING.md.
const liveEnv = "SESSIONBAY_LIVE_GITHUB_REPO"

// live is real GitHub, asked with the user's gh past the adapter.
type live struct {
	repo string
	t    *testing.T
}

func (l live) gh(args ...string) []byte {
	l.t.Helper()
	out, err := exec.Command("gh", append([]string{"api", "--hostname", "github.com"}, args...)...).Output()
	if err != nil {
		l.t.Fatalf("gh api %s: %v", args[0], err)
	}
	return out
}

func (l live) get(path string, into any) {
	l.t.Helper()
	if err := json.Unmarshal(l.gh(path), into); err != nil {
		l.t.Fatal(err)
	}
}

func newLive(t *testing.T) live {
	l := live{repo: os.Getenv(liveEnv), t: t}
	if !throwaway(l.repo) {
		t.Fatalf("%s has to name a private repository with \"throwaway\" in its own name, not in its owner's", liveEnv)
	}
	var found struct {
		Name    string `json:"full_name"`
		Private bool   `json:"private"`
	}
	l.get("repos/"+l.repo, &found)
	if !found.Private || !strings.EqualFold(found.Name, l.repo) {
		t.Fatalf("%s is not private, or is called otherwise by now", l.repo)
	}
	return l
}

func liveSource(t *testing.T, repo string, env []string) *Source {
	return &Source{Repos: []string{repo}, Write: true, Client: &Client{
		Program: func() (string, error) { return exec.LookPath("gh") }, Env: func() []string { return env }, Dir: t.TempDir(),
	}}
}

// liveIssue is an issue as the REST API has it, which the adapter does not use.
type liveIssue struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	State  string `json:"state"`
	Reason string `json:"state_reason"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []actor `json:"assignees"`
	Comments  int     `json:"comments"`
	Milestone *struct {
		Title string `json:"title"`
	} `json:"milestone"`
}

func TestLive(t *testing.T) {
	l := newLive(t)
	ctx := context.Background()
	stamp := strconv.FormatInt(time.Now().Unix(), 36)
	tag, other := "made-up "+stamp, "made-up too "+stamp
	plan, odd := "Plan "+stamp, `Plan "two": a/b & (c) `+stamp
	for _, name := range []string{tag, other} {
		l.gh("repos/"+l.repo+"/labels", "-f", "name="+name)
	}
	for _, title := range []string{plan, odd} {
		l.gh("repos/"+l.repo+"/milestones", "-f", "title="+title)
	}
	var me actor
	l.get("user", &me)

	s := tracker.Guard{Source: liveSource(t, l.repo, os.Environ())}
	boards, err := s.Boards(ctx)
	if err != nil || boards[1].Problem != "" || boards[1].WhyNot != "" {
		t.Fatalf("%+v, %v", boards, err)
	}
	if f, _ := boards[1].Field(fieldMilestone); !slices.Contains(f.Values, plan) || !slices.Contains(f.Values, odd) {
		t.Errorf("the milestones are %q", f.Values)
	}

	var all []string
	create := func(title string, more map[string][]string) string {
		t.Helper()
		fields := map[string][]string{tracker.FieldTitle: {title}, tracker.FieldText: {"Made up.\n\n- `one`\n"}}
		for id, values := range more {
			fields[id] = values
		}
		made, err := s.Create(ctx, l.repo, tracker.New{Fields: fields})
		if err != nil || len(made.Lost) > 0 {
			t.Fatalf("Create: %+v, %v", made, err)
		}
		all = append(all, made.Ticket.Key)
		return made.Ticket.Key
	}
	path := func(key string) string { return "repos/" + strings.Replace(key, "#", "/issues/", 1) }
	t.Cleanup(func() {
		for _, key := range all {
			l.gh("-X", "PATCH", path(key), "-f", "state=closed", "-f", "state_reason=not_planned")
		}
	})
	issue := func(key string) (i liveIssue) { l.get(path(key), &i); return i }
	listed := func(key, what string) (out []string) {
		var found []struct {
			Number int `json:"number"`
		}
		l.get(path(key)+"/"+what, &found)
		for _, one := range found {
			out = append(out, l.repo+"#"+strconv.Itoa(one.Number))
		}
		return out
	}
	change := func(c tracker.Change) tracker.Outcome {
		t.Helper()
		out, err := s.Change(ctx, l.repo, []tracker.Change{c}, nil)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		return out[0]
	}
	do := func(c tracker.Change) {
		t.Helper()
		if o := change(c); !o.Done {
			t.Errorf("%+v: %+v", c, o)
		}
	}
	refused := func(c tracker.Change, says string) {
		t.Helper()
		if o := change(c); o.Done || o.Unsure || !strings.Contains(o.Error, says) {
			t.Errorf("%+v: %+v", c, o)
		}
	}

	top := create("Top "+stamp, nil)
	a := create("First "+stamp, map[string][]string{tracker.FieldLabels: {tag}, tracker.FieldPeople: {me.Login}, fieldMilestone: {plan}, tracker.FieldParent: {top}})
	b := create("Second "+stamp, nil)
	if i := issue(a); i.Milestone == nil || i.Milestone.Title != plan || len(i.Labels) != 1 || len(i.Assignees) != 1 || !slices.Contains(listed(top, "sub_issues"), a) {
		t.Errorf("the new issue is %+v", i)
	}

	do(tracker.Change{Key: a, Field: tracker.FieldTitle, From: "First " + stamp, To: "First, renamed " + stamp})
	if o := change(tracker.Change{Key: a, Field: tracker.FieldTitle, From: "First " + stamp, To: "Too late"}); o.Done || o.Conflict == nil {
		t.Errorf("a conflict: %+v", o)
	}
	d, err := s.Read(ctx, l.repo, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range boards[1].Fields {
		if f.Change && !slices.Contains(d.Editable, f.ID) {
			t.Errorf("%s cannot be changed", f.ID)
		}
	}
	do(tracker.Change{Key: a, Field: tracker.FieldText, From: d.Text, To: "Another text.\n\n```\n  two\n```"})
	do(tracker.Change{Key: a, Field: tracker.FieldLabels, Add: other})
	do(tracker.Change{Key: a, Field: tracker.FieldLabels, Remove: tag})
	do(tracker.Change{Key: a, Field: tracker.FieldPeople, Remove: me.Login})
	do(tracker.Change{Key: b, Field: tracker.FieldPeople, Add: me.Login})
	do(tracker.Change{Key: a, Field: fieldMilestone, From: plan, To: odd})
	if err := s.Comment(ctx, l.repo, a, "A made-up comment\n\nwith *two* lines"); err != nil {
		t.Errorf("Comment: %v", err)
	}
	if i := issue(a); i.Title != "First, renamed "+stamp || !strings.Contains(i.Body, "  two") || len(i.Labels) != 1 || i.Labels[0].Name != other || len(i.Assignees) != 0 ||
		i.Milestone == nil || i.Milestone.Title != odd || i.Comments != 1 {
		t.Errorf("after the changes: %+v", i)
	}
	do(tracker.Change{Key: a, Field: fieldMilestone, From: odd})
	if i := issue(a); i.Milestone != nil || len(issue(b).Assignees) != 1 {
		t.Errorf("the milestone is %+v", i.Milestone)
	}

	refused(tracker.Change{Key: b, Field: tracker.FieldMembers, Add: a}, "a part of "+top)
	refused(tracker.Change{Key: a, Field: tracker.FieldMembers, Add: top}, "circle")
	refused(tracker.Change{Key: a, Field: tracker.FieldMembers, Add: a}, "itself")
	refused(tracker.Change{Key: a, Field: tracker.FieldDepends, Add: "#9999999"}, "no such issue")
	do(tracker.Change{Key: a, Field: tracker.FieldParent, From: top, To: b})
	if !slices.Contains(listed(b, "sub_issues"), a) || len(listed(top, "sub_issues")) != 0 {
		t.Error("the parent is not the other one")
	}
	do(tracker.Change{Key: a, Field: tracker.FieldParent, From: b})
	do(tracker.Change{Key: top, Field: tracker.FieldMembers, Add: a})
	do(tracker.Change{Key: top, Field: tracker.FieldMembers, Add: a})
	do(tracker.Change{Key: top, Field: tracker.FieldMembers, Add: b})
	do(tracker.Change{Key: top, Field: tracker.FieldMembers, Remove: b})
	if got := listed(top, "sub_issues"); !slices.Equal(got, []string{a}) {
		t.Errorf("the sub-issues are %q", got)
	}
	do(tracker.Change{Key: a, Field: tracker.FieldDepends, Add: "#" + b[strings.Index(b, "#")+1:]})
	refused(tracker.Change{Key: b, Field: tracker.FieldDepends, Add: a}, "circle")
	if got := listed(a, "dependencies/blocked_by"); !slices.Equal(got, []string{b}) {
		t.Errorf("it waits for %q", got)
	}
	if d, err = s.Read(ctx, l.repo, a); err != nil || len(d.BlockedBy) != 1 || d.Parent != top || d.Epic == nil || len(d.Comments) != 1 {
		t.Errorf("read back: %+v, %v", d, err)
	}
	do(tracker.Change{Key: a, Field: tracker.FieldDepends, Remove: b})
	if got := listed(a, "dependencies/blocked_by"); len(got) != 0 {
		t.Errorf("it still waits for %q", got)
	}

	do(tracker.Change{Key: a, Field: tracker.FieldStatus, From: open, To: completed})
	if i := issue(a); i.State != "closed" || i.Reason != "completed" {
		t.Errorf("closed: %+v", i)
	}
	do(tracker.Change{Key: a, Field: tracker.FieldStatus, From: completed, To: open})
	do(tracker.Change{Key: a, Field: tracker.FieldStatus, From: open, To: notPlanned})
	if i := issue(a); i.Reason != "not_planned" {
		t.Errorf("not planned: %+v", i)
	}

	h, err := s.History(ctx, l.repo, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"Title", "Status", "Labels", "Assignees", "Description", nameMilestone, nameParent, nameDepends} {
		if !slices.ContainsFunc(h.Events, func(e tracker.Event) bool { return e.What == what }) {
			t.Errorf("the history has no %s: %+v", what, h.Events)
		}
	}
	if h, err = s.History(ctx, l.repo, top); err != nil || !slices.ContainsFunc(h.Events, func(e tracker.Event) bool { return e.What == nameMembers && e.To == a }) {
		t.Errorf("the history of the parent: %+v, %v", h.Events, err)
	}

	// GitHub's search learns of an issue after a while.
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(5 * time.Second) {
		found, err := s.List(ctx, l.repo, tracker.Query{Fresh: true})
		if err != nil || found.Problem != nil {
			t.Fatalf("List: %v, %+v", err, found.Problem)
		}
		if slices.ContainsFunc(found.Items, func(one tracker.Ticket) bool { return one.Key == top && one.Parts != nil }) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the list does not have the new issue")
		}
	}
}

// Nothing of these logins is the user's: gh gets an empty folder for its settings.
func TestLiveTrouble(t *testing.T) {
	l := newLive(t)
	plain := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"GH_TOKEN", "GITHUB_TOKEN", "GH_CONFIG_DIR", "HTTPS_PROXY", "https_proxy"}, name)
	})
	for name, c := range map[string]struct {
		env    []string
		reason tracker.Reason
		says   string
	}{
		"logged out":    {[]string{"GH_CONFIG_DIR=" + t.TempDir()}, tracker.Login, "gh auth login"},
		"a wrong token": {[]string{"GH_CONFIG_DIR=" + t.TempDir(), "GH_TOKEN=made-up"}, tracker.Login, "token in GH_TOKEN"},
		"offline":       {[]string{"HTTPS_PROXY=http://127.0.0.1:1"}, tracker.Unreachable, "connection"},
	} {
		s := liveSource(t, l.repo, slices.Concat(plain, c.env))
		if _, err := s.Read(context.Background(), l.repo, l.repo+"#1"); err == nil || tracker.As(err).Reason != c.reason || !strings.Contains(tracker.As(err).Message, c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s := liveSource(t, l.repo, plain)
	if _, err := s.Read(context.Background(), l.repo, l.repo+"#9999999"); tracker.As(err).Reason != tracker.NotFound {
		t.Errorf("no such issue: %v", err)
	}
	s.Repos = []string{fmt.Sprintf("%s-gone", l.repo)}
	if boards, err := s.Boards(context.Background()); err != nil || boards[1].Problem != messageNoRepo {
		t.Errorf("no such repository: %+v, %v", boards, err)
	}
	s.Repos = []string{l.repo}
	s.Client.Program = func() (string, error) { return "", os.ErrNotExist }
	if _, err := s.Read(context.Background(), l.repo, l.repo+"#1"); tracker.As(err).Reason != tracker.NotSetUp {
		t.Errorf("no gh: %v", err)
	}
}
