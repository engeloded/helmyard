package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/github/ghtest"
	"github.com/engeloded/sessionbay/internal/tracker/trackertest"
)

// fakeGH is built once, without the race detector, which takes long to start.
var fakeGH string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakegh")
	if err != nil {
		panic(err)
	}
	fakeGH = filepath.Join(dir, "gh")
	if out, err := exec.Command("go", "build", "-o", fakeGH, "./ghtest/fakegh").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const repo = "demo/shop"

func key(n string) string { return repo + "#" + n }

func issues() []*ghtest.Issue {
	return []*ghtest.Issue{
		{Repo: repo, Number: 1, Title: "Accounts", Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:01Z"},
		{Repo: repo, Number: 2, Title: trackertest.PlainTitle, Body: trackertest.PlainText, Labels: []string{"web"}, People: []string{"ann"}, Parent: key("1"), Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:02Z"},
		{Repo: repo, Number: 3, Title: trackertest.NastyTitle, Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:03Z"},
		{Repo: repo, Number: 4, Title: "Wait for it", BlockedBy: []string{key("2")}, Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:04Z"},
		{Repo: repo, Number: 5, Title: "Old", Closed: "COMPLETED", Created: "2026-01-01T00:00:00Z", Updated: "2026-01-01T00:00:05Z"},
	}
}

type world struct {
	file string
	t    *testing.T
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{file: filepath.Join(t.TempDir(), "world.json"), t: t}
	w.update(func(g *ghtest.World) {
		*g = ghtest.World{Login: "ann", Users: []string{"ann", "ben"}, Issues: issues(), Repos: []*ghtest.Repo{
			{Name: repo, Permission: "WRITE", Labels: []string{"bug", "web"}, Milestones: []string{"v1.0", "v2.0"}}, {Name: "demo/other", Permission: "READ", Labels: []string{"bug"}},
			{Name: "demo/old", Permission: "ADMIN", Archived: true}, {Name: "demo/none", Permission: "ADMIN", NoIssues: true},
		}}
	})
	t.Cleanup(func() {
		w.update(func(g *ghtest.World) {
			for _, wrong := range g.Wrong {
				t.Errorf("the fake gh was asked something wrong: %s", wrong)
			}
		})
	})
	return w
}

func (w *world) update(change func(g *ghtest.World)) {
	w.t.Helper()
	if err := ghtest.Update(w.file, change); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) source(write bool, repos ...string) *Source {
	return &Source{Repos: repos, Write: write, Client: &Client{
		Program: func() (string, error) { return fakeGH, nil }, Dir: w.t.TempDir(), Timeout: 20 * time.Second,
		Env: func() []string {
			return []string{ghtest.WorldEnv + "=" + w.file, "GH_DEBUG=api", "GH_REPO=other/other"}
		},
	}}
}

func TestContract(t *testing.T) {
	trackertest.Run(t, func(t *testing.T) trackertest.World {
		w := newWorld(t)
		return trackertest.World{
			Source: w.source(true, repo), ReadOnly: w.source(false, repo), Board: repo,
			Keys: trackertest.Keys{Plain: key("2"), Nasty: key("3"), Waiting: key("4"), Closed: key("5"), Epic: key("1"), Missing: key("99")},
			Samples: map[string]trackertest.Sample{
				tracker.FieldTitle: {To: "Mine", By: "Theirs"}, tracker.FieldText: {To: "My text", By: "Their text"}, tracker.FieldStatus: {To: completed, By: notPlanned},
				tracker.FieldLabels: {Add: "bug"}, tracker.FieldPeople: {Add: "ben"},
				fieldMilestone: {To: "v1.0", By: "v2.0"}, tracker.FieldParent: {To: key("5"), By: key("3")},
				tracker.FieldMembers: {Add: key("5")}, tracker.FieldDepends: {Add: key("3")},
			},
			New: map[string][]string{tracker.FieldLabels: {"bug", "web"}, tracker.FieldPeople: {"ben"}, fieldMilestone: {"v1.0"}, tracker.FieldParent: {key("1")}},
			Set: func(t *testing.T, key, field, value string) {
				w.update(func(g *ghtest.World) {
					i := g.Issue(key)
					switch field {
					case tracker.FieldTitle:
						g.Rename(i, value, "ben")
					case tracker.FieldText:
						i.Body = value
					case tracker.FieldStatus:
						i.Closed = map[string]string{open: "", completed: "COMPLETED", notPlanned: "NOT_PLANNED"}[value]
					case fieldMilestone:
						i.Milestone = value
					case tracker.FieldParent:
						i.Parent = value
					}
				})
			},
			Has: func(t *testing.T, key, field string) (has string) {
				w.update(func(g *ghtest.World) {
					i := g.Issue(key)
					var held []string
					for _, other := range g.Issues {
						if other.Parent == key {
							held = append(held, other.Key())
						}
					}
					has = map[string]string{tracker.FieldTitle: i.Title, tracker.FieldText: i.Body, tracker.FieldLabels: strings.Join(i.Labels, ","),
						fieldMilestone: i.Milestone, tracker.FieldParent: i.Parent, tracker.FieldMembers: strings.Join(held, ","), tracker.FieldDepends: strings.Join(i.BlockedBy, ","),
						tracker.FieldPeople: strings.Join(i.People, ","), tracker.FieldStatus: map[string]string{"": open, "COMPLETED": completed, "NOT_PLANNED": notPlanned}[i.Closed]}[field]
				})
				return has
			},
			Writes:  func() (n int) { w.update(func(g *ghtest.World) { n = g.Writes }); return n },
			Drop:    func() { w.update(func(g *ghtest.World) { g.Next = "drop" }) },
			Silence: func() { w.update(func(g *ghtest.World) { g.Next = "silence" }) },
		}
	})
}

func TestBoards(t *testing.T) {
	w := newWorld(t)
	boards, err := w.source(true, repo, "demo/other", "demo/old", "demo/none", "demo/gone").Boards(context.Background())
	if err != nil || len(boards) != 6 {
		t.Fatalf("%+v, %v", boards, err)
	}
	labels, _ := boards[1].Field(tracker.FieldLabels)
	if boards[0].ID != mine || boards[0].Can.Create || !slices.Equal(labels.Values, []string{"bug", "web"}) || !boards[1].Can.Create {
		t.Errorf("mine is %+v, and the repository %+v", boards[0], boards[1])
	}
	if title, _ := boards[2].Field(tracker.FieldTitle); !title.Change || title.Bulk || boards[2].Can.Bulk != "" || !boards[2].Can.Create || boards[2].WhyNot == "" {
		t.Errorf("a repository of others: %+v", boards[2])
	}
	if boards[3].Can.Create || boards[3].Can.Comment || boards[3].WhyNot == "" {
		t.Errorf("an archived one: %+v", boards[3])
	}
	if boards[4].Problem == "" || boards[5].Problem == "" {
		t.Errorf("without issues: %q, gone: %q", boards[4].Problem, boards[5].Problem)
	}
}

// GitHub can fail for a part of a question. What is missing then is not gone.
func TestHalfAnAnswer(t *testing.T) {
	for _, mode := range []string{"null", "holes"} {
		w := newWorld(t)
		w.update(func(g *ghtest.World) { g.Mode = mode })
		s := w.source(true, repo, "demo/other")
		boards, err := s.Boards(context.Background())
		if err != nil || boards[2].Problem != messageOwn || (boards[1].Problem == "") != (mode == "holes") {
			t.Errorf("%s: %+v, %v", mode, boards, err)
		}
		w.update(func(g *ghtest.World) { g.Mode = "" })
		if boards, err = s.Boards(context.Background()); err != nil || boards[1].Problem != "" || boards[2].Problem != "" {
			t.Errorf("%s: not asked again at once: %+v, %v", mode, boards, err)
		}
		if l, err := s.List(context.Background(), repo, tracker.Query{}); err != nil || len(l.Items) != 4 {
			t.Fatalf("%+v, %v", l, err)
		}
		w.update(func(g *ghtest.World) { g.Mode = mode })
		if l, err := s.List(context.Background(), repo, tracker.Query{Fresh: true}); err != nil || len(l.Items) != 4 || l.Problem == nil {
			t.Errorf("%s: %+v, %v", mode, l, err)
		}
		if _, err := s.Read(context.Background(), repo, key("2")); tracker.As(err).Reason != tracker.Broken {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestALabelThatIsNotShownAsItIs(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) { g.Issue(key("2")).Labels = []string{"\u26a0\ufe0f", "web"} })
	s := w.source(true, repo)
	remove := func(name string) tracker.Outcome {
		out, _ := s.Change(context.Background(), repo, []tracker.Change{{Key: key("2"), Field: tracker.FieldLabels, Remove: name}}, nil)
		return out[0]
	}
	d, err := s.Read(context.Background(), repo, key("2"))
	if err != nil || !slices.Equal(d.Labels, []string{"\u26a0", "web"}) {
		t.Fatalf("%q, %v", d.Labels, err)
	}
	if o := remove("\u26a0"); !o.Done {
		t.Errorf("one that only looks like it: %+v", o)
	}
	if o := remove(d.Names[tracker.FieldLabels]["\u26a0"]); !o.Done {
		t.Errorf("%+v", o)
	}
	if o := remove("never there"); !o.Done {
		t.Errorf("one that is not there: %+v", o)
	}
	w.update(func(g *ghtest.World) {
		if got := g.Issue(key("2")).Labels; !slices.Equal(got, []string{"web"}) || g.Writes != 1 {
			t.Errorf("%q, %d writes", got, g.Writes)
		}
	})
}

// Four spaces make code of a line, so they are no slip that can be lost.
func TestSpacesAtTheStartOfAText(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) { g.Issue(key("2")).Body, g.Next = "example", "drop" })
	out, _ := w.source(true, repo).Change(context.Background(), repo, []tracker.Change{{Key: key("2"), Field: tracker.FieldText, From: "example", To: "    example"}}, nil)
	if out[0].Done || !strings.Contains(out[0].Error, "could not be confirmed") {
		t.Errorf("%+v", out[0])
	}
}

// An end of a line that another system writes is no difference, and a tab is one.
func TestEndsOfATextAreCompared(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{{"a\r\nb\r\n", "a\nb", true}, {"    a\tb\t", "    a\tb", false}, {"a  ", "a", false}, {"    a", "a", false}} {
		if (ends(c.a) == ends(c.b)) != c.same {
			t.Errorf("%q and %q", c.a, c.b)
		}
	}
}

// Labels that did not come are not labels that are gone.
func TestLabelsThatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	s := w.source(true, repo)
	for _, c := range []tracker.Change{{Key: key("2"), Field: tracker.FieldLabels, Remove: "web"}, {Key: key("2"), Field: tracker.FieldLabels, Add: "bug"}} {
		w.update(func(g *ghtest.World) { g.NoLabels, g.Writes = true, 0 })
		if out, _ := s.Change(context.Background(), repo, []tracker.Change{c}, nil); out[0].Done || out[0].Unsure || out[0].Error == "" {
			t.Errorf("before the change: %+v", out[0])
		}
		w.update(func(g *ghtest.World) {
			if g.Writes != 0 {
				t.Errorf("%d writes", g.Writes)
			}
			g.NoLabels, g.Next = false, "no_labels"
		})
		if out, _ := s.Change(context.Background(), repo, []tracker.Change{c}, nil); out[0].Done || !out[0].Unsure {
			t.Errorf("after the change: %+v", out[0])
		}
	}
}

// An entry that GitHub could not read is null, and could be the very one that is looked for.
func TestALabelThatCouldNotBeRead(t *testing.T) {
	for raw, want := range map[string]bool{`{"nodes":[]}`: false, `{"nodes":[{"name":"web"}]}`: false, `{"nodes":[null]}`: true, `{"nodes":[{"name":"web"},null]}`: true, `{}`: true} {
		var n names
		if err := json.Unmarshal([]byte(raw), &n); err != nil || n.unread() != want {
			t.Errorf("%s: %v, %v", raw, n.unread(), err)
		}
	}
}

func TestACommentThatArrivesInPart(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) { g.Next = "cut" })
	if err := w.source(true, repo).Comment(context.Background(), repo, key("2"), "Ship only after review"); err == nil || !tracker.As(err).Unsure {
		t.Errorf("%v", err)
	}
}

