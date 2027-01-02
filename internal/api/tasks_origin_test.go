package api

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

func (r *rig) originOf(project string) string {
	r.t.Helper()
	p, err := r.server.cfg.Tickets.Named(project)
	r.check(err)
	return r.server.originOf(p)
}

// Every write of a ticket says where the page had it from, and nothing reaches a source that is another one now.
func TestAWriteForAnotherSourceIsRefused(t *testing.T) {
	source := waiting(tracker.Todo, tracker.Status{Name: "In Progress", State: tracker.Doing})
	r := newRigOf(t, startMoves, source)
	r.add("a")
	origin := r.originOf("AB")
	var told struct {
		Origin string `json:"origin"`
	}
	r.readInto("/api/tasks?project=AB", &told)
	if told.Origin != origin || len(origin) != 24 || strings.Contains(origin, "tracker") {
		t.Fatalf("origin %q, told %q", origin, told.Origin)
	}
	source.asked = 0
	// An empty one is what a page that sends none comes to.
	for _, old := range []string{"", "0123456789abcdef01234567"} {
		in := `{"origin":"` + old + `","project":"AB","board":"shop"`
		for _, w := range []struct{ method, path, body string }{
			{"POST", "/api/tasks/create", in + `,"fields":{}}`},
			{"POST", "/api/tasks/change", in + `,"changes":[]}`},
			{"POST", "/api/tasks/comment", in + `,"key":"AB-2","text":"hello"}`},
			{"POST", "/api/tasks/started", in + `,"key":"AB-2"}`},
			{"POST", "/api/tasks/apply", in + `,"code":"c"}`},
			{"PATCH", "/api/sessions/a", `{"ticket":` + in + `,"key":"AB-2"}}`},
		} {
			status, raw := r.call(w.method, w.path, w.body)
			if status != 409 || !strings.Contains(raw, `"reason":"elsewhere"`) {
				t.Errorf("%s %s: %d %s", w.path, old, status, raw)
			}
		}
	}
	if source.asked != 0 || len(source.changes) != 0 {
		t.Errorf("the source was asked %d times, changed %+v", source.asked, source.changes)
	}
}

// Another site, login or owner of repositories is another origin; more repositories of the same owner are not.
func TestTheOriginFollowsTheSource(t *testing.T) {
	of := func(tasks string) string {
		r := newRigFrom(t, func(string) string {
			return testAgents + "projects:\n  AB: {folder: /w/ab, tasks: " + tasks + "}\n"
		}, waiting(tracker.Todo), nil)
		return r.originOf("AB")
	}
	jira := func(site, email string) string {
		return of("{mode: jira, site: " + site + ", email: " + email + ", token: {env: HY_TEST_KEY}}")
	}
	one := jira("https://a.example", "me@a.example")
	if one != jira("https://a.example", "me@a.example") || one == jira("https://b.example", "me@a.example") || one == jira("https://a.example", "you@a.example") {
		t.Error("the origin of Jira does not follow its site and login")
	}
	hub := of("{mode: github, boards: [demo/one]}")
	if hub != of("{mode: github, boards: [demo/one, demo/two]}") || hub == of("{mode: github, boards: [other/one]}") {
		t.Error("the origin of GitHub does not follow the owners")
	}
}

// counted takes comments, and waits until it is let go.
type counted struct {
	*oneTicket
	mu       sync.Mutex
	comments int
	begun    chan struct{}
	let      chan struct{}
}

func (c *counted) Comment(context.Context, string, string, string) error {
	c.mu.Lock()
	c.comments++
	first := c.comments == 1
	c.mu.Unlock()
	if first {
		close(c.begun)
		<-c.let
	}
	return nil
}

func TestACommentThatComesAgainIsWrittenOnce(t *testing.T) {
	source := &counted{oneTicket: waiting(tracker.Todo), begun: make(chan struct{}), let: make(chan struct{})}
	source.board.Can.Comment, source.board.Can.Comments = true, true
	source.ticket.CanComment = true
	r := newRigOf(t, func(c string) string { return c }, source)
	send := func(id, text string) {
		r.golden("POST", "/api/tasks/comment", `{"project":"AB","board":"shop","key":"AB-2","text":"`+text+`","operation":"`+id+`"}`, 200, `{}`)
	}
	var both sync.WaitGroup
	both.Add(2)
	go func() { defer both.Done(); send("one", "hello") }()
	<-source.begun
	// The same while the first still runs.
	go func() { defer both.Done(); send("one", "hello") }()
	close(source.let)
	both.Wait()
	send("one", "hello")
	if source.comments != 1 {
		t.Fatalf("written %d times", source.comments)
	}
	send("two", "hello")
	send("two", "other words")
	if source.comments != 3 {
		t.Errorf("written %d times", source.comments)
	}
}

// homed says where a key is, which the prompt of an action asks.
type homed struct{ *oneTicket }

func (homed) Home(string, string, string) (tracker.Home, bool) { return tracker.Home{}, false }

