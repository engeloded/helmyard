package jiracloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/jira/jiratest"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/trackertest"
)

func newFake(t *testing.T) *jiratest.Fake {
	t.Helper()
	fake := jiratest.New(func(wrong string) { t.Error(wrong) })
	t.Cleanup(fake.Close)
	todo := func(ticket jiratest.Ticket) jiratest.Ticket {
		ticket.Status, ticket.Category, ticket.Priority = "To Do", "new", "Medium"
		if ticket.Type == "" {
			ticket.Type = "Task"
		}
		return ticket
	}
	fake.Put(
		todo(jiratest.Ticket{Key: "SHOP-1", Title: "Accounts", Type: "Epic", Level: 1}),
		todo(jiratest.Ticket{Key: "SHOP-2", Title: trackertest.PlainTitle, Text: trackertest.PlainText, Labels: []string{"web"}, Parent: "SHOP-1", Assignee: "Ann"}),
		todo(jiratest.Ticket{Key: "SHOP-3", Title: trackertest.NastyTitle}),
		todo(jiratest.Ticket{Key: "SHOP-4", Title: "Wait for it", BlockedBy: []string{"SHOP-2"}}),
		jiratest.Ticket{Key: "SHOP-5", Title: "Old", Type: "Task", Status: "Done", Category: "done"},
	)
	fake.Mine("SHOP-2")
	return fake
}

func newSource(t *testing.T, fake *jiratest.Fake, write bool) *Source {
	t.Helper()
	cache := jira.NewCache(jira.Options{
		Site: fake.URL, Email: jiratest.Email, JQL: "assignee = currentUser()", Transport: fake.Transport(), Timeout: 5 * time.Second,
		Token: func(context.Context) (string, error) { return jiratest.Token, nil }, Keys: func() ([]string, error) { return []string{"SHOP-2"}, nil },
		File: filepath.Join(t.TempDir(), "cache.json"),
	})
	return &Source{Cache: cache, Site: fake.URL, Projects: []string{"SHOP"}, Write: write}
}

func TestContract(t *testing.T) {
	trackertest.Run(t, func(t *testing.T) trackertest.World {
		fake := newFake(t)
		return trackertest.World{
			Source: cached{newSource(t, fake, true)}, ReadOnly: newSource(t, fake, false), Board: "SHOP",
			Keys: trackertest.Keys{Plain: "SHOP-2", Nasty: "SHOP-3", Waiting: "SHOP-4", Closed: "SHOP-5", Epic: "SHOP-1", Missing: "SHOP-99"},
			Samples: map[string]trackertest.Sample{
				tracker.FieldTitle: {To: "Mine", By: "Theirs"}, tracker.FieldStatus: {To: "Done", By: "In Progress"},
				tracker.FieldPriority: {To: "High", By: "Low"}, tracker.FieldLabels: {Add: "bug"},
			},
			New: map[string][]string{tracker.FieldType: {"Bug"}, tracker.FieldPriority: {"High"}, tracker.FieldLabels: {"bug", "web"}},
			Set: func(_ *testing.T, key, field, value string) {
				fake.Edit(key, func(ticket *jiratest.Ticket) {
					switch field {
					case tracker.FieldTitle:
						ticket.Title = value
					case tracker.FieldText:
						ticket.Text = value
					case tracker.FieldPriority:
						ticket.Priority = value
					case tracker.FieldStatus:
						i := slices.IndexFunc(jiratest.Statuses, func(s [2]string) bool { return s[0] == value })
						ticket.Status, ticket.Category = value, jiratest.Statuses[i][1]
					}
				})
			},
			Has: func(_ *testing.T, key, field string) string {
				has := fake.Ticket(key)
				return map[string]string{tracker.FieldTitle: has.Title, tracker.FieldText: has.Text, tracker.FieldPriority: has.Priority,
					tracker.FieldStatus: has.Status, tracker.FieldLabels: strings.Join(has.Labels, ",")}[field]
			},
			Writes:  fake.Writes,
			Drop:    func() { fake.NextWrite("drop") },
			Silence: func() { fake.NextWrite("silence") },
		}
	})
}

// cached has the cache read once before a name is asked for, as the daemon does in the background.
type cached struct{ *Source }

