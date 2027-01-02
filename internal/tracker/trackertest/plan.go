package trackertest

import (
	"context"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// plan looks at p, sees that this changed nothing, and applies it. ok is false where the board
// does not do such a thing, and refuses it.
func (s *suite) plan(t *testing.T, can bool, p tracker.Plan) (look tracker.Look, ok bool) {
	t.Helper()
	ctx := context.Background()
	before := s.listed(t, tracker.Query{})
	look, err := s.guard.Look(ctx, s.Board, p)
	if !can {
		if reason(err) != tracker.Unsupported {
			t.Errorf("a look at what the board cannot do: %v", err)
		}
		if _, err := s.guard.Apply(ctx, s.Board, p, "x"); reason(err) != tracker.Unsupported {
			t.Errorf("what the board cannot do: %v", err)
		}
		return look, false
	}
	if err != nil || look.Code == "" || look.Done || len(look.Problems) > 0 {
		t.Fatalf("Look = %+v, %v", look, err)
	}
	if late, err := s.guard.Apply(ctx, s.Board, p, "0000"); err != nil || late.Done || late.Code != look.Code {
		t.Errorf("the code of another look: %+v, %v", late, err)
	}
	after := s.listed(t, tracker.Query{})
	for key, ticket := range before {
		if now, there := after[key]; !there || now.Status != ticket.Status || now.Parent != ticket.Parent || len(after) != len(before) {
			t.Fatalf("looking changed %s: %+v", key, now)
		}
	}
	done, err := s.guard.Apply(ctx, s.Board, p, look.Code)
	if err != nil || !done.Done {
		t.Fatalf("Apply = %+v, %v", done, err)
	}
	return done, true
}

func (s *suite) refuses(t *testing.T, plans map[string]tracker.Plan) {
	t.Helper()
	for name, p := range plans {
		if _, err := s.guard.Look(context.Background(), s.Board, p); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func (s *suite) merge(t *testing.T) {
	done, ok := s.plan(t, s.board.Can.Merge, tracker.Plan{Merge: &tracker.Merge{Keys: []string{s.Keys.Nasty}, Into: s.Keys.Waiting}})
	if !ok {
		return
	}
	if len(done.Closed) != 1 || done.Closed[0].Key != s.Keys.Nasty || !slices.Equal(done.Closed[0].By, []string{s.Keys.Waiting}) {
		t.Errorf("closed: %+v", done.Closed)
	}
	gone := s.detail(t, s.Keys.Nasty)
	if !gone.State.Closed() || !slices.Equal(keys(gone.ReplacedBy), []string{s.Keys.Waiting}) {
		t.Errorf("the merged ticket is %s and leads to %+v", gone.Status, gone.ReplacedBy)
	}
	s.refuses(t, map[string]tracker.Plan{
		"nothing": {}, "no ticket": {Merge: &tracker.Merge{Into: s.Keys.Plain}}, "into itself": {Merge: &tracker.Merge{Keys: []string{s.Keys.Plain}, Into: s.Keys.Plain}},
		"a ticket that there is not": {Merge: &tracker.Merge{Keys: []string{s.Keys.Missing}, Into: s.Keys.Plain}},
		"two at once":                {Merge: &tracker.Merge{Keys: []string{s.Keys.Waiting}, Into: s.Keys.Plain}, Move: &tracker.Move{Keys: []string{s.Keys.Waiting}}},
	})
}

func (s *suite) split(t *testing.T) {
	parts := []tracker.Part{{Title: "First", Text: "One\n\n- `two`"}, {Title: "Second"}}
	done, ok := s.plan(t, s.board.Can.Split, tracker.Plan{Split: &tracker.Split{Key: s.Keys.Nasty, Original: tracker.SplitClose, Parts: parts}})
	if !ok {
		return
	}
	if len(done.Created) != 2 || done.Created[1].Title != "Second" {
		t.Fatalf("created: %+v", done.Created)
	}
	if gone := s.detail(t, s.Keys.Nasty); !gone.State.Closed() || !slices.Equal(keys(gone.ReplacedBy), keys(done.Created)) {
		t.Errorf("the split ticket is %s and leads to %+v", gone.Status, gone.ReplacedBy)
	}
	s.refuses(t, map[string]tracker.Plan{
		"one part": {Split: &tracker.Split{Key: s.Keys.Plain, Original: tracker.SplitClose, Parts: parts[:1]}}, "no title": {Split: &tracker.Split{Key: s.Keys.Plain, Original: tracker.SplitKeep, Parts: []tracker.Part{{Title: " "}}}},
		"another end": {Split: &tracker.Split{Key: s.Keys.Plain, Original: "x", Parts: parts}},
	})
	s.plan(t, true, tracker.Plan{Split: &tracker.Split{Key: done.Created[0].Key, Original: tracker.SplitKeep, Parts: parts[1:]}})
	if d := s.detail(t, done.Created[0].Key); d.State.Closed() {
		t.Errorf("the ticket that stays is %s", d.Status)
	}
}

func (s *suite) order(t *testing.T) {
	members := func(want ...string) {
		t.Helper()
		if got := keys(s.detail(t, s.Keys.Epic).Members); !slices.Equal(got, want) {
			t.Errorf("the epic holds %q, want %q", got, want)
		}
	}
	both := []string{s.Keys.Waiting, s.Keys.Nasty}
	if _, ok := s.plan(t, s.board.Can.Order, tracker.Plan{Move: &tracker.Move{Keys: both, To: s.Keys.Epic, Before: s.Keys.Plain}}); !ok {
		return
	}
	members(s.Keys.Waiting, s.Keys.Nasty, s.Keys.Plain)
	s.plan(t, true, tracker.Plan{Move: &tracker.Move{Keys: []string{s.Keys.Plain, s.Keys.Nasty, s.Keys.Waiting}, To: s.Keys.Epic}})
	members(s.Keys.Plain, s.Keys.Nasty, s.Keys.Waiting)
	s.plan(t, true, tracker.Plan{Move: &tracker.Move{Keys: both}})
	members(s.Keys.Plain)
	s.refuses(t, map[string]tracker.Plan{
		"into itself": {Move: &tracker.Move{Keys: []string{s.Keys.Epic}, To: s.Keys.Epic}}, "one twice": {Move: &tracker.Move{Keys: []string{s.Keys.Plain, s.Keys.Plain}}},
		"an order of nothing": {Move: &tracker.Move{Keys: []string{s.Keys.Plain}, Before: s.Keys.Nasty}},
	})
}
