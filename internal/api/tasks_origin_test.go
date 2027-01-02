package api

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// Every write of a ticket says where the page had it from, and nothing reaches a source that is another one now.
func TestAWriteForAnotherSourceIsRefused(t *testing.T) {
	source := waiting(tracker.Todo, tracker.Status{Name: "In Progress", State: tracker.Doing})
	r := newRigOf(t, startMoves, source)
	r.add("a")
	origin := r.server.originOf("AB")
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
			if status != 409 || !strings.Contains(raw, "somewhere else. Load the page again") {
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
		return r.server.originOf("AB")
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