func TestReferencesToAnotherRepository(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Theirs"})
		g.Issue(key("2")).BlockedBy = []string{"demo/other#1", key("3")}
	})
	s := w.source(false, repo)
	if d, err := s.Read(context.Background(), repo, key("2")); err != nil || !d.DependsOn[0].Away || d.DependsOn[0].URL == "" || d.DependsOn[1].Away || d.Epic.Away {
		t.Errorf("%+v, %v", d.DependsOn, err)
	}
	if d, err := s.Read(context.Background(), mine, key("2")); err != nil || !d.DependsOn[0].Away || d.DependsOn[1].Away {
		t.Errorf("%+v, %v", d.DependsOn, err)
	}
}

// exec copies with ReadFrom where a writer has one, past the bound.
func TestTheBoundHolds(t *testing.T) {
	out := &bounded{}
	if _, ok := any(out).(io.ReaderFrom); ok {
		t.Fatal("the buffer can be filled past the bound")
	}
	if n, err := io.Copy(out, strings.NewReader(strings.Repeat("x", maxAnswer+5))); err != nil || n != maxAnswer+5 || !out.over || out.kept.Len() > maxAnswer {
		t.Errorf("%d, %v, %d kept", n, err, out.kept.Len())
	}
}

func TestMine(t *testing.T) {
	w := newWorld(t)
	s := tracker.Guard{Source: w.source(true, repo)}
	l, err := s.List(context.Background(), mine, tracker.Query{})
	if err != nil || len(l.Items) != 1 || l.Items[0].Key != key("2") {
		t.Fatalf("my issues are %+v, %v", l, err)
	}
	if _, err := s.Create(context.Background(), mine, tracker.New{Fields: map[string][]string{"title": {"x"}}}); err == nil {
		t.Error("a new issue nowhere")
	}
}