func (c cached) Home(board, key, folder string) (tracker.Home, bool) {
	c.Cache.Step(context.Background())
	return c.Source.Home(board, key, folder)
}

func TestMyTickets(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	s.Cache.Step(context.Background())
	l, err := tracker.Guard{Source: s}.List(context.Background(), mine, tracker.Query{})
	if err != nil || len(l.Items) != 2 || l.Items[0].Key != "SHOP-2" || l.Items[0].Parent != "SHOP-1" || !l.Items[1].IsEpic || l.FetchedAt == nil {
		t.Fatalf("%+v, %v", l, err)
	}
	boards, _ := s.Boards(context.Background())
	if b := boards[0]; b.ID != mine || b.Can.Create || b.Can.Closed || len(b.Statuses) != 1 || b.Statuses[0].Name != "To Do" {
		t.Errorf("my board is %+v", b)
	}
	if types, _ := boards[1].Field(tracker.FieldType); !slices.Equal(types.Values, []string{"Task", "Bug"}) {
		t.Errorf("types %q: one that asks for more, or a subtask, cannot be made here", types.Values)
	}
}

// A subtask stands below its story and that below its epic, also if only the subtask is mine.
func TestMySubtask(t *testing.T) {
	fake := newFake(t)
	fake.Put(jiratest.Ticket{Key: "SHOP-9", Title: "Piece", Type: "Sub-task", Level: -1, Status: "To Do", Category: "new", Parent: "SHOP-2"})
	fake.Mine("SHOP-9")
	s := newSource(t, fake, true)
	s.Cache.Step(context.Background())
	l, err := tracker.Guard{Source: s}.List(context.Background(), mine, tracker.Query{})
	var got []string
	for _, one := range l.Items {
		got = append(got, one.Key+"<"+one.Parent)
	}
	if err != nil || !slices.Equal(got, []string{"SHOP-9<SHOP-2", "SHOP-2<SHOP-1", "SHOP-1<"}) {
		t.Errorf("%q, %v", got, err)
	}
}

func TestAMoveThatAsksForMore(t *testing.T) {
	s := newSource(t, newFake(t), true)
	d, err := s.Read(context.Background(), "SHOP", "SHOP-2")
	if err != nil || slices.ContainsFunc(d.Moves, func(m tracker.Status) bool { return m.Name == "Released" }) {
		t.Fatalf("%+v, %v", d.Moves, err)
	}
	out, _ := s.Change(context.Background(), "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldStatus, From: "To Do", To: "Released"}}, nil)
	if out[0].Done || !strings.Contains(out[0].Error, "asks for more") {
		t.Errorf("%+v", out[0])
	}
}

func TestMayNotChange(t *testing.T) {
	fake := newFake(t)
	fake.ReadOnly(true)
	s := newSource(t, fake, true)
	boards, _ := s.Boards(context.Background())
	if b := boards[1]; b.Can.Create || b.Can.Comment || b.Can.Bulk != "" || b.WhyNot == "" {
		t.Errorf("%+v", b)
	}
	d, err := s.Read(context.Background(), mine, "SHOP-2")
	if err != nil || len(d.Editable) > 0 || len(d.Moves) > 0 || d.CanComment {
		t.Errorf("%+v, %v", d, err)
	}
}

// A login that Jira refuses is sent once, whoever asks, until the user asks for a new look.
func TestARefusedLoginIsNotSentAgain(t *testing.T) {
	fake := newFake(t)
	fake.Accept("another")
	s := newSource(t, fake, true)
	for range 3 {
		if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); tracker.As(err).Reason != tracker.Login {
			t.Fatalf("%v", err)
		}
		_, _ = s.Boards(context.Background())
		s.Cache.Step(context.Background())
	}
	if n := fake.Requests(); n != 1 {
		t.Errorf("a refused login was sent %d times", n)
	}
	fake.Accept(jiratest.Token)
	s.Cache.Retry()
	s.Cache.Step(context.Background())
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); err != nil {
		t.Errorf("after the login works again: %v", err)
	}
}