// A session is not started from a ticket that the page read from another source. A script need not say where from.
func TestASessionFromAnotherSourceIsRefused(t *testing.T) {
	r := newRigOf(t, startMoves, homed{waiting(tracker.Todo)})
	for _, path := range []string{"/api/sessions", "/api/actions/build/prompt"} {
		body := `{"ticket_project":"AB","ticket_key":"AB-2","origin":"0123456789abcdef01234567"}`
		if status, raw := r.call("POST", path, body); status != 409 || !strings.Contains(raw, `"reason":"elsewhere"`) {
			t.Errorf("%s: %d %s", path, status, raw)
		}
		for _, origin := range []string{"", `,"origin":"` + r.originOf("AB") + `"`} {
			status, raw := r.call("POST", path, `{"ticket_project":"AB","ticket_key":"AB-2"`+origin+`}`)
			if strings.Contains(raw, `"reason":"elsewhere"`) || status >= 500 {
				t.Errorf("%s%s: %d %s", path, origin, status, raw)
			}
		}
	}
}

// replaced has boards that others can take the place of.
type replaced struct {
	*oneTicket
	places map[string]string
}

func (s *replaced) Places(context.Context) (map[string]string, error) { return s.places, nil }

// What happens to one board of a project refuses no write to another one.
func TestTheOriginFollowsTheBoard(t *testing.T) {
	source := &replaced{oneTicket: waiting(tracker.Todo), places: map[string]string{"shop": "a", "other": "b"}}
	source.board.Can.Comment = true
	source.ticket.CanComment = true
	r := newRigOf(t, startMoves, source)
	var told struct{ Boards []struct{ ID, Origin string } }
	r.readInto("/api/tasks?project=AB", &told)
	if len(told.Boards) != 1 || told.Boards[0].ID != "shop" || !strings.HasPrefix(told.Boards[0].Origin, r.originOf("AB")) {
		t.Fatalf("%+v", told)
	}
	read := told.Boards[0].Origin
	write := func() string {
		_, raw := r.call("POST", "/api/tasks/change", `{"project":"AB","board":"shop","changes":[],"origin":"`+read+`"}`)
		return raw
	}
	accepted := write()
	for _, c := range []struct {
		what   string
		places map[string]string
		reason string
	}{
		{"the other is replaced", map[string]string{"shop": "a", "other": "c"}, ""},
		{"the other cannot be read", map[string]string{"shop": "a"}, ""},
		{"one is added", map[string]string{"shop": "a", "other": "b", "new": "d"}, ""},
		{"it is replaced", map[string]string{"shop": "c", "other": "b"}, "elsewhere"},
		{"it cannot be read", map[string]string{"other": "b"}, "not_set_up"},
	} {
		source.places = c.places
		raw := write()
		if c.reason == "" && raw != accepted || c.reason != "" && !strings.Contains(raw, `"reason":"`+c.reason+`"`) {
			t.Errorf("%s: %s", c.what, raw)
		}
	}
}

// panics ends with a panic when it is asked where its boards are.
type panics struct{ *oneTicket }

func (panics) Places(context.Context) (map[string]string, error) { panic("a slip in the source") }

// The list of the projects asks no source, so one that hangs or panics neither ends the daemon nor holds up another one.
func TestTheProjectsAskNoSource(t *testing.T) {
	source := panics{waiting(tracker.Todo)}
	r := newRigFrom(t, func(string) string {
		return testAgents + "projects:\n  AB: {folder: /w/ab, tasks: {mode: builtin}}\n  CD: {folder: /w/cd, tasks: {mode: github, boards: [demo/one]}}\n"
	}, nil, map[string]tracker.Source{"AB": source, "CD": waiting(tracker.Todo)})
	var told struct {
		Projects []struct{ Name, Origin string }
	}
	r.readInto("/api/tasks/projects", &told)
	if len(told.Projects) != 2 || told.Projects[0].Origin != r.originOf("AB") || told.Projects[1].Origin != r.originOf("CD") || source.asked != 0 {
		t.Errorf("%+v, asked %d times", told.Projects, source.asked)
	}
}

// keptAt is a board with settings of its own, at a place.
type keptAt struct {
	*keeps
	places map[string]string
}

func (s *keptAt) Places(context.Context) (map[string]string, error) { return s.places, nil }

// A board whose settings cannot be read is repaired with them, from a page that read it before.
func TestSettingsOfABoardThatCannotBeReadAreSaved(t *testing.T) {
	source := &keptAt{places: map[string]string{"shop": "a"}, keeps: &keeps{}}
	r := newRigOf(t, startMoves, source)
	p, err := r.server.cfg.Tickets.Named("AB")
	r.check(err)
	origins, err := r.server.boardOrigins(context.Background(), p)
	r.check(err)
	body := settingsBody{inProject: inProject{Project: "AB", Board: "shop", Origin: origins("shop")}}
	for reason, places := range map[tracker.Reason]map[string]string{"": {}, tracker.Elsewhere: {"shop": "b"}} {
		source.places = places
		if _, err := r.server.writerOf(context.Background(), body); err == nil && reason != "" || err != nil && tracker.As(err).Reason != reason {
			t.Errorf("at %q: %v", places, err)
		}
	}
}
