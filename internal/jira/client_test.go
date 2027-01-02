package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/jira/jiratest"
)

func newFake(t *testing.T) *jiratest.Fake {
	t.Helper()
	f := jiratest.New(func(what string) { t.Error(what) })
	t.Cleanup(f.Close)
	return f
}

func clientOf(f *jiratest.Fake) (*Client, Login) {
	return NewClient(f.URL, "", f.Transport(), 2*time.Second), NewLogin(jiratest.Email, jiratest.Token)
}

func keys(found []Issue) (out []string) {
	for _, i := range found {
		out = append(out, i.Key)
	}
	return out
}

func numbered(f *jiratest.Fake, n int) (out []string) {
	for i := range n {
		key := fmt.Sprintf("AB-%d", i+1)
		f.Put(jiratest.Ticket{Key: key, Title: "t", Type: "Task"})
		out = append(out, key)
	}
	return out
}

func TestSearchReadsEveryPageInOrder(t *testing.T) {
	f := newFake(t)
	all := numbered(f, 7)
	slices.Reverse(all)
	f.Mine(all...)
	f.PageSize(3)
	c, login := clientOf(f)
	found, truncated, err := c.Search(t.Context(), login, "order by x")
	if err != nil || truncated || !slices.Equal(keys(found), all) || f.JQL() != "order by x" {
		t.Fatal(keys(found), truncated, err, f.JQL())
	}
}

func TestSearchStopsAtFivePagesAndAtARepeatedToken(t *testing.T) {
	f := newFake(t)
	f.Mine(numbered(f, 12)...)
	f.PageSize(2)
	c, login := clientOf(f)
	found, truncated, err := c.Search(t.Context(), login, "q")
	if err != nil || !truncated || len(found) != 10 {
		t.Fatal(len(found), truncated, err)
	}
	f.Set(jiratest.Loop)
	before := f.Requests()
	if _, truncated, err = c.Search(t.Context(), login, "q"); err != nil || !truncated || f.Requests()-before != 2 {
		t.Fatal(truncated, err, f.Requests()-before)
	}
}

func TestFetchBatchesAndLeavesOutWhatIsNotThere(t *testing.T) {
	f := newFake(t)
	all := numbered(f, 150)
	f.Move("AB-2", "CD-9")
	c, login := clientOf(f)
	found, err := c.Fetch(t.Context(), login, append(all, "ZZ-1"))
	if err != nil || len(found) != 150 || !slices.Contains(keys(found), "CD-9") || slices.Contains(keys(found), "AB-2") {
		t.Fatal(len(found), err)
	}
	if b := f.Batches(); len(b) != 2 || len(b[0]) != 100 || len(b[1]) != 51 {
		t.Fatal(len(b))
	}
	if found, err := c.Fetch(t.Context(), login, nil); err != nil || found != nil || len(f.Batches()) != 2 {
		t.Fatal("asked for nothing")
	}
}

func TestEveryModeGivesItsReason(t *testing.T) {
	f := newFake(t)
	f.Mine(numbered(f, 1)...)
	c, login := clientOf(f)
	for mode, want := range map[jiratest.Mode]Reason{
		jiratest.Down: ReasonUnreachable, jiratest.Slow: ReasonTimeout, jiratest.Limited: ReasonRateLimited,
		jiratest.Denied: ReasonAuth, jiratest.Header: ReasonAuth, jiratest.Silent: ReasonAuth, jiratest.Refused: ReasonForbidden,
		jiratest.Scopeless: ReasonScope, jiratest.Broken: ReasonServerError, jiratest.Busy: ReasonServerError, jiratest.Redirect: ReasonBadAnswer,
		jiratest.HTML: ReasonBadAnswer, jiratest.BadJSON: ReasonBadAnswer, jiratest.Huge: ReasonBadAnswer,
	} {
		f.Set(mode)
		err := c.Myself(t.Context(), login)
		var e *Error
		if !errors.As(err, &e) || e.Reason != want {
			t.Errorf("%s: %v, want %s", mode, err, want)
		}
		f.Set(jiratest.OK)
	}
	if n := f.Counts()["redirected"]; n != 0 {
		t.Error("the redirect was followed", n)
	}
	if err := c.Myself(t.Context(), login); err != nil {
		t.Error(err)
	}
}

