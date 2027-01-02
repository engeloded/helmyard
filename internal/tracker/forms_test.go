package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// office is a source with lists, forms and lookups of its own.
type office struct {
	Source
	board Board
	form  Form
	lost  []string
	fail  error
	calls int
	// unlisted has Boards fail too.
	unlisted bool
}

func (o *office) Boards(context.Context) ([]Board, error) {
	if o.unlisted {
		return nil, o.fail
	}
	return []Board{o.board}, nil
}

func (o *office) Read(context.Context, string, string) (Detail, error) { return Detail{}, o.fail }

func (o *office) History(context.Context, string, string) (History, error) { return History{}, o.fail }

func (o *office) Comment(context.Context, string, string, string) error { return o.fail }

func (o *office) Look(context.Context, string, Plan) (Look, error) { return Look{}, o.fail }

func (o *office) Apply(context.Context, string, Plan, string) (Look, error) { return Look{}, o.fail }

func (o *office) List(context.Context, string, Query) (Listing, error) {
	o.calls++
	return Listing{}, o.fail
}

func (o *office) Groups(context.Context, string, Query, string) ([]Group, error) {
	o.calls++
	return nil, o.fail
}

func (o *office) Change(_ context.Context, _ string, changes []Change, _ []string) ([]Outcome, error) {
	o.calls++
	return []Outcome{{Key: changes[0].Key, Fields: map[string]string{"size": "Not\nthis" + strings.Repeat("x", MaxReason), "empty": " "}}}, o.fail
}

func (o *office) Create(context.Context, string, New) (Made, error) {
	o.calls++
	return Made{Lost: o.lost}, o.fail
}

func (o *office) Form(context.Context, string, string) (Form, error) { return o.form, nil }

func (o *office) Find(context.Context, string, string, string, At) ([]Offer, error) {
	o.calls++
	return slices.Repeat([]Offer{{Value: "1", Label: "a\u202eb"}}, MaxOffers+1), nil
}

func newOffice() *office {
	return &office{board: Board{ID: "a", Can: Can{Create: true, Search: true, Ask: true, Own: true}, Fields: []Field{
		{ID: FieldTitle, Name: "Title", Kind: Line, New: true, Required: true}, {ID: FieldType, Name: "Type", Kind: Choice, Values: []string{"Bug"}, New: true, Required: true},
		{ID: FieldStatus, Name: "Status", Kind: Choice, Change: true, Bulk: true}, {ID: "size", Name: "Size", Kind: Choice, Options: []Offer{{Value: "1", Label: "Small"}}, Change: true},
		{ID: "parts", Name: "Parts", Kind: List, Options: []Offer{{Value: "7", Label: "Web"}}, Change: true}, {ID: "tags", Name: "Tags", Kind: List, Options: []Offer{{Value: "7", Label: "Web"}}, Free: true, Change: true},
		{ID: "due", Name: "Due", Kind: Date, Change: true}, {ID: "points", Name: "Points", Kind: Number, Change: true},
		{ID: "owner", Name: "Owner", Kind: Person, Change: true, Find: true},
		{ID: "reviewer", Name: "Reviewer", Kind: Person, Options: []Offer{{Value: "u1", Label: "Ann"}}, Change: true}, {ID: "helpers", Name: "Helpers", Kind: People, Options: []Offer{{Value: "u1", Label: "Ann"}}, Change: true}, {ID: "watchers", Name: "Watchers", Kind: People, Change: true},
	}, Lists: &Lists{Sorts: []SortBy{{ID: "urgent", Name: "Urgent"}, {ID: "due", Name: "Due", Flip: true}}, Tree: true, Groups: []string{"status"}, Filters: []Filter{
		{ID: "status", Name: "Status"}, {ID: FieldLabels, Name: "Labels", Every: true, None: true, Find: true},
	}}}}
}

