package hooks

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

// The files are the user's own, so a change writes only the values it is about: the order of
// the keys, the spaces and other tools' entries stay byte for byte.

// span is one value of a JSON text and where it stands.
type span struct {
	from, to int
	open     byte   // '{', '[' or 0
	members  []span // of an object or a list
	key      string // of a member of an object
	start    int    // where the member starts: at its key, or at the value itself
}

func skipSpace(raw []byte, i int) int {
	for i < len(raw) && strings.IndexByte(" \t\r\n", raw[i]) >= 0 {
		i++
	}
	return i
}

func stringEnd(raw []byte, i int) int {
	for i++; raw[i] != '"'; i++ {
		if raw[i] == '\\' {
			i++
		}
	}
	return i + 1
}

// scan finds the value at i of a text that is known to be JSON.
func scan(raw []byte, i int) span {
	i = skipSpace(raw, i)
	s := span{from: i, start: i}
	switch raw[i] {
	case '"':
		s.to = stringEnd(raw, i)
	case '{', '[':
		s.open = raw[i]
		for i = skipSpace(raw, i+1); raw[i] != '}' && raw[i] != ']'; {
			start, key := i, ""
			if s.open == '{' {
				end := stringEnd(raw, i)
				_ = json.Unmarshal(raw[i:end], &key) // it was decoded before
				i = skipSpace(raw, end) + 1          // behind the colon
			}
			member := scan(raw, i)
			member.start, member.key = start, key
			s.members = append(s.members, member)
			if i = skipSpace(raw, member.to); raw[i] == ',' {
				i = skipSpace(raw, i+1)
			}
		}
		s.to = i + 1
	default:
		for s.to = i; s.to < len(raw) && strings.IndexByte(" \t\r\n,]}", raw[s.to]) < 0; {
			s.to++
		}
	}
	return s
}

// patch is raw, which holds the value before, changed to hold the value after.
func patch(raw []byte, before, after any) ([]byte, error) {
	whole := scan(raw, 0)
	out, err := merge(raw, whole, before, after)
	if err != nil {
		return nil, err
	}
	out = slices.Concat(raw[:whole.from], out, raw[whole.to:])
	// Should it ever say something else, the file is written anew.
	if got, err := decode(out); err != nil || !reflect.DeepEqual(got, after) {
		return encode(after, "", true)
	}
	return out, nil
}

// piece is one member of the text to come. at is the member it is made of, -1 for a new one.
type piece struct {
	at   int
	text []byte
}

func merge(raw []byte, s span, before, after any) ([]byte, error) {
	if reflect.DeepEqual(before, after) {
		return raw[s.from:s.to], nil
	}
	margin := marginAt(raw, s.from)
	if hasTwins(s) {
		return encode(after, margin, true) // what was decoded is not what stands at each of them
	}
	var pieces []piece
	var err error
	// The new ones stand as the last one there does.
	inner, broken := margin, true
	if len(s.members) > 0 {
		lead := raw[s.from+1 : s.members[0].start]
		inner, broken = marginAt(raw, s.members[0].start), bytes.Contains(lead, []byte("\n"))
	}
	add := func(key string, value any) error {
		text, err := encode(value, inner, broken)
		if key != "" {
			name, _ := json.Marshal(key)
			text = slices.Concat(name, []byte(": "), text)
		}
		pieces = append(pieces, piece{-1, text})
		return err
	}
	switch now := after.(type) {
	case map[string]any:
		was, ok := before.(map[string]any)
		if !ok {
			return encode(after, margin, true)
		}
		pieces, err = keptKeys(raw, s, was, now)
		for _, key := range sortedKeys(now) {
			if _, had := was[key]; !had && err == nil {
				err = add(key, now[key])
			}
		}
	case []any:
		was, ok := before.([]any)
		if !ok {
			return encode(after, margin, true)
		}
		pieces, err = keptItems(raw, s, was, now)
		for _, value := range now[len(pieces):] {
			if err == nil {
				err = add("", value)
			}
		}
	default:
		return encode(after, margin, true)
	}
	if err != nil {
		return nil, err
	}
	if len(s.members) == 0 || len(pieces) == 0 {
		return encode(after, margin, true)
	}
	return join(raw, s, pieces), nil
}

// hasTwins reports an object with the same key twice. JSON allows it, and the last one counts.
func hasTwins(s span) bool {
	seen := map[string]bool{}
	for _, member := range s.members {
		if s.open == '{' && seen[member.key] {
			return true
		}
		seen[member.key] = true
	}
	return false
}

func keptKeys(raw []byte, s span, was, now map[string]any) (out []piece, err error) {
	for i, member := range s.members {
		value, stays := now[member.key]
		if !stays {
			continue
		}
		text, err := merge(raw, member, was[member.key], value)
		if err != nil {
			return nil, err
		}
		out = append(out, piece{i, slices.Concat(raw[member.start:member.from], text)})
	}
	return out, nil
}

// keptItems pairs the items of the list with those that it is to have, in their order.
func keptItems(raw []byte, s span, was, now []any) (out []piece, err error) {
	for i, member := range s.members {
		k := len(out)
		if k == len(now) {
			break
		}
		if !reflect.DeepEqual(was[i], now[k]) && len(was)-i > len(now)-k {
			continue // it goes
		}
		text, err := merge(raw, member, was[i], now[k])
		if err != nil {
			return nil, err
		}
		out = append(out, piece{i, text})
	}
	return out, nil
}

// join writes the pieces with what stood between the members.
func join(raw []byte, s span, pieces []piece) []byte {
	last := s.members[len(s.members)-1]
	lead := raw[s.from+1 : s.members[0].start]
	between := slices.Concat([]byte(","), lead)
	if len(s.members) > 1 {
		between = raw[s.members[len(s.members)-2].to:last.start]
	}
	out := append([]byte{s.open}, lead...)
	for i, p := range pieces {
		switch {
		case i == 0:
		case p.at > 0:
			out = append(out, raw[s.members[p.at-1].to:s.members[p.at].start]...)
		default:
			out = append(out, between...)
		}
		out = append(out, p.text...)
	}
	return append(out, raw[last.to:s.to]...)
}

// marginAt is the space at the start of the line of i.
func marginAt(raw []byte, i int) string {
	line := raw[bytes.LastIndexByte(raw[:i], '\n')+1:]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// encode writes a value anew, on lines of its own or on one.
func encode(value any, margin string, broken bool) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if broken {
		step := "  "
		if strings.HasPrefix(margin, "\t") {
			step = "\t"
		}
		encoder.SetIndent(margin, step)
	}
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}