func TestAnEmptyListWithTheHeaderIsARefusal(t *testing.T) {
	f := newFake(t)
	c, login := clientOf(f)
	f.Set(jiratest.Header)
	var e *Error
	if _, _, err := c.Search(t.Context(), login, "q"); !errors.As(err, &e) || e.Reason != ReasonAuth {
		t.Fatal(err)
	}
	if _, err := c.Fetch(t.Context(), login, []string{"AB-1"}); !errors.As(err, &e) || e.Reason != ReasonAuth {
		t.Fatal(err)
	}
}

func TestBadQueryAndRetryAfter(t *testing.T) {
	f := newFake(t)
	c, login := clientOf(f)
	f.Set(jiratest.BadQuery)
	_, _, err := c.Search(t.Context(), login, "q")
	var e *Error
	if !errors.As(err, &e) || e.Reason != ReasonBadQuery || e.Message() != "Field 'nothing' does not exist." {
		t.Fatal(err)
	}
	f.RetryAfter(90)
	for _, mode := range []jiratest.Mode{jiratest.Limited, jiratest.Busy} {
		f.Set(mode)
		if err := c.Myself(t.Context(), login); !errors.As(err, &e) || e.RetryAfter != 90*time.Second {
			t.Fatal(mode, err, e.RetryAfter)
		}
	}
}

type capture func(*http.Request) (*http.Response, error)

func (c capture) RoundTrip(r *http.Request) (*http.Response, error) { return c(r) }

func TestACloudIDGoesThroughAtlassiansAddress(t *testing.T) {
	var asked string
	c := NewClient("https://site.example", "abc-123", capture(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.String()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}), 0)
	if err := c.Myself(context.Background(), NewLogin("a", "b")); err != nil || asked != "https://api.atlassian.com/ex/jira/abc-123/rest/api/3/myself" {
		t.Fatal(asked, err)
	}
}

func TestCleanAndCut(t *testing.T) {
	for in, want := range map[string]string{
		"  a\r\n\t b\u2028c  ":                "a b c",
		"ev\u202eil\u2066 \u200btext\x1b[31m": "evil text[31m",
		"x\U000E0041\U000E0042\ufe0f\u3164y":  "xy",
	} {
		if got := Clean(in, 200); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := Clean("ab cd", 3); got != "ab" {
		t.Errorf("%q", got)
	}
	var w []wireIssue
	labels := `"l"`
	for i := range 60 {
		labels += fmt.Sprintf(`,"l%d"`, i)
	}
	raw := `[{"key":"AB-1","fields":{"summary":"` + strings.Repeat("é", 600) + `","labels":[` + labels + `],"parent":{"key":"bad key"}}},{"key":"../x","fields":{}}]`
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		t.Fatal(err)
	}
	got := issues(w)
	if len(got) != 1 || len([]rune(got[0].Title)) != 500 || len(got[0].Labels) != 50 || !got[0].MoreLabels || got[0].Parent != "" {
		t.Fatal(got)
	}
}

func TestALoginPrintsNothingOfItself(t *testing.T) {
	login := NewLogin("who@example.com", "marker-token")
	held := struct{ a, b any }{login, &struct{ l Login }{login}}
	for _, text := range []string{fmt.Sprintf("%v %+v %#v %s", login, login, login, login), fmt.Sprintf("%v %+v %#v", held, held, held)} {
		if strings.Contains(text, "marker") || strings.Contains(text, "who@") || strings.Contains(text, "Basic") {
			t.Error(text)
		}
	}
}

func TestTheLatestWritesAreReconciled(t *testing.T) {
	c := NewClient("https://site.example", "", nil, 0)
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c.recent.now = func() time.Time { return now }
	for i := range 60 {
		c.Wrote(strconv.Itoa(i + 1))
	}
	c.Wrote("no number")
	c.Wrote("11") // written again, so it counts as new
	if got := c.reconcile(); len(got) != 50 || got[0] != 12 || got[49] != 11 {
		t.Errorf("%d: %v", len(got), got)
	}
	now = now.Add(writtenFor)
	if got := c.reconcile(); got != nil {
		t.Errorf("%v", got)
	}
}