func TestTheGuardHoldsAQueryToTheLists(t *testing.T) {
	top := ""
	long := slices.Repeat([]string{"k"}, MaxOnly+1)
	for name, c := range map[string]struct {
		q    Query
		want Reason
	}{
		"all that is declared":  {Query{Text: "x", Sort: "urgent", Where: map[string][]string{"status": {"Todo"}, "labels:area": {"area: web", ""}}, Every: []string{"labels:area"}, Only: []string{"k"}, After: "x", Limit: MaxPage}, ""},
		"the tree":              {Query{Under: &top, Sort: "urgent"}, ""},
		"another filter":        {Query{Where: map[string][]string{"type": {"Bug"}}}, Unsupported},
		"another sort":          {Query{Sort: "newest"}, Unsupported},
		"none of a status":      {Query{Where: map[string][]string{"status": {""}}}, Unsupported},
		"all of a status":       {Query{Where: map[string][]string{"status": {"Todo"}}, Every: []string{"status"}}, Unsupported},
		"all of nothing":        {Query{Every: []string{"labels"}}, Unsupported},
		"the tree, filtered":    {Query{Under: &top, Text: "x"}, Unsupported},
		"too long a page":       {Query{Limit: MaxPage + 1}, Invalid},
		"too many keys":         {Query{Only: long}, Invalid},
		"an empty key":          {Query{Only: []string{""}}, Invalid},
		"no values":             {Query{Where: map[string][]string{"status": {}}}, Invalid},
		"a negative page":       {Query{Limit: -1}, Invalid},
		"a place without end":   {Query{After: strings.Repeat("x", maxAfter+1)}, Invalid},
		"a filter of two lines": {Query{Where: map[string][]string{"labels:x\nis:closed": {"x"}}}, Unsupported},
		"no prefix":             {Query{Where: map[string][]string{"labels:": {"x"}}}, Unsupported},
		"a long filter":         {Query{Where: map[string][]string{"labels:" + strings.Repeat("x", MaxWord): {"x"}}}, Unsupported},
		"a value of two lines":  {Query{Where: map[string][]string{"status": {"a\nb"}}}, Invalid},
	} {
		o := newOffice()
		_, err := Guard{o}.List(context.Background(), "a", c.q)
		if c.want == "" && (err != nil || o.calls != 1) || c.want != "" && (err == nil || As(err).Reason != c.want || o.calls != 0) {
			t.Errorf("%s: %v, %d calls", name, err, o.calls)
		}
	}
	o := newOffice()
	g := Guard{o}
	if _, err := g.Groups(context.Background(), "a", Query{}, "status"); err != nil || o.calls != 1 {
		t.Errorf("groups: %v", err)
	}
	if _, err := g.Groups(context.Background(), "a", Query{}, "labels"); err == nil || o.calls != 1 {
		t.Errorf("groups that are not declared: %v", err)
	}
	if _, err := g.Groups(context.Background(), "a", Query{Where: map[string][]string{"type": {"Bug"}}}, "status"); err == nil || o.calls != 1 {
		t.Errorf("groups of a query that is not declared: %v", err)
	}
	o.board.Lists.Groups = []string{"state"}
	if _, err := g.Groups(context.Background(), "a", Query{}, "state"); err == nil || As(err).Reason != Unsupported || o.calls != 1 {
		t.Errorf("groups whose tickets cannot be listed: %v", err)
	}
}

func many(n int) map[string]Given {
	out := map[string]Given{}
	for i := range n {
		out[fmt.Sprint("f", i)] = Given{To: []string{}}
	}
	return out
}