func TestOthersRepository(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Theirs", People: []string{"ann"}})
	})
	s := tracker.Guard{Source: w.source(true, repo, "demo/other")}
	d, err := s.Read(context.Background(), mine, "demo/other#1")
	if err != nil || len(d.Editable) > 0 || len(d.Moves) > 0 {
		t.Fatalf("what I may not change is offered: %q, %+v, %v", d.Editable, d.Moves, err)
	}
	if !d.CanComment {
		t.Error("anybody may comment there")
	}
	if l, err := s.List(context.Background(), mine, tracker.Query{}); err != nil || l.Items[1].Key != "demo/other#1" || l.Items[1].CanGo == nil || len(l.Items[1].CanGo) != 0 || len(l.Items[0].CanGo) != 2 {
		t.Errorf("where they can go: %+v, %v", l.Items, err)
	}
	w.update(func(g *ghtest.World) { g.Issue("demo/other#1").Locked = true })
	if d, _ := s.Read(context.Background(), mine, "demo/other#1"); d.CanComment {
		t.Error("the conversation is locked")
	}
	out, err := s.Change(context.Background(), mine, []tracker.Change{{Key: "demo/other#1", Field: tracker.FieldTitle, From: "Theirs", To: "Mine"}}, nil)
	if err != nil || out[0].Done || out[0].Error == "" {
		t.Errorf("%+v, %v", out, err)
	}
}