// A change that Jira took is not called done when the look at it fails, and the rest waits.
func TestAChangeThatCannotBeReadBack(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); err != nil {
		t.Fatal(err)
	}
	fake.NextWrite("limit")
	out, _ := s.Change(context.Background(), "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldLabels, Add: "bug"}, {Key: "SHOP-4", Field: tracker.FieldLabels, Add: "bug"}}, nil)
	if out[0].Done || !out[0].Unsure || out[1].Done || out[1].Unsure || !strings.HasPrefix(out[1].Error, "Not tried") || fake.Writes() != 1 {
		t.Errorf("%+v, %d writes", out, fake.Writes())
	}
	// Everybody waits now, also the refresh that the change asked for.
	before := fake.Requests()
	s.Cache.Step(context.Background())
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); tracker.As(err).Reason != tracker.Limited || fake.Requests() != before {
		t.Errorf("%v, %d requests", err, fake.Requests()-before)
	}
}

func TestANewTicketThatCannotBeReadBack(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	n := tracker.New{Fields: map[string][]string{"title": {"Fresh"}, "type": {"Task"}, "text": {"Long words"}}}
	fake.NextWrite("drop")
	if made, err := s.Create(context.Background(), "SHOP", n); err != nil || made.Ticket.Key != "SHOP-6" || !made.Unread {
		t.Errorf("%+v, %v", made, err)
	}
	if made, err := s.Create(context.Background(), "SHOP", n); err != nil || made.Unread || len(made.Lost) != 0 {
		t.Errorf("%+v, %v", made, err)
	}
}

// What arrives in part is not taken for the whole.
func TestATextThatArrivesInPart(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	n := tracker.New{Fields: map[string][]string{"title": {"Fresh"}, "type": {"Task"}, "text": {"Steps\nto take\n\nExpected *result*"}}}
	if made, err := s.Create(context.Background(), "SHOP", n); err != nil || len(made.Lost) != 0 {
		t.Errorf("%+v, %v", made, err)
	}
	fake.NextWrite("cut")
	if made, err := s.Create(context.Background(), "SHOP", n); err != nil || !slices.Equal(made.Lost, []string{"Description"}) {
		t.Errorf("%+v, %v", made, err)
	}
	fake.NextWrite("cut")
	if err := s.Comment(context.Background(), "SHOP", "SHOP-2", "Ship it\n\nafter review"); err == nil || !tracker.As(err).Unsure {
		t.Errorf("%v", err)
	}
}

func TestMoreLabelsThanAreShown(t *testing.T) {
	fake := newFake(t)
	many := []string{"\u26a0", "\u26a0\ufe0f"}
	for i := range 48 {
		many = append(many, fmt.Sprint("l", i))
	}
	fake.Edit("SHOP-2", func(ticket *jiratest.Ticket) { ticket.Labels = append(many, "bug") })
	l, err := newSource(t, fake, true).List(context.Background(), "SHOP", tracker.Query{})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l.Items, func(one tracker.Ticket) bool { return one.Key == "SHOP-2" })
	if one := l.Items[i]; !slices.Contains(one.More, tracker.FieldLabels) {
		t.Errorf("%d labels, more %q", len(one.Labels), one.More)
	}
}

// What is removed is the label that is there, and not the shorter one that is shown.
func TestALabelThatIsNotShownAsItIs(t *testing.T) {
	fake := newFake(t)
	fake.Edit("SHOP-2", func(ticket *jiratest.Ticket) { ticket.Labels = []string{"\u26a0\ufe0f", "web"} })
	s := newSource(t, fake, true)
	d, err := s.Read(context.Background(), "SHOP", "SHOP-2")
	if err != nil || d.Labels[0] != "\u26a0" {
		t.Fatalf("%q, %v", d.Labels, err)
	}
	// By now it is another one that looks the same: that one was never shown.
	out, _ := s.Change(context.Background(), "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldLabels, Remove: "\u26a0"}}, nil)
	if got := fake.Ticket("SHOP-2").Labels; !out[0].Done || len(got) != 2 || fake.Writes() != 0 {
		t.Errorf("%+v, %q", out[0], got)
	}
	out, _ = s.Change(context.Background(), "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldLabels, Remove: d.Names[tracker.FieldLabels]["\u26a0"]}}, nil)
	if got := fake.Ticket("SHOP-2").Labels; !out[0].Done || !slices.Equal(got, []string{"web"}) {
		t.Errorf("%+v, %q", out[0], got)
	}
}

// A change has the tickets read again, and never sends a refused login again.
func TestAChangeDoesNotRetryTheLogin(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	s.Cache.Step(context.Background())
	change := func() {
		_, _ = s.Change(context.Background(), mine, []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldLabels, Add: "bug"}}, nil)
	}
	change()
	s.Cache.Step(context.Background())
	if got := s.Cache.State().Issues["SHOP-2"].Labels; !slices.Contains(got, "bug") {
		t.Errorf("not read again: %q", got)
	}
	fake.Set(jiratest.Denied)
	change()
	before := fake.Requests()
	change()
	s.Cache.Step(context.Background())
	if n := fake.Requests() - before; n != 0 {
		t.Errorf("a refused login was sent %d times more", n)
	}
}

