package github

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/github/ghtest"
)

func one(t *testing.T, s *Source, c tracker.Change) tracker.Outcome {
	t.Helper()
	out, err := tracker.Guard{Source: s}.Change(context.Background(), repo, []tracker.Change{c}, nil)
	if err != nil {
		t.Fatalf("%+v: %v", c, err)
	}
	return out[0]
}

func (w *world) count() (requests, writes int) {
	w.update(func(g *ghtest.World) { requests, writes = g.Requests, g.Writes })
	return requests, writes
}

func TestShortKeysOfRelations(t *testing.T) {
	w := newWorld(t)
	s := w.source(true, repo)
	for _, c := range []tracker.Change{
		{Key: key("3"), Field: tracker.FieldDepends, Add: "#1"}, {Key: key("3"), Field: tracker.FieldMembers, Add: " 5 "},
		{Key: key("4"), Field: tracker.FieldParent, To: "DEMO/shop#3"},
	} {
		if o := one(t, s, c); !o.Done {
			t.Errorf("%+v: %+v", c, o)
		}
		// Once more is no error: it is as the user wants it.
		_, before := w.count()
		if o := one(t, s, c); !o.Done {
			t.Errorf("again: %+v", o)
		}
		if _, after := w.count(); after != before {
			t.Errorf("%+v was written twice", c)
		}
	}
	w.update(func(g *ghtest.World) {
		if g.Issue(key("3")).BlockedBy[0] != key("1") || g.Issue(key("5")).Parent != key("3") || g.Issue(key("4")).Parent != key("3") {
			t.Errorf("%+v", g.Issues)
		}
	})
}

func TestRelationsThatCannotBe(t *testing.T) {
	w := newWorld(t)
	s := w.source(true, repo)
	for name, c := range map[string]struct {
		tracker.Change
		says string
	}{
		"waits for itself": {tracker.Change{Key: key("2"), Field: tracker.FieldDepends, Add: "#2"}, "itself"},
		"holds itself":     {tracker.Change{Key: key("2"), Field: tracker.FieldParent, From: key("1"), To: "2"}, "itself"},
		"has a parent":     {tracker.Change{Key: key("3"), Field: tracker.FieldMembers, Add: key("2")}, "a part of " + key("1")},
		"a circle":         {tracker.Change{Key: key("2"), Field: tracker.FieldMembers, Add: key("1")}, "circle"},
		"a blocked circle": {tracker.Change{Key: key("2"), Field: tracker.FieldDepends, Add: key("4")}, "circle"},
		"no such issue":    {tracker.Change{Key: key("2"), Field: tracker.FieldDepends, Add: "#99"}, "no such issue"},
		"no key":           {tracker.Change{Key: key("2"), Field: tracker.FieldDepends, Add: "the other one"}, "owner/repo#12"},
	} {
		if o := one(t, s, c.Change); o.Done || o.Unsure || !strings.Contains(o.Error, c.says) {
			t.Errorf("%s: %+v", name, o)
		}
	}
	if o := one(t, s, tracker.Change{Key: key("2"), Field: tracker.FieldParent, To: key("3")}); o.Done || o.Conflict == nil || o.Conflict.Now != key("1") {
		t.Errorf("a parent that the user did not see: %+v", o)
	}
	w.update(func(g *ghtest.World) {
		if g.Issue(key("2")).Parent != key("1") || len(g.Issue(key("2")).BlockedBy) > 0 {
			t.Errorf("%+v", g.Issue(key("2")))
		}
	})
}

// The other end of a new relation is on a board or beside the issue. One that is there can go.
func TestRelationsToOtherRepositories(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Theirs"})
		g.Issue(key("3")).BlockedBy = []string{"demo/other#1"}
	})
	s := w.source(true, repo)
	ctx := context.Background()
	before, _ := w.count()
	for _, field := range []string{tracker.FieldDepends, tracker.FieldMembers, tracker.FieldParent} {
		c := tracker.Change{Key: key("2"), Field: field, Add: "demo/other#1"}
		if field == tracker.FieldParent {
			c.Add, c.To, c.From = "", c.Add, key("1")
		}
		if out, _ := s.Change(ctx, repo, []tracker.Change{c}, nil); out[0].Done || !strings.Contains(out[0].Error, `Add it to "boards"`) {
			t.Errorf("%s: %+v", field, out[0])
		}
	}
	if _, err := s.Create(ctx, repo, tracker.New{Fields: map[string][]string{"title": {"x"}, "parent": {"demo/other#1"}}}); err == nil || !strings.Contains(tracker.As(err).Message, "demo/other") {
		t.Errorf("a new issue: %v", err)
	}
	if after, _ := w.count(); after != before+1 { // the board's own id for the new issue
		t.Errorf("GitHub was asked %d times", after-before)
	}
	if o := one(t, s, tracker.Change{Key: key("3"), Field: tracker.FieldDepends, Remove: "demo/other#1"}); !o.Done {
		t.Errorf("one that is there: %+v", o)
	}
	if o := one(t, w.source(true, repo, "Demo/Other"), tracker.Change{Key: key("3"), Field: tracker.FieldDepends, Add: "demo/other#1"}); !o.Done {
		t.Errorf("another board: %+v", o)
	}
}