func TestTheGuardHoldsWhatIsNewInAChange(t *testing.T) {
	move := func(given Given) Change {
		return Change{Key: "k", Field: FieldStatus, Move: "1", With: map[string]Given{"resolution": given}}
	}
	for name, c := range map[string]struct {
		change Change
		want   Reason
	}{
		"an option":               {Change{Field: "size", To: "1"}, ""},
		"its words":               {Change{Field: "size", To: "Small"}, Invalid},
		"no option":               {Change{Field: "size"}, ""},
		"an entry of an option":   {Change{Field: "parts", Add: "7"}, ""},
		"outside a closed list":   {Change{Field: "parts", Add: "web"}, Invalid},
		"outside a free one":      {Change{Field: "tags", Add: "web"}, ""},
		"a date":                  {Change{Field: "due", To: "2030-02-28"}, ""},
		"no such day":             {Change{Field: "due", To: "2030-02-30"}, Invalid},
		"a number":                {Change{Field: "points", To: "-1.5"}, ""},
		"no number":               {Change{Field: "points", To: "1e3"}, Invalid},
		"a person":                {Change{Field: "owner", To: "abc"}, ""},
		"one more person":         {Change{Field: "watchers", Add: "abc"}, ""},
		"all persons at once":     {Change{Field: "watchers", To: "abc"}, Invalid},
		"a move":                  {Change{Field: FieldStatus, Move: "1", To: "Done"}, ""},
		"with a value":            {move(Given{From: "", To: []string{"Fixed"}}), ""},
		"to clear":                {move(Given{From: "x", To: []string{}}), ""},
		"with no value to go to":  {move(Given{From: "x"}), Invalid},
		"with a zero byte":        {move(Given{To: []string{"a\x00"}}), Invalid},
		"from a zero byte":        {move(Given{From: "a\x00", To: []string{}}), Invalid},
		"too many values":         {move(Given{To: make([]string, MaxWords+1)}), Invalid},
		"too many fields":         {Change{Field: FieldStatus, Move: "1", With: many(maxNamed + 1)}, Invalid},
		"the status in the move":  {Change{Field: FieldStatus, Move: "1", With: map[string]Given{FieldStatus: {To: []string{}}}}, Invalid},
		"a long field of a move":  {Change{Field: FieldStatus, Move: "1", With: map[string]Given{strings.Repeat("x", MaxWord+1): {To: []string{}}}}, Invalid},
		"a move of two lines":     {Change{Field: FieldStatus, Move: "a\nb", To: "Done"}, Invalid},
		"a long own field":        {Change{Field: "own:" + strings.Repeat("x", MaxWord), To: "c"}, Invalid},
		"an own field of two":     {Change{Field: "own:a\nb", To: "c"}, Invalid},
		"an own value with zero":  {Change{Field: "own:x", To: "a\x00"}, Invalid},
		"an own entry with zero":  {Change{Field: "own:x", Add: "a\x00"}, Invalid},
		"an own entry from":       {Change{Field: "own:x", Add: "a", From: "b"}, Invalid},
		"a person of the options": {Change{Field: "reviewer", To: "u1"}, ""},
		"no reviewer":             {Change{Field: "reviewer"}, ""},
		"another person":          {Change{Field: "reviewer", To: "u2"}, Invalid},
		"one of the watchers":     {Change{Field: "helpers", Add: "u1"}, ""},
		"another helper":          {Change{Field: "helpers", Add: "u2"}, Invalid},
		"values without a move":   {Change{Field: FieldStatus, With: map[string]Given{}}, Invalid},
		"a move of another field": {Change{Field: "size", To: "1", Move: "1"}, Invalid},
		"an own field":            {Change{Field: "own:x", From: "a", To: "b"}, ""},
		"an entry of one":         {Change{Field: "own:x", Add: "b"}, ""},
		"both":                    {Change{Field: "own:x", Add: "b", To: "c"}, Invalid},
		"no field":                {Change{Field: "own:", To: "c"}, Unsupported},
	} {
		o := newOffice()
		c.change.Key = "k"
		_, err := Guard{o}.Change(context.Background(), "a", []Change{c.change}, nil)
		if c.want == "" && (err != nil || o.calls != 1) || c.want != "" && (err == nil || As(err).Reason != c.want || o.calls != 0) {
			t.Errorf("%s: %v, %d calls", name, err, o.calls)
		}
	}
	for name, c := range map[string]Change{"a move": {Field: FieldStatus, Move: "1"}, "an own field": {Field: "own:x", To: "b"}} {
		o := newOffice()
		one, other := c, c
		one.Key, other.Key = "k", "l"
		if _, err := (Guard{o}).Change(context.Background(), "a", []Change{one, other}, nil); err == nil || o.calls != 0 {
			t.Errorf("%s for many: %v", name, err)
		}
		o.board.Can.Ask, o.board.Can.Own = false, false
		if _, err := (Guard{o}).Change(context.Background(), "a", []Change{one}, nil); err == nil || As(err).Reason != Unsupported || o.calls != 0 {
			t.Errorf("%s on a board without it: %v", name, err)
		}
	}
	out, err := Guard{newOffice()}.Change(context.Background(), "a", []Change{{Key: "k", Field: "size", To: "1"}}, nil)
	if err != nil || len(out[0].Fields) != 1 || len([]rune(out[0].Fields["size"])) != MaxReason || strings.Contains(out[0].Fields["size"], "\n") {
		t.Errorf("the reasons are not cleaned and cut: %+v, %v", out, err)
	}
}

