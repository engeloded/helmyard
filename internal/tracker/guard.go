package tracker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxChanges is how many tickets one request can change.
const MaxChanges = 100

// MaxReason is the longest reason of a refused field, in characters.
const MaxReason = 500

// The bounds of what one request can name.
const (
	maxNamed   = 100  // values of one filter, fields of a move, and refused fields
	maxFilters = 50   // filters of one query
	maxAfter   = 4096 // bytes of a Query.After
)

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

// Boards is Source.Boards.
func (g Guard) Boards(ctx context.Context) ([]Board, error) {
	boards, err := g.Source.Boards(ctx)
	return boards, told(err)
}

// Read is Source.Read on a board that is there.
func (g Guard) Read(ctx context.Context, board, key string) (Detail, error) {
	if _, err := g.board(ctx, board); err != nil {
		return Detail{}, err
	}
	out, err := g.Source.Read(ctx, board, key)
	return out, told(err)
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
	out, err := g.Source.History(ctx, board, key)
	return out, told(err)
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
	return told(g.Source.Comment(ctx, board, key, text))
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
	outcomes, err := g.Source.Change(ctx, board, changes, confirmed)
	for i := range outcomes {
		if outcomes[i].Fields != nil {
			outcomes[i].Fields = reasons(outcomes[i].Fields)
		}
	}
	return outcomes, told(err)
}

func changeable(b Board, c Change, bulk bool) error {
	if c.Move != "" || c.With != nil {
		if err := asking(b, c, bulk); err != nil {
			return err
		}
	}
	f, ok := b.Field(c.Field)
	// A field that only some tickets have is not one of the board's. Its adapter holds the value to
	// what the ticket says of it.
	if !ok && len(c.Field) > len(OwnPrefix) && strings.HasPrefix(c.Field, OwnPrefix) && b.Can.Own && !bulk {
		return own(c)
	}
	if !ok || !f.Change || bulk && !f.Bulk {
		if b.WhyNot != "" {
			return offered(b, false)
		}
		return Fail(Unsupported, fmt.Sprintf("%q cannot be changed here.", Clean(c.Field, MaxWord)))
	}
	if f.Kind.Many() {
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
	case (f.Kind == List || f.Kind == People) && strings.TrimSpace(value) == "":
		return Fail(Invalid, f.Name+" has an empty entry.")
	case f.Kind == Date && value != "" && !date(value):
		return Fail(Invalid, f.Name+" is a date, such as 2030-01-31.")
	case f.Kind == Number && value != "" && !number.MatchString(value):
		return Fail(Invalid, f.Name+" is a number, such as -1.5.")
	case !chosen(f, value):
		return Fail(Invalid, fmt.Sprintf("%s has no value %q.", f.Name, Clean(value, MaxWord)))
	}
	return nil
}

var number = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

func date(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

// chosen reports that the value is one that the field can have: any, unless it is a Choice, a List
// or one of people with Options, and not Free.
func chosen(f Field, value string) bool {
	switch {
	case f.Free || f.ID == FieldStatus:
		return true
	case value == "" && (f.Kind == Choice || f.Kind == Person):
		return true
	case f.Options != nil && (f.Kind == Choice || f.Kind == List || f.Kind == Person || f.Kind == People):
		return slices.ContainsFunc(f.Options, func(o Offer) bool { return o.Value == value })
	}
	return f.Kind != Choice || slices.Contains(f.Values, value)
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

// turns reports a character that turns the direction of the text behind it, in a field of one line
// too. The marks that only belong to a word of Hebrew or Arabic do not.
func turns(r rune) bool { return r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' }

// Editable reports that a line can be edited: a field of one line holds it as it is.
func Editable(exact string) bool {
	return utf8.ValidString(exact) && !strings.ContainsFunc(exact, unicode.IsControl) && !strings.ContainsFunc(exact, turns) && utf8.RuneCountInString(exact) <= MaxTitle
}

// NotConfirmed is the error for a write that the source took, after which it has something else.
// What is there now can be a ticket's title, so it is not in the words: an adapter gives it in a
// Conflict beside the error.
func NotConfirmed(_ string) *Error {
	return Fail(Broken, "The change could not be confirmed. Look at the ticket again.")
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
		// A conflict beside an error tells what is there now.
		out = append(out, Outcome{Key: c.Key, Error: e.Message, Unsure: e.Unsure, Fields: e.Fields, Conflict: conflict})
		switch e.Reason {
		case Login, Limited, NotSetUp, Unreachable, Timeout:
			stopped = e
		}
	}
	return out
}