// What GitHub does not tell is not empty: nothing is written over it, and nothing is confirmed by it.
func TestRelationsThatCannotBeRead(t *testing.T) {
	for field, c := range map[string]tracker.Change{
		"parent":    {Key: key("2"), Field: tracker.FieldParent, From: key("1")},
		"milestone": {Key: key("2"), Field: fieldMilestone, From: "v1.0"},
		"blockedBy": {Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")},
		"subIssues": {Key: key("1"), Field: tracker.FieldMembers, Remove: key("2")},
	} {
		w := newWorld(t)
		s := w.source(true, repo)
		if _, err := s.Boards(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.update(func(g *ghtest.World) { g.Issue(key("2")).Milestone, g.Hole = "v1.0", field })
		if o := one(t, s, c); o.Done || o.Unsure || o.Error == "" {
			t.Errorf("%s before the change: %+v", field, o)
		}
		if _, writes := w.count(); writes != 0 {
			t.Errorf("%s: written blindly", field)
		}
		w.update(func(g *ghtest.World) { g.Hole, g.Next = "", "hole:"+field })
		if o := one(t, s, c); o.Done || !o.Unsure {
			t.Errorf("%s after the change: %+v", field, o)
		}
	}
}

func TestRelationsThatGitHubDropped(t *testing.T) {
	for _, c := range []tracker.Change{
		{Key: key("2"), Field: tracker.FieldParent, From: key("1"), To: key("3")}, {Key: key("2"), Field: tracker.FieldParent, From: key("1")},
		{Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")}, {Key: key("3"), Field: tracker.FieldMembers, Add: key("5")},
		{Key: key("2"), Field: fieldMilestone, To: "v1.0"},
	} {
		w := newWorld(t)
		w.update(func(g *ghtest.World) { g.Next = "drop" })
		if o := one(t, w.source(true, repo), c); o.Done || !strings.Contains(o.Error, "could not be confirmed") || o.Conflict == nil || o.Conflict.Field != c.Field {
			t.Errorf("%+v: %+v", c, o)
		}
	}
}

// An issue can wait for one that the login may not see. The others can be changed all the same.
func TestBlockersThatAreHidden(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Hidden = []string{key("5")}
		g.Issue(key("4")).BlockedBy = []string{key("5"), key("2")}
	})
	s := w.source(true, repo)
	if o := one(t, s, tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")}); !o.Done {
		t.Errorf("one that is shown: %+v", o)
	}
	if o := one(t, s, tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: key("5")}); o.Done || o.Error == "" {
		t.Errorf("one that is not: %+v", o)
	}
}

// Where not all is shown, the other issue tells whether a relation is gone, for both kinds.
func TestRemovalsBesideHiddenIssues(t *testing.T) {
	for _, c := range []tracker.Change{
		{Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")},
		{Key: key("1"), Field: tracker.FieldMembers, Remove: key("2")},
	} {
		world := func(next string) *world {
			w := newWorld(t)
			w.update(func(g *ghtest.World) {
				g.Hidden, g.Next = []string{key("5")}, next
				g.Issue(key("2")).Parent, g.Issue(key("5")).Parent = key("1"), key("1")
				g.Issue(key("4")).BlockedBy = []string{key("5"), key("2")}
			})
			return w
		}
		w := world("")
		s := w.source(true, repo)
		if o := one(t, s, c); !o.Done {
			t.Errorf("%s: %+v", c.Field, o)
		}
		_, before := w.count()
		if o := one(t, s, c); !o.Done {
			t.Errorf("%s, gone already: %+v", c.Field, o)
		}
		if _, writes := w.count(); writes != before {
			t.Errorf("%s: written for one that is gone", c.Field)
		}
		if o := one(t, world("drop").source(true, repo), c); o.Done || !strings.Contains(o.Error, "could not be confirmed") {
			t.Errorf("%s, dropped: %+v", c.Field, o)
		}
		// The reason that the look afterwards failed for is told, and ends the others.
		out, err := world("mode:limited").source(true, repo).Change(context.Background(), repo, []tracker.Change{c, c}, nil)
		if err != nil || len(out) != 2 {
			t.Fatalf("%s: %+v %v", c.Field, out, err)
		}
		if out[0].Done || !out[0].Unsure || !strings.Contains(out[0].Error, "2 minutes") || !strings.HasPrefix(out[1].Error, "Not tried.") {
			t.Errorf("%s, limited: %+v", c.Field, out)
		}
	}
}

// A limit that is met by the look before a removal is told, with nothing written and no doubt.
func TestALimitBeforeARemoval(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Hidden = []string{key("5")}
		g.Issue(key("4")).BlockedBy = []string{key("5")}
		g.Mode, g.ModeFrom = "limited", 3 // after the boards and the issue itself
	})
	c := tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")}
	if o := one(t, w.source(true, repo), c); o.Done || o.Unsure || !strings.Contains(o.Error, "2 minutes") {
		t.Errorf("%+v", o)
	}
	if requests, writes := w.count(); requests != 3 || writes != 0 {
		t.Errorf("%d requests, %d writes", requests, writes)
	}
}

