package jira

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/jira/jiratest"
)

type world struct {
	t     *testing.T
	f     *jiratest.Fake
	c     *Cache
	o     Options
	now   time.Time
	keys  []string
	token string
	reads int
	log   *bytes.Buffer
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, f: newFake(t), now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), token: jiratest.Token, log: &bytes.Buffer{}}
	log.SetOutput(w.log)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	w.f.Put(
		jiratest.Ticket{Key: "AB-1", Title: "epic", Type: "Initiative of ours", Level: 1},
		jiratest.Ticket{Key: "AB-2", Title: "story", Type: "Anything", Parent: "AB-1"},
		jiratest.Ticket{Key: "AB-3", Title: "sub", Type: "Piece", Level: -1, Parent: "AB-2"},
		jiratest.Ticket{Key: "CD-1", Title: "marker-title", Type: "Bug"},
	)
	w.f.Mine("CD-1")
	w.o = Options{
		Site: w.f.URL, Email: jiratest.Email, JQL: "mine", File: filepath.Join(t.TempDir(), "jira-cache.json"),
		Token:     func(context.Context) (string, error) { w.reads++; return w.token, nil },
		Keys:      func() ([]string, error) { return w.keys, nil },
		Transport: w.f.Transport(), Timeout: 200 * time.Millisecond,
		Now: func() time.Time { return w.now }, Jitter: func() float64 { return 0 },
	}
	w.c = NewCache(w.o)
	return w
}

func (w *world) after(d time.Duration) State {
	w.now = w.now.Add(d)
	w.c.Step(w.t.Context())
	return w.c.State()
}

func (w *world) mode(m jiratest.Mode) { w.f.Set(m) }

// quiet fails when a step after d sends anything.
func (w *world) quiet(d time.Duration) State {
	w.t.Helper()
	before := w.f.Requests()
	s := w.after(d)
	if n := w.f.Requests() - before; n != 0 {
		w.t.Errorf("after %s: %d requests", d, n)
	}
	return s
}

func reason(s State) Reason {
	if s.Problem == nil {
		return ""
	}
	return s.Problem.Reason
}

func describe(s State, key string) (title, epic, epicTitle string) {
	epic = s.EpicOf(key)
	return s.Issues[key].Title, epic, s.Issues[epic].Title
}

func TestSubtaskStoryEpic(t *testing.T) {
	w := newWorld(t)
	w.keys = []string{"AB-3", "ZZ-1", "not a key"}
	s := w.after(0)
	title, epic, epicTitle := describe(s, "AB-3")
	if reason(s) != "" || title != "sub" || epic != "AB-1" || epicTitle != "epic" {
		t.Fatal(reason(s), title, epic, epicTitle)
	}
	if s.EpicOf("AB-1") != "AB-1" || s.EpicOf("CD-1") != "" || !s.Missing["ZZ-1"] || !slices.Equal(s.Mine, []string{"CD-1"}) {
		t.Fatal(s.Data)
	}
	if b := w.f.Batches(); len(b) != 3 {
		t.Fatal("rounds", b)
	}
	// What no one refers to any more is dropped.
	w.keys = nil
	if s := w.after(refreshEvery); len(s.Issues) != 1 || len(s.Missing) != 0 {
		t.Fatal(s.Data)
	}
}

func TestOnlyTheNewest500KeysAreAsked(t *testing.T) {
	w := newWorld(t)
	w.keys = numbered(w.f, 620)
	w.after(0)
	n := 0
	for _, b := range w.f.Batches() {
		n += len(b)
	}
	if n != 500 {
		t.Fatal(n)
	}
}

func TestWhenItAsks(t *testing.T) {
	w := newWorld(t)
	w.after(0)
	w.quiet(time.Minute)
	if before := w.f.Requests(); w.after(4*time.Minute).Problem != nil || w.f.Requests() == before {
		t.Fatal("not after five minutes")
	}
	// A new key, two seconds later.
	w.keys = []string{"AB-2"}
	w.quiet(time.Second)
	w.quiet(time.Second)
	if s := w.after(time.Second); s.Issues["AB-2"].Key == "" {
		t.Fatal("the new key was not asked for")
	}
	w.quiet(10 * time.Second)
	// The page: only when the data is older than a minute.
	w.c.Open()
	w.quiet(0)
	w.quiet(time.Minute)
	w.c.Open()
	if before := w.f.Requests(); w.after(0).Problem != nil || w.f.Requests() == before {
		t.Fatal("not on opening")
	}
	// The button, at most every ten seconds.
	w.c.Retry()
	if !w.c.State().Refreshing {
		t.Error("not shown as refreshing")
	}
	w.after(0)
	w.c.Retry()
	w.quiet(9 * time.Second)
}

