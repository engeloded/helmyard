package chat

import (
	"bytes"
	"encoding/json"
	"errors"
)

// decode reads JSON into v as far as the types agree. A field of another type stays empty and the
// others are read, since a new version of an agent can change one. ok is false when it is no JSON,
// and odd says that something had another type.
func decode(raw []byte, v any) (ok, odd bool) {
	err := json.Unmarshal(raw, v)
	var another *json.UnmarshalTypeError
	odd = errors.As(err, &another)
	return err == nil || odd, odd
}

// words is a text of which it matters whether it was there. An empty one says nothing, and one that
// is missing or of another type is lost.
type words struct {
	text  string
	found bool
	odd   bool // there, but no text
}

func (w *words) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		return nil
	}
	w.found = json.Unmarshal(raw, &w.text) == nil
	w.odd = !w.found
	return nil
}

// isObject tells an object from the other JSON.
func isObject(raw []byte) bool { return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) }

// seemsSaid tells whether a line of a type that nobody knows holds conversation. Agents add types
// for themselves all the time, and a notice for each would teach people to overlook them.
func seemsSaid(raw []byte) bool {
	type said struct {
		Message json.RawMessage `json:"message"`
		Content json.RawMessage `json:"content"`
		Text    json.RawMessage `json:"text"`
		Item    json.RawMessage `json:"item"`
	}
	var l struct {
		said
		Payload said `json:"payload"`
	}
	decode(raw, &l)
	for _, part := range []json.RawMessage{
		l.Message, l.Content, l.Text,
		l.Payload.Message, l.Payload.Content, l.Payload.Text, l.Payload.Item,
	} {
		switch string(part) {
		case "", "null", `""`, "[]", "{}":
		default:
			return true
		}
	}
	return false
}