// Of an issue in none of the project's repositories only the key and the address are told, wherever it is named.
func TestRelationsOutOfTheProject(t *testing.T) {
	const other = "demo/other#1"
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Secret plan", People: []string{"ann"}, Parent: key("3"), BlockedBy: []string{key("3")}})
		three := g.Issue(key("3"))
		three.Parent, three.BlockedBy = other, []string{other}
	})
	ctx := context.Background()
	for _, c := range []struct {
		repos []string
		told  bool
	}{{[]string{repo}, false}, {[]string{repo, "demo/other"}, true}} {
		s := w.source(true, c.repos...)
		d, err := s.Read(ctx, repo, key("3"))
		if err != nil || d.Epic == nil {
			t.Fatalf("%+v, %v", d, err)
		}
		l, err := s.List(ctx, repo, tracker.Query{})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(l.Items, func(i tracker.Ticket) bool { return i.Key == key("3") })
		names := w.source(true, c.repos...) // has read no list
		names.Home("", key("3"), "")
		names.askNames()
		home, _ := names.Home("", key("3"), "")
		for where, refs := range map[string][]tracker.Ref{
			"parent": {*d.Epic}, "sub-issues": d.Members, "blocked by": d.DependsOn, "blocks": d.Blocks, "waits": d.BlockedBy,
			"list": l.Items[at].BlockedBy, "group": {home.Epic}, "session": home.Ticket.BlockedBy,
		} {
			i := slices.IndexFunc(refs, func(r tracker.Ref) bool { return r.Key == other })
			if i < 0 || refs[i].URL == "" || (refs[i].Title != "") != c.told || (refs[i].Status != "") != c.told || (refs[i].State != "") != c.told {
				t.Errorf("%s with %q: %+v", where, c.repos, refs)
			}
		}
	}
}