func TestALoginThatRanOut(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, false)
	if l, err := s.List(context.Background(), "SHOP", tracker.Query{}); err != nil || len(l.Items) != 4 {
		t.Fatalf("%+v, %v", l, err)
	}
	fake.Set(jiratest.Silent)
	l, err := s.List(context.Background(), "SHOP", tracker.Query{Fresh: true})
	if err != nil || len(l.Items) != 4 || l.Problem == nil || l.Problem.Reason != tracker.Login {
		t.Errorf("%+v, %v", l, err)
	}
}

func TestWaitsWhenJiraAsksTo(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); err != nil {
		t.Fatal(err)
	}
	fake.RetryAfter(60)
	fake.Set(jiratest.Limited)
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); tracker.As(err).Reason != tracker.Limited {
		t.Fatal(err)
	}
	fake.Set(jiratest.OK)
	before := fake.Requests()
	if _, err := s.Read(context.Background(), "SHOP", "SHOP-2"); tracker.As(err).Wait <= 0 {
		t.Errorf("%v", err)
	}
	if n := fake.Requests() - before; n != 0 {
		t.Errorf("%d requests while Jira wants none", n)
	}
}

func TestMarkdown(t *testing.T) {
	doc := `{"type":"doc","content":[
	 {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"A *star*"}]},
	 {"type":"paragraph","content":[{"type":"text","text":"bold ","marks":[{"type":"strong"}]},{"type":"text","text":"and"},{"type":"hardBreak"},
	  {"type":"text","text":"here","marks":[{"type":"link","attrs":{"href":"https://example.com/a"}}]},{"type":"text","text":"bad","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]},
	 {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},
	  {"type":"orderedList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"deep"}]}]}]}]}]},
	 {"type":"taskList","content":[{"type":"taskItem","attrs":{"state":"DONE"},"content":[{"type":"text","text":"did"}]}]},
	 {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a := ` + "```" + `"}]},
	 {"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"H"}]}]}]},
	  {"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"a|b"}]}]}]}]},
	 {"type":"mediaSingle","content":[{"type":"media","attrs":{}}]}]}`
	want := "## A \\*star\\*\n\n**bold** and  \n[here](<https://example.com/a>)bad\n\n- one\n\n  1. deep\n\n- [x] did\n\n````go\na := ```\n````\n\n" +
		"| H |\n| --- |\n| a\\|b |\n\n*(not shown here)*"
	if got := markdown(json.RawMessage(doc)); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if markdown(nil) != "" || markdown(json.RawMessage("null")) != "" || markdown(json.RawMessage("[")) != notShown {
		t.Error("no text, or one that cannot be read")
	}
	deep := strings.Repeat(`{"type":"blockquote","content":[`, 500) + strings.Repeat(`]}`, 500)
	if got := markdown(json.RawMessage(`{"type":"doc","content":[` + deep + `]}`)); !strings.Contains(got, notShown) {
		t.Errorf("a very deep text: %q", got)
	}
}

func keysOf(refs []tracker.Ref) (out []string) {
	for _, r := range refs {
		out = append(out, r.Key)
	}
	return out
}