func TestTheGuardHoldsANewTicketToItsForm(t *testing.T) {
	ctx := context.Background()
	o := newOffice()
	o.form = Form{Fields: []Field{{ID: FieldTitle, Name: "Title", Kind: Line, Required: true}, {ID: "steps", Name: "Steps", Kind: Text}}}
	g := Guard{o}
	make := func(fields map[string][]string) (Made, error) { return g.Create(ctx, "a", New{fields}) }
	fields := map[string][]string{FieldTitle: {"x"}, FieldType: {"Bug"}, "steps": {"y"}}
	o.lost = []string{"Steps", FieldTitle, "Else"}
	made, err := make(fields)
	if err != nil || !slices.Equal(made.Lost, []string{"steps", FieldTitle, "Else"}) || !slices.Equal(made.LostNames, []string{"Steps", "Title", "Else"}) {
		t.Fatalf("%+v, %v", made, err)
	}
	o.calls = 0
	for name, fields := range map[string]map[string][]string{
		"a field of the board and not of the form": {FieldTitle: {"x"}, FieldType: {"Bug"}, "size": {"1"}},
		"no type":      {FieldTitle: {"x"}},
		"another type": {FieldTitle: {"x"}, FieldType: {"Epic"}},
		"no title":     {FieldType: {"Bug"}},
	} {
		if _, err := make(fields); err == nil || o.calls != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, form := range []Form{{Problem: "Make it there."}, {Blocked: []string{"Time"}}} {
		o.form = form
		if _, err := make(fields); err == nil || As(err).Reason != Unsupported || o.calls != 0 {
			t.Errorf("%+v: %v", form, err)
		}
	}
	o.form = Form{Fields: []Field{{ID: FieldTitle, Name: "Title", Kind: Line}}}
	source := &Error{Reason: Invalid, Message: "Refused.", Fields: map[string]string{FieldTitle: "marker\u202e here"}}
	o.fail = fmt.Errorf("wrapped: %w", source)
	_, err = make(map[string][]string{FieldTitle: {"x"}, FieldType: {"Bug"}})
	var told *Error
	if !errors.As(err, &told) || told.Fields[FieldTitle] != "marker here" || source.Fields[FieldTitle] == "marker here" {
		t.Errorf("%+v", told)
	}
	if strings.Contains(err.Error(), "marker") || strings.Contains(fmt.Sprintf("%v %+v", told, told), "marker") {
		t.Errorf("the reason is in the error's words: %v", err)
	}
}

func TestTheGuardLooksUpOnlyWhatCanBe(t *testing.T) {
	for name, c := range map[string]struct {
		field string
		at    At
		ok    bool
	}{
		"a field":       {"owner", At{}, true},
		"one without":   {"size", At{}, false},
		"one of a move": {"resolution", At{Key: "k", Move: "1"}, true},
		"of a move, by a name of the board's without": {"size", At{Key: "k", Move: "1"}, true},
		"of a form, by such a name":                   {"size", At{Type: "Bug"}, true},
		"one of a ticket":                             {"own:x", At{Key: "k"}, true},
		"one of a form":                               {"steps", At{Type: "Bug"}, true},
		"one of nothing":                              {"steps", At{}, false},
		"a filter":                                    {"labels:area", At{Filter: true}, true},
		"a filter that is not one":                    {"owner", At{Filter: true}, false},
	} {
		o := newOffice()
		offers, err := Guard{o}.Find(context.Background(), "a", c.field, "x", c.at)
		if c.ok != (err == nil) || c.ok != (o.calls == 1) || c.ok && (len(offers) != MaxOffers || offers[0].Label != "ab") {
			t.Errorf("%s: %d offers, %v", name, len(offers), err)
		}
	}
}

func TestTheGuardCleansTheReasonsOfEveryUse(t *testing.T) {
	ctx := context.Background()
	for name, use := range map[string]func(g Guard) error{
		"boards":  func(g Guard) error { _, err := g.Boards(ctx); return err },
		"list":    func(g Guard) error { _, err := g.List(ctx, "a", Query{}); return err },
		"groups":  func(g Guard) error { _, err := g.Groups(ctx, "a", Query{}, "status"); return err },
		"read":    func(g Guard) error { _, err := g.Read(ctx, "a", "k"); return err },
		"history": func(g Guard) error { _, err := g.History(ctx, "a", "k"); return err },
		"change": func(g Guard) error {
			_, err := g.Change(ctx, "a", []Change{{Key: "k", Field: "size", To: "1"}}, nil)
			return err
		},
		"comment": func(g Guard) error { return g.Comment(ctx, "a", "k", "x") },
		"look":    func(g Guard) error { _, err := g.Look(ctx, "a", Plan{Move: &Move{Keys: []string{"k"}}}); return err },
		"apply": func(g Guard) error {
			_, err := g.Apply(ctx, "a", Plan{Move: &Move{Keys: []string{"k"}}}, "c")
			return err
		},
	} {
		o := newOffice()
		o.board.Can.History, o.board.Can.Comment, o.board.Can.Order = true, true, true
		o.fail, o.unlisted = &Error{Reason: Invalid, Message: "No.", Fields: map[string]string{"size": "two\nlines"}}, name == "boards"
		var told *Error
		if err := use(Guard{o}); !errors.As(err, &told) || told.Fields["size"] != "two lines" {
			t.Errorf("%s: %v, %q", name, err, As(err).Fields)
		}
	}
}

// An empty side of a change is a value too: a way back to it has to be taken again.
func TestAChangeKeepsItsEmptySide(t *testing.T) {
	raw, err := json.Marshal(Change{Key: "k", Field: "parent", From: "K-1"})
	if err != nil {
		t.Fatal(err)
	}
	var in ChangeIn
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	if c, err := in.Whole(); err != nil || c.From != "K-1" || c.To != "" {
		t.Errorf("%s: %+v, %v", raw, c, err)
	}
}

// What is there after a write that did not take can be a title: it is beside the words.
func TestNotConfirmedKeepsTheValueOutOfItsWords(t *testing.T) {
	out := OneByOne(context.Background(), []Change{{Key: "k", Field: FieldTitle, To: "x"}}, func(context.Context, Change) (*Conflict, error) {
		return &Conflict{Field: FieldTitle, Now: "marker"}, NotConfirmed("marker")
	})
	if o := out[0]; o.Done || strings.Contains(o.Error, "marker") || o.Error == "" || o.Conflict == nil || o.Conflict.Now != "marker" {
		t.Errorf("%+v", o)
	}
	if err := NotConfirmed("marker"); strings.Contains(err.Error(), "marker") {
		t.Errorf("%v", err)
	}
}

func TestAFilterSaysThatItFindsDirectOnesOnly(t *testing.T) {
	for filter, want := range map[Filter]string{{ID: "parent"}: `{"id":"parent","name":""}`, {ID: "parent", Direct: true}: `{"id":"parent","name":"","direct":true}`} {
		if raw, err := json.Marshal(filter); err != nil || string(raw) != want {
			t.Errorf("%s, %v", raw, err)
		}
	}
}
