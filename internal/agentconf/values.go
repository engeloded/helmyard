package agentconf

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	maxText   = 200
	maxNumber = 1000
	// keptBackups is how many copies of a file stay beside it.
	keptBackups = 10
	unknown     = "It is set to something that this page does not know. Change it in the file."
)

var openWord = regexp.MustCompile(`^[a-z][a-z-]{0,19}$`)

// clean returns the value as it is kept, or why the setting cannot have it.
func clean(f Field, s Spec, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	bad := func(want string) error { return invalid("%s: needs %s", f.Label, want) }
	switch f.Kind {
	case KindFlag:
		if on, ok := value.(bool); ok {
			return on, nil
		}
		return nil, bad("on or off")
	case KindNumber:
		n, err := strconv.Atoi(numberText(value))
		if err != nil || n < 1 || n > maxNumber {
			return nil, bad(fmt.Sprintf("a whole number from 1 to %d", maxNumber))
		}
		return n, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, bad("a text")
	}
	if f.Kind == KindModel || f.Kind == KindText {
		switch {
		case text == "" || text != strings.TrimSpace(text) || len(text) > maxText || strings.HasPrefix(text, "-") || strings.ContainsFunc(text, unicode.IsControl):
			return nil, bad("a short text on one line")
		case config.KeyLine([]byte(text)) > 0:
			return nil, bad("a name, and this seems to be a key")
		}
		return text, nil
	}
	if slices.ContainsFunc(s.Choices, func(c Choice) bool { return c.Value == text }) || s.open && openWord.MatchString(text) {
		return text, nil
	}
	return nil, bad("one of the choices")
}

func numberText(value any) string {
	switch n := value.(type) {
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case json.Number:
		return n.String()
	case int:
		return strconv.Itoa(n)
	}
	return ""
}

func riskOf(s Spec, value any) string {
	for _, c := range s.Choices {
		if c.Value == value {
			return c.Risk
		}
	}
	return ""
}

// show is a value as a line of a plan has it.
func show(value any) string {
	if value == nil {
		return "not set"
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func lineOf(key string, was, now any) string { return key + ": " + show(was) + " → " + show(now) }

// at is the value at the path, nil when there is none. ok is false when something on the way is
// no object.
func at(doc map[string]any, path []string) (value any, ok bool) {
	for i, key := range path {
		value = doc[key]
		if i == len(path)-1 || value == nil {
			return value, true
		}
		if doc, ok = value.(map[string]any); !ok {
			return nil, false
		}
	}
	return nil, false
}

// with is doc with the value at the path, or without it when it is nil. An object that is empty
// then goes too. doc itself stays as it is.
func with(doc map[string]any, path []string, value any) map[string]any {
	out := make(map[string]any, len(doc)+1)
	for k, v := range doc {
		out[k] = v
	}
	if len(path) > 1 {
		below, _ := doc[path[0]].(map[string]any)
		if next := with(below, path[1:], value); len(next) > 0 {
			value = next
		} else {
			value = nil
		}
	}
	if value == nil {
		delete(out, path[0])
	} else {
		out[path[0]] = value
	}
	return out
}

// readValues puts the plain settings of the document into the agent's answer.
func readValues(a *Agent, h store.Harness, doc map[string]any, special func(Field, Spec) (value any, handled bool)) {
	for _, f := range fields {
		s, ok := f.Agents[h]
		if !ok {
			continue
		}
		value, handled := special(f, s)
		if !handled {
			raw, ok := at(doc, s.path)
			if !ok {
				a.ByHand[f.ID] = unknown
				continue
			}
			value = raw
		}
		if value, err := clean(f, s, value); err != nil {
			a.ByHand[f.ID] = unknown
		} else if value != nil {
			a.Values[f.ID] = value
		}
	}
}

// wanted are the settings that differ from the agent's, in the order of the fields.
type wanted struct {
	Field
	Spec
	was, now any
}

func wants(a Agent, h store.Harness, set map[string]any) ([]wanted, error) {
	var out []wanted
	known := 0
	for _, f := range fields {
		s, ok := f.Agents[h]
		value, asked := set[f.ID]
		if !ok || !asked {
			continue
		}
		known++
		now, err := clean(f, s, value)
		if err != nil {
			return nil, err
		}
		if why := a.ByHand[f.ID]; why != "" {
			return nil, invalid("%s: %s", f.Label, why)
		}
		// Effort can belong to another model than the one that is set now.
		if was := a.Values[f.ID]; was != now || f.ID == idEffort {
			out = append(out, wanted{f, s, was, now})
		}
	}
	if known != len(set) {
		return nil, invalid("there is no such setting")
	}
	return out, nil
}

// realPath follows links, so that a link stays one and its target is changed.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

var backupTime = regexp.MustCompile(`^\d{8}T\d{6}\.\d{9}Z$`)

// prune keeps the last copies of the file only: each holds all that the file did.
func prune(path string) {
	names, _ := filepath.Glob(escapeGlob(path) + ".bak.*")
	names = slices.DeleteFunc(names, func(name string) bool { return !backupTime.MatchString(strings.TrimPrefix(name, path+".bak.")) })
	slices.Sort(names)
	for len(names) > keptBackups {
		_ = os.Remove(names[0]) // one too many does no harm
		names = names[1:]
	}
}

func escapeGlob(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}
