package tracker

import (
	"unicode/utf8"
)

// asking holds a move and what goes with it to what the board takes.
func asking(b Board, c Change, bulk bool) error {
	switch {
	case !b.Can.Ask:
		return offered(b, false)
	case c.Field != FieldStatus || bulk:
		return Fail(Invalid, "Only one ticket's status is changed by a move of its own.")
	case c.Move == "" || !line(c.Move):
		return Fail(Invalid, "Say which move is meant.")
	case len(c.With) > maxNamed:
		return Fail(Invalid, "The move is given too much.")
	}
	for id, given := range c.With {
		if id == "" || id == FieldStatus || utf8.RuneCountInString(id) > MaxWord || !line(id) {
			return Fail(Invalid, "That is no field of a move.")
		}
		// None is not empty: an empty To clears the field.
		if given.To == nil {
			return Fail(Invalid, "A field of the move has no value to go to.")
		}
		if len(given.To) > MaxWords {
			return Fail(Invalid, "A field of the move has too many values.")
		}
		for _, value := range append([]string{given.From}, given.To...) {
			if err := prose("A value of the move", value); err != nil {
				return err
			}
		}
	}
	return nil
}

// own holds a change of a field of one ticket to one value, or to one entry of a list.
func own(c Change) error {
	entry := c.Add != "" || c.Remove != ""
	if utf8.RuneCountInString(c.Field) > MaxWord || !line(c.Field) || entry && (c.Add != "" && c.Remove != "" || c.From != "" || c.To != "") {
		return Fail(Invalid, "That field gets one value, or one entry or loses one.")
	}
	if err := prose("The value", c.To); err != nil {
		return err
	}
	return prose("The value", c.Add)
}
