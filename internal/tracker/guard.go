package tracker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxChanges is how many tickets one request can change.
const MaxChanges = 100

// Guard holds every use of a source to what its boards declare, so that no adapter has to
// check it and none can forget to.
type Guard struct{ Source }

func (g Guard) board(ctx context.Context, id string) (Board, error) {
	boards, err := g.Boards(ctx)
	if err != nil {
		return Board{}, err
	}
	for _, b := range boards {
		if b.ID == id {
			if b.Problem != "" {
				return b, Fail(NotSetUp, b.Problem)
			}
			return b, nil
		}
	}
	return Board{}, Fail(NotFound, "There is no such board.")
}

func offered(b Board, can bool) error {
	if can {
		return nil
	}
	if b.WhyNot != "" {
		return Fail(Unsupported, b.WhyNot)
	}
	return Fail(Unsupported, "This board cannot do that.")
}

// List is Source.List for what the board can list.
func (g Guard) List(ctx context.Context, board string, q Query) (Listing, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return Listing{}, err
	}
	q.Text = Clean(q.Text, MaxTitle)
	if q.Closed && !b.Can.Closed || q.Text != "" && !b.Can.Search {
		return Listing{}, offered(b, false)
	}
	return g.Source.List(ctx, board, q)
}

// Read is Source.Read on a board that is there.
func (g Guard) Read(ctx context.Context, board, key string) (Detail, error) {
	if _, err := g.board(ctx, board); err != nil {
		return Detail{}, err
	}
	return g.Source.Read(ctx, board, key)
}

// History is Source.History where the board has one.
func (g Guard) History(ctx context.Context, board, key string) (History, error) {
	b, err := g.board(ctx, board)
	if err == nil {
		err = offered(b, b.Can.History)
	}
	if err != nil {
		return History{}, err
	}
	return g.Source.History(ctx, board, key)
}

// Comment is Source.Comment where the board takes them.
func (g Guard) Comment(ctx context.Context, board, key, text string) error {
	b, err := g.board(ctx, board)
	if err == nil {
		err = offered(b, b.Can.Comment)
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return Fail(Invalid, "The comment is empty.")
	}
	if err := prose("The comment", text); err != nil {
		return err
	}
	return g.Source.Comment(ctx, board, key, text)
}

// Create is Source.Create with fields that the board takes and wants.
func (g Guard) Create(ctx context.Context, board string, n New) (Made, error) {
	b, err := g.board(ctx, board)
	if err == nil {
		err = offered(b, b.Can.Create)
	}
	if err != nil {
		return Made{}, err
	}
	for id, values := range n.Fields {
		f, ok := b.Field(id)
		if !ok || !f.New {
			return Made{}, Fail(Unsupported, fmt.Sprintf("A new ticket here has no field %q.", Clean(id, MaxWord)))
		}
		if len(values) > 1 && f.Kind != List && f.Kind != Tickets {
			return Made{}, Fail(Invalid, f.Name+" takes one value.")
		}
		for _, value := range values {
			if err := fits(f, value); err != nil {
				return Made{}, err
			}
		}
	}
	for _, f := range b.Fields {
		if f.New && f.Required && strings.TrimSpace(strings.Join(n.Fields[f.ID], "")) == "" {
			return Made{}, Fail(Invalid, f.Name+" is missing.")
		}
	}
	return g.Source.Create(ctx, board, n)
}

// Change is Source.Change with changes that the board offers.
func (g Guard) Change(ctx context.Context, board string, changes []Change, confirmed []string) ([]Outcome, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return nil, err
	}
	switch {
	case len(changes) == 0:
		return nil, Fail(Invalid, "Nothing was to be changed.")
	case len(changes) > MaxChanges:
		return nil, Fail(Invalid, fmt.Sprintf("At most %d tickets can be changed at once.", MaxChanges))
	case len(changes) > 1 && b.Can.Bulk == "":
		return nil, offered(b, false)
	}
	seen := map[string]bool{}
	for _, c := range changes {
		if c.Key == "" || seen[c.Key] {
			return nil, Fail(Invalid, "Each ticket is named once.")
		}
		seen[c.Key] = true
		if err := changeable(b, c, len(changes) > 1); err != nil {
			return nil, err
		}
	}
	return g.Source.Change(ctx, board, changes, confirmed)
}