// The repositories are those of the project: what is in others is none of its issues, also if it is mine.
func TestOnlyTheRepositoriesOfTheProject(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Theirs", People: []string{"ann"}})
	})
	ctx, s := context.Background(), w.source(true, repo)
	if l, err := s.List(ctx, mine, tracker.Query{}); err != nil || len(l.Items) != 1 || l.Items[0].Key != key("2") {
		t.Errorf("%+v, %v", l.Items, err)
	}
	before := 0
	w.update(func(g *ghtest.World) { before = g.Requests })
	if home, ok := s.Home("", "demo/other#1", ""); ok || home.Board != "" {
		t.Errorf("%+v", home)
	}
	s.askNames()
	if _, err := s.Read(ctx, mine, "demo/other#1"); tracker.As(err).Reason != tracker.NotFound {
		t.Error(err)
	}
	if out, err := s.Change(ctx, mine, []tracker.Change{{Key: "demo/other#1", Field: tracker.FieldTitle, From: "Theirs", To: "Mine"}}, nil); err != nil || out[0].Done {
		t.Errorf("%+v, %v", out, err)
	}
	if err := s.Comment(ctx, mine, "demo/other#1", "x"); err == nil {
		t.Error("commented")
	}
	w.update(func(g *ghtest.World) {
		if g.Requests != before {
			t.Errorf("GitHub was asked %d times about an issue of others", g.Requests-before)
		}
	})
}

func TestLostFieldsOfANewIssue(t *testing.T) {
	w := newWorld(t)
	made, err := w.source(true, "demo/other").Create(context.Background(), "demo/other", tracker.New{Fields: map[string][]string{"title": {"x"}, "labels": {"bug"}}})
	if err != nil || made.Ticket.Key != "demo/other#1" || !slices.Equal(made.Lost, []string{"Labels"}) {
		t.Errorf("%+v, %v", made, err)
	}
	if _, err := w.source(true, repo).Create(context.Background(), repo, tracker.New{Fields: map[string][]string{"title": {"x"}, "labels": {"new"}}}); tracker.As(err).Reason != tracker.Invalid {
		t.Errorf("a label that there is not: %v", err)
	}
}

