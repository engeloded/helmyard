package config

import (
	"errors"
	"strings"
	"unicode"
)

// splitCommand reads one command line into its words as a shell does with quotes and
// backslashes. It is no shell: nothing is expanded or run.
func splitCommand(line string) (words []string, err error) {
	var word strings.Builder
	var quote rune
	in, escaped := false, false
	for _, c := range line {
		switch {
		case escaped:
			if quote == '"' && c != '"' && c != '\\' {
				word.WriteRune('\\')
			}
			word.WriteRune(c)
			escaped = false
		case c == '\\' && quote != '\'':
			in, escaped = true, true
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '\'' || c == '"':
			in, quote = true, c
		case unicode.IsSpace(c):
			if in {
				words, in = append(words, word.String()), false
				word.Reset()
			}
		default:
			in = true
			word.WriteRune(c)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("has a quote or a backslash that is not closed")
	}
	if in {
		words = append(words, word.String())
	}
	return words, nil
}
