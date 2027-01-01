package tracker

import (
	"slices"
	"strings"
	"unicode"
)

// Lengths that longer texts are cut to, in characters.
const (
	MaxTitle = 500
	MaxWord  = 100
	MaxWords = 50
	// MaxText is the longest Markdown that is shown or taken.
	MaxText = 200_000
)

func unsafe(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// Clean makes text that others wrote safe to show on one line: control, bidi and invisible
// format characters are removed, white space becomes one space and at most limit
// characters stay.
func Clean(text string, limit int) string {
	var out strings.Builder
	n, space := 0, false
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			space = n > 0
			continue
		case unsafe(r):
			continue
		}
		if space {
			if n+1 >= limit {
				break
			}
			out.WriteByte(' ')
			n, space = n+1, false
		}
		if n >= limit {
			break
		}
		out.WriteRune(r)
		n++
	}
	return out.String()
}

// Words cleans a list of short texts and leaves out the empty and the repeated.
func Words(words []string) []string {
	shown, _, _ := Entries(words)
	return shown
}

// Entries is Words, and also says what the shown words stand for. names holds, by the word shown,
// the exact entry where that is another one. more says that an entry is not shown: there are too
// many, or two look the same.
func Entries(exact []string) (shown []string, names map[string]string, more bool) {
	shown = []string{}
	for _, one := range exact {
		word := Clean(one, MaxWord)
		if word == "" || slices.Contains(shown, word) || len(shown) >= MaxWords {
			more = true
			continue
		}
		shown = append(shown, word)
		if word != one {
			if names == nil {
				names = map[string]string{}
			}
			names[word] = one
		}
	}
	return shown, names, more
}

// Plain are the words that are shown as they are, and so can be offered to be added.
func Plain(words []string) []string {
	return slices.DeleteFunc(slices.Clone(words), func(word string) bool { return Clean(word, MaxWord) != word })
}

// Prose makes Markdown of others safe to hand on: line ends become \n, and control and bidi
// characters go. What the Markdown may show is up to the page.
func Prose(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		// Joiners and selectors are parts of emoji and of some scripts, and do no harm in a text.
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, text)
	if runes := []rune(text); len(runes) > MaxText {
		return string(runes[:MaxText]) + "\n\n*(cut: too long to show here)*"
	}
	return text
}

// Same reports that a text is shown as it is, so that what is shown can be edited and written
// back. Line ends do not count.
func Same(text string) bool {
	return Prose(text) == strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
}