func TestTrouble(t *testing.T) {
	for mode, want := range map[string]tracker.Reason{
		"logged_out": tracker.Login, "refused": tracker.Login, "limited": tracker.Limited, "limited_body": tracker.Limited, "forbidden": tracker.Forbidden,
		"broken": tracker.Broken, "html": tracker.Broken, "offline": tracker.Unreachable,
	} {
		t.Run(mode, func(t *testing.T) {
			w := newWorld(t)
			s := w.source(true, repo)
			if l, err := s.List(context.Background(), repo, tracker.Query{}); err != nil || len(l.Items) != 4 {
				t.Fatalf("%+v, %v", l, err)
			}
			w.update(func(g *ghtest.World) { g.Mode = mode })
			l, err := s.List(context.Background(), repo, tracker.Query{Fresh: true})
			if err != nil || len(l.Items) != 4 || l.Problem == nil || l.Problem.Reason != want || l.Problem.Message == "" {
				t.Errorf("%+v, %v", l, err)
			}
			if want == tracker.Limited && l.Problem.RetryAt == nil {
				t.Error("nothing says when to try again")
			}
			out, _ := s.Change(context.Background(), repo, []tracker.Change{{Key: key("2"), Field: tracker.FieldTitle, To: "x"}, {Key: key("4"), Field: tracker.FieldTitle, To: "x"}}, nil)
			if out[0].Done || out[1].Done || out[0].Error == "" || out[1].Error == "" {
				t.Errorf("%+v", out)
			}
		})
	}
	missing := &Client{Program: func() (string, error) { return "", os.ErrNotExist }}
	if err := missing.query(context.Background(), "", nil, nil); tracker.As(err).Reason != tracker.NotSetUp {
		t.Errorf("without gh: %v", err)
	}
	w := newWorld(t)
	w.update(func(g *ghtest.World) { g.Mode = "slow" })
	slow := w.source(true, repo)
	slow.Client.Timeout = 200 * time.Millisecond
	if _, err := slow.Read(context.Background(), repo, key("2")); tracker.As(err).Reason != tracker.Timeout {
		t.Errorf("too slow: %v", err)
	}
}

func TestPages(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		for n := 100; n < 620; n++ {
			g.Issues = append(g.Issues, &ghtest.Issue{Repo: repo, Number: n, Title: "One of many"})
		}
	})
	l, err := w.source(false, repo).List(context.Background(), repo, tracker.Query{})
	if err != nil || len(l.Items) != 500 || !l.Truncated {
		t.Errorf("%d issues, truncated %v, %v", len(l.Items), l.Truncated, err)
	}
}

func TestNamesOfSessions(t *testing.T) {
	w := newWorld(t)
	s := w.source(false, repo)
	if _, ok := s.Home("", key("2"), ""); ok {
		t.Fatal("known before it was asked for")
	}
	s.Home("", key("77"), "")
	s.askNames() // as the timer does
	home, ok := s.Home("", strings.ToLower(key("2")), "")
	if !ok || home.Ticket.Title != trackertest.PlainTitle || home.Epic.Title != "Accounts" || home.Board != repo {
		t.Errorf("%+v, %v", home, ok)
	}
	if home, ok := s.Home("", key("77"), ""); !ok || !home.Missing {
		t.Errorf("one that there is not: %+v, %v", home, ok)
	}
	w.update(func(g *ghtest.World) {
		if g.Requests != 1 {
			t.Errorf("%d requests for two names", g.Requests)
		}
	})
}