// With only the named projects of Jira, a ticket of another one is not there, also by the key that it had before.
func TestOnlyTheTicketsOfTheProject(t *testing.T) {
	fake := newFake(t)
	fake.Put(jiratest.Ticket{Key: "OTHER-1", Title: "Theirs", Type: "Task"}, jiratest.Ticket{Key: "SHOP-90", Title: "Goes away", Type: "Task"})
	fake.Move("SHOP-90", "OTHER-90")
	fake.Put(jiratest.Ticket{Key: "SHOP-91", Title: "Ours", Type: "Task", Parent: "OTHER-1"}, jiratest.Ticket{Key: "OTHER-2", Title: "Theirs too", Type: "Task", Parent: "SHOP-1"})
	s := newSource(t, fake, true)
	ctx := context.Background()
	all, err := s.Read(ctx, "SHOP", "SHOP-1")
	if err != nil || !slices.Contains(keysOf(all.Members), "OTHER-2") {
		t.Fatalf("%+v, %v", all.Members, err)
	}
	ours := slices.DeleteFunc(keysOf(all.Members), func(key string) bool { return key == "OTHER-2" })
	s.Only = true
	s.Projects = append(s.Projects, "ALSO")
	if d, err := s.Read(ctx, "SHOP", "SHOP-91"); err != nil || d.Parent != "OTHER-1" || d.Epic != nil {
		t.Errorf("%+v, %v", d, err)
	}
	if d, err := s.Read(ctx, "SHOP", "SHOP-1"); err != nil || strings.Join(keysOf(d.Members), " ") != strings.Join(ours, " ") {
		t.Errorf("%+v, %v", d.Members, err)
	}
	if got := s.ticket(jira.Issue{Key: "SHOP-9", Links: []jira.Link{{Key: "OTHER-1", StatusCategory: "new"}, {Key: "SHOP-2", StatusCategory: "new"}}}); strings.Join(keysOf(got.BlockedBy), " ") != "SHOP-2" || !slices.Contains(got.More, tracker.FieldDepends) {
		t.Errorf("%+v", got)
	}
	if got := s.ticket(jira.Issue{Key: "SHOP-9", Links: []jira.Link{{Key: "OTHER-1", StatusCategory: "done"}}}); len(got.BlockedBy) != 0 || slices.Contains(got.More, tracker.FieldDepends) {
		t.Errorf("blocked by what is done: %+v", got)
	}
	if got := s.linked(jira.Link{Key: "OTHER-1", Title: "Theirs"}); got.Title != "" || got.Key != "OTHER-1" {
		t.Errorf("%+v", got)
	}
	if home, ok := s.Home("", "OTHER-1", ""); ok || home.Board != "" {
		t.Errorf("%+v", home)
	}
	for _, key := range []string{"OTHER-1", "SHOP-90"} {
		if d, err := s.Read(ctx, mine, key); err == nil {
			t.Errorf("%s: read %+v", key, d)
		}
		if out, err := s.Change(ctx, mine, []tracker.Change{{Key: key, Field: tracker.FieldTitle, From: "Goes away", To: "Mine"}}, nil); err != nil || out[0].Done || out[0].Error == "" {
			t.Errorf("%s: %+v, %v", key, out, err)
		}
		if err := s.Comment(ctx, mine, key, "x"); err == nil {
			t.Errorf("%s: commented", key)
		}
	}
}