func TestMilestonesOfManyRepositories(t *testing.T) {
	w := newWorld(t)
	s := tracker.Guard{Source: w.source(true, repo)}
	set := func(from, to string) tracker.Outcome {
		out, err := s.Change(context.Background(), mine, []tracker.Change{{Key: key("2"), Field: fieldMilestone, From: from, To: to}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out[0]
	}
	if o := set("", "V1.0"); !o.Done {
		t.Errorf("%+v", o)
	}
	if o := set("v1.0", "v9"); o.Done || !strings.Contains(o.Error, "no open milestone") {
		t.Errorf("one that there is not: %+v", o)
	}
	d, err := s.Read(context.Background(), mine, key("2"))
	if err != nil || !slices.Equal(d.Extra[fieldMilestone], []string{"v1.0"}) {
		t.Errorf("%+v, %v", d.Extra, err)
	}
}

// A milestone that was made a minute ago can be chosen once the user looks anew.
func TestAFreshLookAsksForTheBoardsToo(t *testing.T) {
	w := newWorld(t)
	s := w.source(true, repo)
	values := func() []string {
		boards, err := s.Boards(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		f, _ := boards[1].Field(fieldMilestone)
		return f.Values
	}
	values()
	w.update(func(g *ghtest.World) { g.Repos[0].Milestones = append(g.Repos[0].Milestones, "v3.0") })
	if slices.Contains(values(), "v3.0") {
		t.Error("the boards are asked for each time")
	}
	if _, err := s.List(context.Background(), repo, tracker.Query{Fresh: true}); err != nil || !slices.Contains(values(), "v3.0") {
		t.Errorf("%q, %v", values(), err)
	}
}

func TestRightsAreNamed(t *testing.T) {
	for mode, want := range map[string]string{"sso": messageSSO, "saml": messageSSO, "scope": messageScope, "partial": messageForbidden, "refused": messageLogin} {
		w := newWorld(t)
		w.update(func(g *ghtest.World) { g.Mode = mode })
		if _, err := w.source(true, repo).Read(context.Background(), repo, key("2")); err == nil || tracker.As(err).Message != want {
			t.Errorf("%s: %v", mode, err)
		}
	}
	has := http.Header{"X-Oauth-Scopes": {"gist, read:org"}, "X-Accepted-Oauth-Scopes": {"repo"}}
	c := &Client{Env: func() []string { return nil }}
	if err := c.statusError(http.StatusForbidden, has, nil, time.Now()); tracker.As(err).Message != messageScope {
		t.Errorf("%v", err)
	}
	has.Set("X-Oauth-Scopes", "repo")
	if err := c.statusError(http.StatusForbidden, has, nil, time.Now()); tracker.As(err).Message != messageForbidden {
		t.Errorf("%v", err)
	}
}

// gh takes GH_TOKEN before GITHUB_TOKEN, and an empty one is none.
func TestTheVariableOfTheLoginIsNamed(t *testing.T) {
	for env, want := range map[string]string{
		"":                             "gh auth login",
		"GH_TOKEN= GITHUB_TOKEN=":      "gh is not logged in",
		"GH_TOKEN= GITHUB_TOKEN=x":     "token in GITHUB_TOKEN",
		"GITHUB_TOKEN=x GH_TOKEN=made": "token in GH_TOKEN",
	} {
		c := &Client{Env: func() []string { return strings.Fields(env) }}
		got := tracker.As(c.statusError(http.StatusUnauthorized, nil, nil, time.Now())).Message
		if !strings.Contains(got, want) || strings.Contains(got, "made") {
			t.Errorf("%q: %q", env, got)
		}
	}
}

func TestHowLongToWait(t *testing.T) {
	for wait, want := range map[time.Duration]string{time.Second: "a minute", time.Minute: "a minute", 61 * time.Second: "2 minutes", time.Hour: "60 minutes"} {
		if got := limited(wait); !strings.Contains(got, "Try again in "+want+".") {
			t.Errorf("%s: %q", wait, got)
		}
	}
}

func TestShortKeysThatAreTakenAway(t *testing.T) {
	for _, short := range []string{"#2", "2", "DEMO/shop#2"} {
		w := newWorld(t)
		if o := one(t, w.source(true, repo), tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: short}); !o.Done {
			t.Errorf("%s: %+v", short, o)
		}
		w.update(func(g *ghtest.World) {
			if len(g.Issue(key("4")).BlockedBy) > 0 {
				t.Errorf("%s is still there", short)
			}
		})
	}
	if o := one(t, newWorld(t).source(true, repo), tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: "the other one"}); o.Done || !strings.Contains(o.Error, "owner/repo#12") {
		t.Errorf("no key: %+v", o)
	}
}

// Another entry went and the wanted one is only not shown: fewer entries alone confirm nothing.
func TestARemovalThatHidesTheEntry(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issue(key("4")).BlockedBy = []string{key("2"), key("3")}
		g.Hidden = []string{key("3")} // as many are hidden before as after
		g.Next = "other"
	})
	if o := one(t, w.source(true, repo), tracker.Change{Key: key("4"), Field: tracker.FieldDepends, Remove: key("2")}); o.Done || !o.Unsure {
		t.Errorf("%+v", o)
	}
}

// An issue that is made, and of which GitHub does not tell all, has lost nothing that is known.
func TestANewIssueThatIsToldInPart(t *testing.T) {
	for _, hole := range []string{"milestone", "parent", "labels"} {
		w := newWorld(t)
		s := w.source(true, repo)
		w.update(func(g *ghtest.World) { g.Next = "hole:" + hole })
		made, err := s.Create(context.Background(), repo, tracker.New{Fields: map[string][]string{"title": {"x"}, "labels": {"bug"}, "parent": {"#1"}, fieldMilestone: {"v1.0"}}})
		if err != nil || !made.Unread || len(made.Lost) > 0 || made.Ticket.Key == "" {
			t.Errorf("%s: %+v, %v", hole, made, err)
		}
	}
}

// throwaway says whether the live test may write to the repository, by its own name.
func throwaway(repo string) bool {
	_, name, _ := strings.Cut(repo, "/")
	return ValidRepo(repo) && strings.Contains(name, "throwaway")
}

func TestOnlyAThrowawayIsWrittenTo(t *testing.T) {
	for repo, want := range map[string]bool{"demo/shop-throwaway": true, "throwaway-team/production": false, "throwaway": false, "": false} {
		if throwaway(repo) != want {
			t.Errorf("%q: %v", repo, !want)
		}
	}
}

// GraphQL says of a limit with 200, and the headers say until when.
func TestALimitOfGraphQLWaitsAsTheHeadersSay(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) { g.Mode = "limited_later" })
	_, err := w.source(true, repo).Read(context.Background(), repo, key("2"))
	if e := tracker.As(err); e.Reason != tracker.Limited || e.Wait < 19*time.Minute || e.Wait > 20*time.Minute {
		t.Errorf("%+v", e)
	}
}