// An issue of the middle holds others and is no epic, and who waits for more than is told says so.
func TestThreeLevelsAndManyBlockers(t *testing.T) {
	w := newWorld(t)
	w.update(func(g *ghtest.World) {
		g.Issue(key("5")).Parent, g.Issue(key("3")).Parent = key("2"), key("2")
		g.Issues = append(g.Issues, &ghtest.Issue{Repo: "demo/other", Number: 1, Title: "Theirs"})
		blockers := []string{"demo/other#1"}
		for n := 100; n < 151; n++ {
			g.Issues = append(g.Issues, &ghtest.Issue{Repo: repo, Number: n, Title: "One of many"})
			blockers = append(blockers, key(strconv.Itoa(n)))
		}
		g.Issue(key("4")).BlockedBy = blockers
	})
	l, err := w.source(false, repo).List(context.Background(), repo, tracker.Query{})
	if err != nil {
		t.Fatal(err)
	}
	of := func(k string) tracker.Ticket {
		return l.Items[slices.IndexFunc(l.Items, func(one tracker.Ticket) bool { return one.Key == k })]
	}
	if top := of(key("1")); !top.IsEpic || *top.Parts != (tracker.Parts{Total: 1}) {
		t.Errorf("%+v, %+v", top, top.Parts)
	}
	if middle := of(key("2")); middle.IsEpic || *middle.Parts != (tracker.Parts{Total: 2, Closed: 1}) || len(middle.More) != 0 {
		t.Errorf("%+v, %+v", middle, middle.Parts)
	}
	if waits := of(key("4")); len(waits.BlockedBy) != 50 || !waits.BlockedBy[0].Away || waits.BlockedBy[1].Away || !slices.Equal(waits.More, []string{tracker.FieldDepends}) {
		t.Errorf("%+v, more %q", waits.BlockedBy, waits.More)
	}
}

// A list that GitHub cuts short says so.
func TestListsThatAreCutShort(t *testing.T) {
	w := newWorld(t)
	var milestones []string
	for i := range 101 {
		milestones = append(milestones, "m"+strconv.Itoa(i))
	}
	w.update(func(g *ghtest.World) {
		g.Repos[0].Milestones = milestones
		for i := range 51 {
			g.Issues = append(g.Issues, &ghtest.Issue{Repo: repo, Number: 100 + i, Title: "Waits", BlockedBy: []string{key("2")}})
		}
		for range 21 {
			g.Issue(key("2")).Edits = append(g.Issue(key("2")).Edits, "2026-01-02T00:00:00Z")
		}
	})
	s, ctx := tracker.Guard{Source: w.source(true, repo)}, context.Background()
	d, err := s.Read(ctx, repo, key("2"))
	if err != nil || len(d.Blocks) != 50 || !slices.Contains(d.More, tracker.MoreBlocks) {
		t.Errorf("%d blocks, more %q, %v", len(d.Blocks), d.More, err)
	}
	if h, err := s.History(ctx, repo, key("2")); err != nil || !h.Truncated {
		t.Errorf("%+v, %v", h.Truncated, err)
	}
	// One that is not among the hundred can be chosen all the same.
	out, err := s.Change(ctx, repo, []tracker.Change{{Key: key("2"), Field: fieldMilestone, To: "m100"}}, nil)
	if err != nil || !out[0].Done {
		t.Errorf("%+v, %v", out, err)
	}
}

// A repository that was renamed is still found by GraphQL and no longer by a search: the board says
// so, and nothing is written there, also while the boards that were read before are still in use.
func TestARenamedRepository(t *testing.T) {
	w := newWorld(t)
	s, ctx := w.source(true, repo), context.Background()
	if _, err := s.Boards(ctx); err != nil {
		t.Fatal(err)
	}
	w.update(func(g *ghtest.World) {
		g.Repos[0].Name, g.Repos[0].Was = "demo/store", repo
		for _, i := range g.Issues {
			i.Repo, i.Parent, i.BlockedBy = "demo/store", "", nil
		}
	})
	named := func(what, said string) {
		t.Helper()
		if !strings.Contains(said, "demo/store") {
			t.Errorf("%s: %q", what, said)
		}
	}
	_, err := s.Create(ctx, repo, tracker.New{Fields: map[string][]string{tracker.FieldTitle: {"Fresh"}}})
	named("a new issue", fmt.Sprint(err))
	named("a comment", fmt.Sprint(s.Comment(ctx, repo, key("2"), "Hello")))
	for _, c := range []tracker.Change{
		{Key: key("2"), Field: tracker.FieldTitle, From: trackertest.PlainTitle, To: "Mine"},
		{Key: key("2"), Field: tracker.FieldLabels, Add: "bug"},
		{Key: key("2"), Field: tracker.FieldDepends, Add: key("3")},
	} {
		out, _ := s.Change(ctx, mine, []tracker.Change{c}, nil)
		named(c.Field, out[0].Error)
	}
	w.update(func(g *ghtest.World) {
		if g.Writes != 0 {
			t.Errorf("%d writes", g.Writes)
		}
	})
	boards, err := w.source(true, repo).Boards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	named("the board", boards[1].Problem)
	named("my issues", boards[0].WhyNot)
	if boards[0].Problem != "" || boards[1].Can.Create {
		t.Errorf("%+v", boards)
	}
}