// A token with scopes that lacks one is no refused login: what it may do goes on, and the words say what is missing.
func TestATokenThatLacksAScope(t *testing.T) {
	fake := newFake(t)
	fake.NoWriteScope(true)
	s := newSource(t, fake, true)
	ctx := context.Background()
	out, _ := s.Change(ctx, "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldLabels, Add: "bug"}}, nil)
	if out[0].Done || out[0].Unsure || !strings.Contains(out[0].Error, "lacks a right") {
		t.Errorf("%+v", out[0])
	}
	if _, err := s.Read(ctx, "SHOP", "SHOP-2"); err != nil {
		t.Errorf("reading after a refused write: %v", err)
	}
	s.Cache.Step(ctx)
	if state := s.Cache.State(); state.Problem != nil {
		t.Errorf("%+v", state.Problem)
	}
	fake.Set(jiratest.Scopeless)
	if _, err := s.Read(ctx, "SHOP", "SHOP-2"); tracker.As(err).Reason != tracker.Forbidden {
		t.Errorf("%v", err)
	}
	fake.Set(jiratest.OK)
	if _, err := s.Read(ctx, "SHOP", "SHOP-2"); err != nil {
		t.Errorf("the login was stopped: %v", err)
	}
}

// Jira's search is behind right after a write, and is asked to look the written tickets up again.
func TestAListRightAfterAWrite(t *testing.T) {
	fake := newFake(t)
	fake.Lag()
	s := newSource(t, fake, true)
	ctx := context.Background()
	s.Cache.Step(ctx)
	list := func() map[string]string {
		l, err := s.List(ctx, "SHOP", tracker.Query{})
		if err != nil {
			t.Fatal(err)
		}
		titles := map[string]string{}
		for _, one := range l.Items {
			titles[one.Key] = one.Title
		}
		return titles
	}
	list()
	if out, _ := s.Change(ctx, "SHOP", []tracker.Change{{Key: "SHOP-2", Field: tracker.FieldTitle, From: trackertest.PlainTitle, To: "New words"}}, nil); !out[0].Done {
		t.Fatalf("%+v", out[0])
	}
	if got := list()["SHOP-2"]; got != "New words" {
		t.Errorf("the project lists %q", got)
	}
	s.Cache.Step(ctx)
	if got := s.Cache.State().Issues["SHOP-2"].Title; got != "New words" {
		t.Errorf("my tickets have %q", got)
	}
	made, err := s.Create(ctx, "SHOP", tracker.New{Fields: map[string][]string{"title": {"Fresh"}, "type": {"Task"}}})
	if err != nil {
		t.Fatalf("%+v, %v", made, err)
	}
	list()
	if n := len(fake.Reconciled()); n != 2 {
		t.Errorf("%d numbers sent, want the changed and the new one", n)
	}
}

// What fails before anything was sent did not happen, and says so.
func TestAFailureBeforeSendingIsNotUnsure(t *testing.T) {
	ctx := context.Background()
	n := tracker.New{Fields: map[string][]string{"title": {"Fresh"}, "type": {"Task"}}}
	fake := newFake(t)
	s := newSource(t, fake, true)
	fake.Set(jiratest.Down)
	if _, err := s.Create(ctx, "SHOP", n); err == nil || tracker.As(err).Unsure {
		t.Errorf("a new ticket: %+v", err)
	}
	if err := s.Comment(ctx, "SHOP", "SHOP-2", "Hello"); err == nil || tracker.As(err).Unsure {
		t.Errorf("a comment: %+v", err)
	}
	fake.Set(jiratest.OK)
	fake.NextWrite("silence")
	if err := s.Comment(ctx, "SHOP", "SHOP-2", "Hello"); err == nil || !tracker.As(err).Unsure {
		t.Errorf("a comment without an answer: %+v", err)
	}
}

// With many projects one round may not be enough for all: what was read is kept, and the next goes on.
func TestTheProjectsThatAreMissingAreReadNext(t *testing.T) {
	fake := newFake(t)
	fake.Put(jiratest.Ticket{Key: "ALSO-1", Title: "Another", Type: "Task"})
	s := newSource(t, fake, false)
	s.Projects, s.roundFor = []string{"SHOP", "ALSO"}, 2*time.Second
	var asked atomic.Int32
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fake.OnPath("/project/ALSO", func(http.ResponseWriter) bool {
		if asked.Add(1) > 1 {
			return false
		}
		<-release // the first time it takes longer than the round
		return true
	})
	first := s.round(t)
	if first[1].Problem != "" || first[2].Problem != notYet {
		t.Fatalf("%q, %q", first[1].Problem, first[2].Problem)
	}
	before := fake.Counts()["/rest/api/3/project/SHOP"]
	second := s.round(t)
	if second[1].Problem != "" || second[2].Problem != "" {
		t.Errorf("%q, %q", second[1].Problem, second[2].Problem)
	}
	if n := fake.Counts()["/rest/api/3/project/SHOP"] - before; n != 0 {
		t.Errorf("the one that was read is asked %d times more", n)
	}
}

// An error of the priorities is theirs: the projects are asked all the same.
func TestPrioritiesThatCannotBeRead(t *testing.T) {
	fake := newFake(t)
	fake.OnPath("/priority", func(w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusInternalServerError)
		return true
	})
	s := newSource(t, fake, false)
	if boards := s.round(t); boards[1].Problem != "" || boards[1].Name != "Project SHOP" {
		t.Errorf("%+v", boards[1])
	}
}