func changeable(b Board, c Change, bulk bool) error {
	f, ok := b.Field(c.Field)
	if !ok || !f.Change || bulk && !f.Bulk {
		if b.WhyNot != "" {
			return offered(b, false)
		}
		return Fail(Unsupported, fmt.Sprintf("%q cannot be changed here.", Clean(c.Field, MaxWord)))
	}
	if f.Kind == List || f.Kind == Tickets {
		if (c.Add == "") == (c.Remove == "") || c.From != "" || c.To != "" {
			return Fail(Invalid, f.Name+" gets one entry or loses one.")
		}
		if c.Add == "" {
			return nil
		}
		return fits(f, c.Add)
	}
	if c.Add != "" || c.Remove != "" {
		return Fail(Invalid, f.Name+" takes one value.")
	}
	if f.ID == FieldTitle && strings.TrimSpace(c.To) == "" {
		return Fail(Invalid, "A ticket needs a title.")
	}
	return fits(f, c.To)
}

// fits holds a value to its field's kind. The status of a ticket depends on the ticket, so its
// adapter checks that one.
func fits(f Field, value string) error {
	switch {
	case f.Kind == Text:
		return prose(f.Name, value)
	case !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl):
		return Fail(Invalid, f.Name+" is one line, without control characters.")
	case utf8.RuneCountInString(value) > MaxTitle:
		return Fail(Invalid, fmt.Sprintf("%s has at most %d characters.", f.Name, MaxTitle))
	case f.Kind == List && strings.TrimSpace(value) == "":
		return Fail(Invalid, f.Name+" has an empty entry.")
	case f.Kind == Choice && f.ID != FieldStatus && value != "" && !slices.Contains(f.Values, value):
		return Fail(Invalid, fmt.Sprintf("%s has no value %q.", f.Name, Clean(value, MaxWord)))
	}
	return nil
}

func prose(name, text string) error {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return Fail(Invalid, name+" holds characters that are no text.")
	}
	if utf8.RuneCountInString(text) > MaxText {
		return Fail(Invalid, fmt.Sprintf("%s has at most %d characters.", name, MaxText))
	}
	return nil
}

// Seen is what a change gives as From for a value: the value as it is shown, or a digest of the
// exact one if that is not what is shown. Without it, two titles that differ only in what is
// cut away would be taken for the same.
func Seen(exact, shown string) string {
	if exact == shown {
		return shown
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(exact)))
}

// Differs returns the conflict if the ticket's value is no longer what the user saw. There is
// none if it is already what the user wants: somebody did the same.
func Differs(c Change, exact, shown string) *Conflict {
	seen := Seen(exact, shown)
	if c.From == seen || c.To == exact {
		return nil
	}
	return &Conflict{Field: c.Field, From: c.From, Now: shown, To: c.To, Seen: seen}
}

// Editable reports that a line can be edited: a field of one line holds it as it is.
func Editable(exact string) bool {
	return utf8.ValidString(exact) && !strings.ContainsFunc(exact, unicode.IsControl) && utf8.RuneCountInString(exact) <= MaxTitle
}

// NotConfirmed is the error for a write that the source took, after which it has something else.
func NotConfirmed(now string) *Error {
	return Fail(Broken, fmt.Sprintf("The change could not be confirmed. There now: %q. Look at the ticket again.", Clean(now, MaxWord)))
}

// Entry returns the one of a ticket's exact entries that is shown as the word, or the word itself
// if none or several are. What is shown can be cleaned or cut.
func Entry(exact []string, shown string) string {
	if slices.Contains(exact, shown) {
		return shown
	}
	found := ""
	for _, one := range exact {
		if Clean(one, MaxWord) == shown {
			if found != "" {
				return shown
			}
			found = one
		}
	}
	if found == "" {
		return shown
	}
	return found
}

// oneChange is the time that has to be left for one more change.
const oneChange = 10 * time.Second

// OneByOne makes changes for a source that cannot make them together. Once the source refuses the
// login or asks to wait, the rest is not tried.
func OneByOne(ctx context.Context, changes []Change, change func(context.Context, Change) (*Conflict, error)) []Outcome {
	out := make([]Outcome, 0, len(changes))
	var stopped *Error
	for _, c := range changes {
		// What is cut off in the middle would be neither done nor not.
		if end, ok := ctx.Deadline(); ok && stopped == nil && time.Until(end) < oneChange {
			stopped = Fail(Timeout, "The others took too long.")
		}
		if stopped != nil {
			out = append(out, Outcome{Key: c.Key, Error: "Not tried. " + stopped.Message})
			continue
		}
		conflict, err := change(ctx, c)
		if err == nil {
			out = append(out, Outcome{Key: c.Key, Done: conflict == nil, Conflict: conflict})
			continue
		}
		e := As(err)
		out = append(out, Outcome{Key: c.Key, Error: e.Message, Unsure: e.Unsure})
		switch e.Reason {
		case Login, Limited, NotSetUp, Unreachable, Timeout:
			stopped = e
		}
	}
	return out
}