func TestAnErrorKeepsTheDataAndBacksOff(t *testing.T) {
	w := newWorld(t)
	first := w.after(0)
	w.mode(jiratest.Down)
	s := w.after(refreshEvery)
	since := s.Problem.Since
	if reason(s) != ReasonUnreachable || s.Issues["CD-1"].Key == "" || !s.FetchedAt.Equal(first.FetchedAt) || !s.Problem.RetryAt.Equal(w.now.Add(time.Minute)) {
		t.Fatal(s.Problem, s.Data)
	}
	for _, minutes := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		if at := w.c.State().Problem.RetryAt; at.Sub(w.now) != minutes*time.Minute {
			t.Fatalf("waits %s, want %dm", at.Sub(w.now), minutes)
		}
		w.quiet(minutes*time.Minute - time.Second)
		s = w.after(time.Second)
	}
	if !s.Problem.Since.Equal(since) || strings.Count(w.log.String(), "jira: unreachable") != 1 {
		t.Fatal(s.Problem.Since, w.log)
	}
	w.mode(jiratest.OK)
	if s = w.after(maxBackoff); s.Problem != nil || !s.FetchedAt.Equal(w.now) {
		t.Fatal(s.Problem)
	}
}

func TestNoRequestBeforeRetryAfterAlsoByButton(t *testing.T) {
	for _, mode := range []jiratest.Mode{jiratest.Limited, jiratest.Busy} {
		w := newWorld(t)
		w.f.RetryAfter(600)
		w.mode(mode)
		w.after(0)
		for range 5 {
			w.c.Retry()
			w.c.Open()
			w.keys = append(w.keys, "AB-2")
			w.quiet(time.Minute)
		}
		w.mode(jiratest.OK)
		if s := w.after(5 * time.Minute); s.Problem != nil {
			t.Fatal(mode, s.Problem)
		}
	}
	// Without the header the button still waits for a limit.
	w := newWorld(t)
	w.mode(jiratest.Limited)
	w.after(0)
	w.c.Retry()
	w.quiet(30 * time.Second)
}

func TestARefusedTokenIsSentOnce(t *testing.T) {
	w := newWorld(t)
	w.token = "wrong"
	s := w.after(0)
	if reason(s) != ReasonAuth || s.Problem.RetryAt != nil || w.f.Requests() != 1 {
		t.Fatal(s.Problem, w.f.Requests())
	}
	for range 4 {
		w.c.Open()
		w.quiet(fixedWait)
	}
	if w.reads != 5 {
		t.Error("not read again each five minutes:", w.reads)
	}
	// The button does send it, a changed one is sent by itself.
	w.c.Retry()
	before := w.f.Requests()
	w.after(0)
	if w.f.Requests() != before+1 {
		t.Fatal("button")
	}
	w.token = jiratest.Token
	if s := w.after(fixedWait); s.Problem != nil {
		t.Fatal(s.Problem)
	}
	// The token stays in memory until Jira refuses it.
	reads := w.reads
	w.after(refreshEvery)
	if w.reads != reads {
		t.Error("read again")
	}
}

func TestTokenThatCannotBeRead(t *testing.T) {
	w := newWorld(t)
	broken := errors.New("marker-cause")
	w.o.Token = func(context.Context) (string, error) { return "", broken }
	w.c = NewCache(w.o)
	s := w.after(0)
	if reason(s) != ReasonToken || w.f.Requests() != 0 || s.Problem.RetryAt.Sub(w.now) != fixedWait || strings.Contains(w.log.String()+s.Problem.Message, "marker") {
		t.Fatal(s.Problem)
	}
}