// round has the boards read anew, and waits for all of it.
func (s *Source) round(t *testing.T) []tracker.Board {
	t.Helper()
	s.mu.Lock()
	s.tried = time.Time{}
	s.mu.Unlock()
	if _, err := s.Boards(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	reading := s.reading
	s.mu.Unlock()
	if reading != nil {
		<-reading
	}
	boards, err := s.Boards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return boards
}

// The form offers what some type has, and a field that the chosen one lacks is named.
func TestFieldsThatATypeHasNot(t *testing.T) {
	fake := newFake(t)
	fake.Without("1", "priority", "description")
	fake.Without("2", "description")
	s := newSource(t, fake, true)
	board := s.round(t)[1]
	for id, want := range map[string]bool{tracker.FieldPriority: true, tracker.FieldLabels: true, tracker.FieldText: false} {
		if f, _ := board.Field(id); f.New != want {
			t.Errorf("%s is offered: %v", id, f.New)
		}
	}
	_, err := s.Create(context.Background(), "SHOP", tracker.New{Fields: map[string][]string{"title": {"Fresh"}, "type": {"Task"}, "priority": {"High"}}})
	if err == nil || tracker.As(err).Reason != tracker.Invalid || !strings.Contains(err.Error(), "no field Priority") || fake.Writes() != 0 {
		t.Errorf("%v, %d writes", err, fake.Writes())
	}
}

func TestMoreTypesThanAreLookedAt(t *testing.T) {
	fake := newFake(t)
	fake.MoreTypes(25)
	s := newSource(t, fake, true)
	board := s.round(t)[1]
	if f, _ := board.Field(tracker.FieldType); len(f.Values) != 19 || !strings.Contains(board.WhyNot, "Not every ticket type") {
		t.Errorf("%d types, %q", len(f.Values), board.WhyNot)
	}
}

// Two statuses or priorities that only look the same are two, for the check of a newer change and for
// what is chosen.
func TestNamesThatLookTheSame(t *testing.T) {
	fake := newFake(t)
	s := newSource(t, fake, true)
	ctx := context.Background()
	change := func(field, from, to string) tracker.Outcome {
		out, err := s.Change(ctx, "SHOP", []tracker.Change{{Key: "SHOP-2", Field: field, From: from, To: to}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out[0]
	}
	// The user saw "To Do" and "Medium". By now it has others that read like that.
	fake.Edit("SHOP-2", func(ticket *jiratest.Ticket) { ticket.Status, ticket.Priority = "To  Do", "Medium\u200b" })
	for field, c := range map[string][2]string{tracker.FieldStatus: {"To Do", "Done"}, tracker.FieldPriority: {"Medium", "Low"}} {
		if out := change(field, c[0], c[1]); out.Conflict == nil || fake.Writes() != 0 {
			t.Errorf("%s: %+v", field, out)
		}
	}
	// With what the page is given now, the change goes through.
	d, err := s.Read(ctx, "SHOP", "SHOP-2")
	if err != nil {
		t.Fatal(err)
	}
	for field, to := range map[string]string{tracker.FieldStatus: "Done", tracker.FieldPriority: "Low"} {
		if out := change(field, d.Seen[field], to); !out.Done {
			t.Errorf("%s: %+v", field, out)
		}
	}
	fake.AlsoStatus("In  Progress")
	fake.AlsoPriority("High\u200b")
	writes := fake.Writes()
	for field, c := range map[string][2]string{tracker.FieldStatus: {"Done", "In Progress"}, tracker.FieldPriority: {"Low", "High"}} {
		if out := change(field, c[0], c[1]); out.Done || !strings.Contains(out.Error, "several") || fake.Writes() != writes {
			t.Errorf("%s: %+v", field, out)
		}
	}
}

func TestMoreTicketsInAnEpicThanAreRead(t *testing.T) {
	fake := newFake(t)
	for i := range 6 {
		fake.Put(jiratest.Ticket{Key: fmt.Sprint("SHOP-", 100+i), Title: "Part", Type: "Task", Parent: "SHOP-1"})
	}
	fake.PageSize(1) // five pages are read
	d, err := newSource(t, fake, true).Read(context.Background(), "SHOP", "SHOP-1")
	if err != nil || len(d.Members) != 5 || !slices.Contains(d.More, tracker.FieldMembers) {
		t.Errorf("%d members, more %q, %v", len(d.Members), d.More, err)
	}
}
