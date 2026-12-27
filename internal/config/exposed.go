package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"unicode"
	"unicode/utf8"
)

const (
	// minPasted is the shortest text that is taken for a key which was pasted.
	minPasted = 16
	// minKnown is the shortest secret looked for in the text. A shorter one would match by chance.
	minKnown = 8
)

// pastedKeys match a line that holds a key itself, also one in a comment.
var pastedKeys = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:api_key|token)["']?\s*[:=]\s*["']?[^\s"'{}\[\]#,]{16,}`),
	regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|ATATT[A-Za-z0-9_=-]{16,}|gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,}|glpat-[A-Za-z0-9_-]{16,}|xox[abprs]-[A-Za-z0-9-]{16,}|AKIA[A-Z0-9]{16})`),
}

// namedValue matches a value that may stand on a later line than its key, after comments, a tag
// or the mark of a block. It is matched against the whole text, which need not parse.
var namedValue = regexp.MustCompile(`(?i)(?:\benv|api_key|token)["']?[ \t]*:\s*(?:(?:#[^\n]*\n|[|>!&]\S*)\s*)*["']?([^\s"'{}\[\]#,]{16,})`)

// Exposed says where the text holds a secret itself instead of naming where it is, "" when it
// shows none. c is what the text parses to, nil when it does not, with cause as the reason. The
// answer names a line or a key and nothing of what is there.
//
// The file is not meant to hold secrets, but nothing keeps a user from pasting one. What cannot
// be known is a secret among the arguments of a command that looks like none.
func Exposed(ctx context.Context, text []byte, c *Config, cause error) string {
	if !utf8.Valid(text) {
		return "it is not UTF-8 text"
	}
	if line := KeyLine(text); line > 0 {
		return fmt.Sprintf("line %d seems to hold a key", line)
	}
	for _, at := range namedValue.FindAllSubmatchIndex(text, -1) {
		if looksPasted(string(text[at[2]:at[3]])) {
			return fmt.Sprintf("line %d seems to hold a key", 1+bytes.Count(text[:at[2]], []byte("\n")))
		}
	}
	var problems *Error
	if errors.As(cause, &problems) {
		for _, p := range problems.Problems {
			if p.secret {
				return fmt.Sprintf("line %d seems to hold a key", p.Line)
			}
		}
	}
	if c == nil {
		return ""
	}
	for _, ref := range c.secrets() {
		if looksPasted(ref.Env) {
			return ref.At + " seems to hold a key and not the name of a variable"
		}
		if len(ref.Command) > 0 {
			continue // it may ask the user something, and is not run just to look
		}
		// One that cannot be read is not known, and the launch says so.
		if secret, err := ref.Read(ctx); err == nil && len(secret) >= minKnown && bytes.Contains(text, []byte(secret)) {
			return "it holds the secret that " + ref.At + " refers to"
		}
	}
	return ""
}

// KeyLine is the first line of the text that seems to hold a key itself, 0 when none does.
func KeyLine(text []byte) int {
	line := 0
	for one := range bytes.Lines(text) {
		line++
		if slices.ContainsFunc(pastedKeys, func(p *regexp.Regexp) bool { return p.Match(one) }) {
			return line
		}
	}
	return 0
}

// LooksPasted tells a key from a word that somebody chose.
func LooksPasted(word string) bool { return looksPasted(word) }

// secrets are the references in use.
func (c *Config) secrets() (out []SecretRef) {
	for _, agent := range c.Agents {
		if agent.APIKey != nil {
			out = append(out, *agent.APIKey)
		}
	}
	if c.Tasks.Mode == TasksJira {
		out = append(out, c.Tasks.Token)
	}
	if c.Alerts.Ntfy.TokenEnv != "" {
		out = append(out, c.Alerts.Ntfy.Token())
	}
	return out
}

// looksPasted tells a key from the name of a variable: it is long, has small letters and digits,
// and no variable has that name.
func looksPasted(name string) bool {
	if _, set := os.LookupEnv(name); set || len(name) < minPasted {
		return false
	}
	return bytes.ContainsFunc([]byte(name), unicode.IsLower) && bytes.ContainsFunc([]byte(name), unicode.IsDigit)
}