func TestForbidden(t *testing.T) {
	w := newWorld(t)
	w.mode(jiratest.Refused)
	if s := w.after(0); reason(s) != ReasonForbidden || s.Problem.RetryAt.Sub(w.now) != fixedWait {
		t.Fatal(s.Problem)
	}
}

func TestABadQueryStillLoadsTheTicketsOfSessions(t *testing.T) {
	w := newWorld(t)
	w.after(0)
	w.mode(jiratest.BadQuery)
	w.keys = []string{"AB-2"}
	s := w.after(refreshEvery)
	if reason(s) != ReasonBadQuery || s.Problem.Message != "Field 'nothing' does not exist." || s.Problem.RetryAt != nil {
		t.Fatal(s.Problem)
	}
	if !slices.Equal(s.Mine, []string{"CD-1"}) || s.Issues["CD-1"].Title == "" || s.Issues["AB-2"].Title == "" {
		t.Fatal(s.Data)
	}
	// The search is not repeated until the user asks.
	before := w.f.Counts()["/rest/api/3/search/jql"]
	w.after(refreshEvery)
	if n := w.f.Counts()["/rest/api/3/search/jql"]; n != before || reason(w.c.State()) != ReasonBadQuery {
		t.Fatal("searched again")
	}
	w.mode(jiratest.OK)
	w.c.Retry()
	if s := w.after(time.Second); s.Problem != nil || w.f.Counts()["/rest/api/3/search/jql"] != before+1 {
		t.Fatal(s.Problem)
	}
}

func TestABadQueryReadsASessionsTicketAnewThoughItWasMine(t *testing.T) {
	w := newWorld(t)
	w.f.Mine("CD-1", "AB-2")
	w.after(0)
	w.f.Put(jiratest.Ticket{Key: "CD-1", Title: "renamed", Type: "Bug"})
	w.mode(jiratest.BadQuery)
	w.keys = []string{"CD-1"}
	s := w.after(refreshEvery)
	if s.Issues["CD-1"].Title != "renamed" || s.Issues["AB-2"].Title != "story" || s.EpicOf("AB-2") != "AB-1" {
		t.Fatal(s.Data)
	}
}

func TestTheEmailIsScrubbedBeforeTheCutAndInAnyCase(t *testing.T) {
	w := newWorld(t)
	// The email, in capitals, lies across the cut.
	w.f.Refusal(strings.Repeat("x", maxDetail-8) + " " + strings.ToUpper(jiratest.Email))
	w.mode(jiratest.BadQuery)
	got := w.after(0).Problem.Message
	part := jiratest.Email[:5]
	if strings.Contains(strings.ToLower(got), strings.ToLower(part)) || len([]rune(got)) > maxDetail {
		t.Fatal(got)
	}
}

func TestOnlyALimitOrANamedWaitIsMarked(t *testing.T) {
	for _, c := range []struct {
		mode  jiratest.Mode
		retry int
		want  bool
	}{{jiratest.Limited, 0, true}, {jiratest.Busy, 600, true}, {jiratest.Busy, 0, false}, {jiratest.Down, 0, false}} {
		w := newWorld(t)
		w.f.RetryAfter(c.retry)
		w.mode(c.mode)
		if s := w.after(0); s.Problem.MustWait != c.want {
			t.Error(c.mode, c.retry, s.Problem)
		}
	}
}

