package config

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Problem is one thing that is wrong in the file.
type Problem struct {
	Line   int
	Path   string // the key, such as agents.work.models
	Reason string
	// secret means that it is about a secret's reference.
	secret bool
}

// Error holds all problems of a file.
type Error struct {
	File     string
	Problems []Problem
}

func (e *Error) Error() string {
	lines := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		line := e.File
		if p.Line > 0 {
			line += ":" + strconv.Itoa(p.Line)
		}
		if p.Path != "" {
			line += ": " + p.Path
		}
		lines[i] = line + ": " + p.Reason
	}
	return strings.Join(lines, "\n")
}

// field is the place in the file that is being read. Under a secret, nothing of what the file
// says is repeated, not even a key: a key may have been pasted there.
type field struct {
	path   string
	secret bool
}

func (f field) child(name string) field {
	if f.secret && !slices.Contains(secretKeys, name) {
		return f
	}
	if f.path != "" {
		name = f.path + "." + name
	}
	return field{path: name, secret: f.secret}
}

// reader walks the file's nodes and collects what is wrong.
type reader struct {
	file, home string
	problems   []Problem
	warnings   []string
	// at is where a key was, for the checks that run after the walk.
	at map[string]*yaml.Node
	// known are the paths of the keys that could be there, for the test of their descriptions.
	known map[string]bool
}

func newReader(path, home string) *reader {
	return &reader{file: filepath.Base(path), home: home, at: map[string]*yaml.Node{}, known: map[string]bool{}}
}

func (r *reader) fail(n *yaml.Node, f field, format string, args ...any) {
	r.problems = append(r.problems, Problem{Line: n.Line, Path: f.path, Reason: fmt.Sprintf(format, args...), secret: f.secret})
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	slices.SortStableFunc(r.problems, func(a, b Problem) int { return cmp.Compare(a.Line, b.Line) })
	return &Error{File: r.file, Problems: r.problems}
}

var yamlLine = regexp.MustCompile(`^yaml: line (\d+): `)

// syntax turns the parser's error into ours. Its texts are fixed ones, except for the one
// that names an anchor, which can be anything that follows a star.
func (r *reader) syntax(cause error) error {
	text := cause.Error()
	p := Problem{Reason: strings.TrimPrefix(text, "yaml: ")}
	if found := yamlLine.FindStringSubmatch(text); found != nil {
		p.Line, _ = strconv.Atoi(found[1])
		p.Reason = text[len(found[0]):]
	}
	if strings.Contains(text, "unknown anchor") {
		p.Reason = "an alias names an unknown anchor"
	}
	return &Error{File: r.file, Problems: []Problem{p}}
}

func (r *reader) refuseReferences(n *yaml.Node) {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.ShortTag() == "!!merge" {
		r.fail(n, field{}, "anchors, aliases and merge keys are not allowed")
		return
	}
	for _, child := range n.Content {
		r.refuseReferences(child)
	}
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

// entries calls each for every key of a mapping, in the file's order.
func (r *reader) entries(n *yaml.Node, f field, each func(name string, key, value *yaml.Node, f field)) {
	if n.Kind != yaml.MappingNode {
		r.fail(n, f, "needs a mapping")
		return
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			r.fail(key, f, "a key must be text")
			continue
		}
		at := f.child(key.Value)
		if seen[key.Value] {
			r.fail(key, at, "given twice")
			continue
		}
		seen[key.Value] = true
		r.at[at.path] = key
		each(key.Value, key, value, at)
	}
}

// keys reads a mapping whose keys are known.
type keys map[string]func(value *yaml.Node, f field)

func (r *reader) mapping(n *yaml.Node, f field, known keys) {
	for name := range known {
		r.known[f.child(name).path] = true
	}
	r.entries(n, f, func(name string, key, value *yaml.Node, at field) {
		read, ok := known[name]
		if !ok {
			r.fail(key, at, "unknown key")
			return
		}
		read(value, at)
	})
}

func (r *reader) text(n *yaml.Node, f field) (string, bool) {
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		r.fail(n, f, "needs text")
		return "", false
	}
	return n.Value, true
}

func (r *reader) into(to *string) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		if value, ok := r.text(n, f); ok {
			*to = value
		}
	}
}

func (r *reader) flag(to *bool) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!bool" {
			r.fail(n, f, "needs true or false")
			return
		}
		*to = strings.EqualFold(n.Value, "true")
	}
}

// minutes reads a whole number of minutes, up to a day.
func (r *reader) minutes(to *int) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		value, err := strconv.Atoi(n.Value)
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!int" || err != nil || value < 0 || value > 24*60 {
			r.fail(n, f, "needs a whole number of minutes from 0 to 1440")
			return
		}
		*to = value
	}
}

// oneOf reads a word of a fixed set.
func oneOf[T ~string](r *reader, to *T, allowed ...T) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		// Also what YAML takes for a bool or a number is judged as the word that was written.
		if n.Kind != yaml.ScalarNode {
			r.fail(n, f, "needs text")
			return
		}
		if !slices.Contains(allowed, T(n.Value)) {
			words := make([]string, len(allowed))
			for i, word := range allowed {
				words[i] = string(word)
			}
			r.fail(n, f, "%q is not one of %s", n.Value, strings.Join(words, ", "))
			return
		}
		*to = T(n.Value)
	}
}

// list reads a list of texts and hands each to use.
func (r *reader) list(n *yaml.Node, f field, use func(*yaml.Node, string)) {
	if n.Kind != yaml.SequenceNode {
		r.fail(n, f, "needs a list")
		return
	}
	for _, item := range n.Content {
		if value, ok := r.text(item, f); ok {
			use(item, value)
		}
	}
}

// folder makes a path absolute that starts with ~/, and refuses one that is relative.
func (r *reader) folder(n *yaml.Node, f field, value string) (string, bool) {
	if rest, ok := strings.CutPrefix(value, "~/"); ok {
		return filepath.Join(r.home, rest), true
	}
	if !filepath.IsAbs(value) {
		r.fail(n, f, "needs an absolute path or ~/")
		return "", false
	}
	return filepath.Clean(value), true
}
