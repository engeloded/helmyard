package tracker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Form is what a new ticket of the type is given: the source's own form, or else the board's fields
// with New.
func (g Guard) Form(ctx context.Context, board, kind string) (Form, error) {
	b, err := g.board(ctx, board)
	if err == nil {
		err = offered(b, b.Can.Create)
	}
	if err != nil {
		return Form{}, err
	}
	return g.form(ctx, b, kind)
}

func (g Guard) form(ctx context.Context, b Board, kind string) (Form, error) {
	typed, has := b.Field(FieldType)
	has = has && typed.New
	source, own := g.Source.(FormGiver)
	if !own {
		// The same fields for each type: the type is held to the board with the others.
		out := Form{Fields: []Field{}}
		for _, f := range b.Fields {
			if f.New {
				out.Fields = append(out.Fields, f)
			}
		}
		return out, nil
	}
	switch {
	case !has && kind != "":
		return Form{}, Fail(Unsupported, "A new ticket here has no type to choose.")
	case has && typed.Required && strings.TrimSpace(kind) == "":
		return Form{}, Fail(Invalid, typed.Name+" is missing.")
	case has:
		if err := fits(typed, kind); err != nil {
			return Form{}, err
		}
	}
	out, err := source.Form(ctx, b.ID, kind)
	if err != nil {
		return Form{}, told(err)
	}
	fields := make([]Field, 0, len(out.Fields))
	for _, f := range out.Fields {
		if f.Values == nil {
			f.Values = []string{}
		}
		fields = append(fields, f)
	}
	out.Fields = fields
	return out, nil
}

// Create is Source.Create with fields that the form of the ticket's type takes and wants.
func (g Guard) Create(ctx context.Context, board string, n New) (Made, error) {
	b, err := g.board(ctx, board)
	if err == nil {
		err = offered(b, b.Can.Create)
	}
	if err != nil {
		return Made{}, err
	}
	form, err := g.form(ctx, b, n.One(FieldType))
	if err != nil {
		return Made{}, err
	}
	switch {
	case form.Problem != "":
		return Made{}, Fail(Unsupported, Clean(form.Problem, MaxReason))
	case len(form.Blocked) > 0:
		return Made{}, Fail(Unsupported, "A ticket of this type needs what cannot be given here: "+Clean(strings.Join(form.Blocked, ", "), MaxReason)+".")
	}
	// The type chose the form, which need not list it.
	fields := form.Fields
	if f, ok := b.Field(FieldType); ok && f.New && !slices.ContainsFunc(fields, func(f Field) bool { return f.ID == FieldType }) {
		fields = append(slices.Clip(fields), f)
	}
	for id, values := range n.Fields {
		i := slices.IndexFunc(fields, func(f Field) bool { return f.ID == id })
		if i < 0 {
			return Made{}, Fail(Unsupported, fmt.Sprintf("A new ticket here has no field %q.", Clean(id, MaxWord)))
		}
		f := fields[i]
		if len(values) > 1 && !f.Kind.Many() {
			return Made{}, Fail(Invalid, f.Name+" takes one value.")
		}
		for _, value := range values {
			if err := fits(f, value); err != nil {
				return Made{}, err
			}
		}
	}
	for _, f := range fields {
		if f.Required && strings.TrimSpace(strings.Join(n.Fields[f.ID], "")) == "" {
			return Made{}, Fail(Invalid, f.Name+" is missing.")
		}
	}
	made, err := g.Source.Create(ctx, board, n)
	if err != nil {
		return made, told(err)
	}
	lost(&made, append(slices.Clip(fields), b.Fields...))
	return made, nil
}

// lost puts the ids of the fields into Made.Lost, where an adapter gave names, and their names
// beside them.
func lost(made *Made, fields []Field) {
	if made.Lost == nil {
		return
	}
	ids, names := make([]string, len(made.Lost)), make([]string, len(made.Lost))
	for i, one := range made.Lost {
		ids[i], names[i] = one, one
		at := slices.IndexFunc(fields, func(f Field) bool { return f.ID == one })
		if at < 0 {
			at = slices.IndexFunc(fields, func(f Field) bool { return f.Name == one })
		}
		if at >= 0 {
			ids[i], names[i] = fields[at].ID, fields[at].Name
		}
	}
	made.Lost, made.LostNames = ids, names
}

// Find is Finder.Find for a field or a filter that values are looked up for.
func (g Guard) Find(ctx context.Context, board, field, text string, at At) ([]Offer, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return nil, err
	}
	source, ok := g.Source.(Finder)
	can, err := g.found(ctx, b, field, at)
	if err != nil && As(err).Reason != Unsupported {
		return nil, err
	}
	if !ok || !can {
		return nil, Fail(Unsupported, "Nothing can be looked up there.")
	}
	if field == "" || !line(field) || !line(at.Key) || !line(at.Type) || !line(at.Move) {
		return nil, Fail(Invalid, "That cannot be looked up.")
	}
	found, err := source.Find(ctx, board, field, Clean(text, MaxTitle), at)
	if err != nil {
		return nil, told(err)
	}
	out := make([]Offer, 0, min(len(found), MaxOffers))
	for _, o := range found[:min(len(found), MaxOffers)] {
		o.Label = Clean(o.Label, MaxTitle)
		out = append(out, o)
	}
	return out, nil
}

// found says whether values can be looked up for the field: one of the board with Find, or one of a
// move, of a ticket or of the form of a type, where the adapter refuses one without Find.
func (g Guard) found(ctx context.Context, b Board, field string, at At) (bool, error) {
	if at.Filter {
		f, err := g.filterOf(ctx, b, field)
		return err == nil && f.Find, err
	}
	// A move, a ticket or a form can have a field of the same name that is looked up where the
	// board's is not: theirs decides then, which the adapter knows.
	if f, ok := b.Field(field); ok && f.Find {
		return true, nil
	}
	_, forms := g.Source.(FormGiver)
	return at.Move != "" && b.Can.Ask || at.Key != "" && b.Can.Own && strings.HasPrefix(field, OwnPrefix) || at.Type != "" && b.Can.Create && forms, nil
}

// told cleans and cuts the source's own reasons in an error, which goes to the reader.
func told(err error) error {
	var e *Error
	if !errors.As(err, &e) || e.Fields == nil {
		return err
	}
	out := *e
	out.Fields = reasons(e.Fields)
	return &out
}

func reasons(fields map[string]string) map[string]string {
	out := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(fields)) {
		name, reason := Clean(id, MaxWord), Clean(fields[id], MaxReason)
		if name != "" && reason != "" && len(out) < maxNamed {
			out[name] = reason
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