func TestRestartWithJiraDownAndChangedConfig(t *testing.T) {
	w := newWorld(t)
	w.keys = []string{"AB-3"}
	w.after(0)
	info, err := os.Stat(w.o.File)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	raw, _ := os.ReadFile(w.o.File)
	if bytes.Contains(raw, []byte(jiratest.Token)) || bytes.Contains(raw, []byte(jiratest.Email)) {
		t.Fatal("secret in the file")
	}
	w.mode(jiratest.Down)
	w.c = NewCache(w.o)
	s := w.after(0)
	if _, epic, title := describe(s, "AB-3"); reason(s) != ReasonUnreachable || epic != "AB-1" || title != "epic" {
		t.Fatal(reason(s), s.Data)
	}
	for _, change := range []func(*Options){
		func(o *Options) { o.JQL = "other" }, func(o *Options) { o.Email = "b@example.com" }, func(o *Options) { o.Site = "https://b.example" },
	} {
		o := w.o
		change(&o)
		if s := NewCache(o).State(); len(s.Issues) != 0 || !s.FetchedAt.IsZero() {
			t.Fatal("kept", s.Data)
		}
	}
	if err := os.WriteFile(w.o.File, []byte(`{"hash": marker-content`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := NewCache(w.o).State(); len(s.Issues) != 0 || strings.Contains(w.log.String(), "marker-content") {
		t.Fatal(w.log)
	}
}

func TestNeitherTokenNorTitleIsPrintedOrLogged(t *testing.T) {
	w := newWorld(t)
	w.after(0)
	for _, m := range []jiratest.Mode{jiratest.Denied, jiratest.HTML, jiratest.BadQuery} {
		w.mode(m)
		w.c.Retry()
		w.after(time.Minute)
	}
	printed := fmt.Sprintf("%v %+v %#v", w.c, *w.c.client, w.c.held)
	for _, secret := range []string{jiratest.Token, jiratest.Email} {
		if strings.Contains(printed+w.log.String(), secret) {
			t.Error(secret, "in", printed, w.log)
		}
	}
	if strings.Contains(w.log.String(), "marker-title") {
		t.Error(w.log)
	}
}

func TestStepsDoNotHoldUpReaders(t *testing.T) {
	w := newWorld(t)
	w.o.Timeout = time.Minute
	w.c = NewCache(w.o)
	w.mode(jiratest.Slow)
	done := make(chan struct{})
	go func() { w.c.Step(context.Background()); close(done) }()
	for !w.c.State().Refreshing {
		time.Sleep(time.Millisecond)
	}
	w.c.Open()
	w.c.Retry()
	w.mode(jiratest.OK)
	<-done
}

// Five projects with one token that Jira refuses send it once, not five times: Atlassian locks accounts.
func TestARefusedLoginIsSharedBetweenCaches(t *testing.T) {
	w := newWorld(t)
	w.f.Accept("another")
	other := w.o
	other.File = filepath.Join(t.TempDir(), "other.json")
	second := NewCache(other)
	Share([]*Cache{w.c, second})
	w.c.Step(t.Context())
	second.Step(t.Context())
	asked := second.With(t.Context(), func(*Client, Login) error { return nil })
	if reason(second.State()) != ReasonAuth || asked == nil || w.f.Requests() != 1 {
		t.Fatalf("%+v, %v, %d requests", second.State().Problem, asked, w.f.Requests())
	}
	// Asked for a new look, one sends it; once it is accepted the others try it too.
	w.f.Accept(jiratest.Token)
	w.c.Retry()
	w.c.Step(t.Context())
	w.now = w.now.Add(10 * time.Minute)
	second.Step(t.Context())
	if reason(w.c.State()) != "" || reason(second.State()) != "" {
		t.Errorf("%+v, %+v", w.c.State().Problem, second.State().Problem)
	}
}

// Projects with one login on one site name to Jira's search what any of them wrote lately, at most 50 together.
func TestTheLatestWritesAreSharedBetweenCaches(t *testing.T) {
	w := newWorld(t)
	other := w.o
	other.File = filepath.Join(t.TempDir(), "other.json")
	second := NewCache(other)
	other.Email, other.File = "someone@else.example", filepath.Join(t.TempDir(), "third.json")
	third := NewCache(other)
	Share([]*Cache{w.c, second, third})
	var both sync.WaitGroup
	for _, c := range []*Cache{w.c, second} {
		both.Add(1)
		go func() {
			defer both.Done()
			for i := range 40 {
				c.client.Wrote(strconv.Itoa(1000 + i))
				c.client.reconcile()
			}
		}()
	}
	both.Wait()
	w.c.client.Wrote("7")
	second.Step(t.Context())
	if got := w.f.Reconciled(); len(got) == 0 || len(got) > maxReconcile || !slices.Contains(got, 7) {
		t.Errorf("the other cache named %v", got)
	}
	if got := third.client.reconcile(); got != nil {
		t.Errorf("another login names %v", got)
	}
}
