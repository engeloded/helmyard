package doctor

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	// screenLines is how much of an agent's terminal is shown.
	screenLines = 20
	redacted    = "[redacted]"
	// minPart is the shortest part of a secret that is looked for anywhere: programs show the
	// start or the end of a key, and a narrow terminal breaks one. minTail is for its end as a
	// word of its own.
	minPart = 6
	minTail = 4
)

// keyLike finds what has the look of a key, whoever's it is. Where a pattern has a group, that
// is what stays.
var keyLike = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`),
	// The usual prefixes, also of a key that is shown in part, such as sk-ant-...abcd.
	regexp.MustCompile(`\b(?:sk|pk|rk)[-_][\w.…*•-]{4,}`),
	regexp.MustCompile(`\b(?:gh[a-z]_|github_pat_|glpat-|xox[a-z]-|hf_|npm_|AKIA|ASIA|AIza|ATATT|eyJ)[\w.…*•=-]{4,}`),
	// NAME_KEY=value, "token": "value", Bearer value.
	regexp.MustCompile(`(?i)((?:key|token|secret|password|passwd)["']?\s*[:=]\s*["']?)[^\s"']{4,}`),
	regexp.MustCompile(`(?i)(\bbearer\s+)[^\s"']{4,}`),
	// A masked key: the end that is left after dots or stars.
	regexp.MustCompile(`(?:\*{3,}|•{3,})[\w-]{2,}`),
	regexp.MustCompile(`(?:\.{3}|…)[\w-]*\d[\w-]*`),
}

// longWord is a run of characters that keys are made of.
var longWord = regexp.MustCompile(`[A-Za-z0-9_+=-]{32,}`)

// Screen is the end of what a terminal shows, as lines without control characters, blank ones,
// the given secrets and what looks like one.
func Screen(text string, secrets []string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(strings.Map(func(c rune) rune {
			if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
				return -1
			}
			return c
		}, line), " ")
		if line != "" {
			lines = append(lines, line)
		}
	}
	// More than is shown: a key can begin above it.
	lines = lines[max(0, len(lines)-10*screenLines):]
	lines = strings.Split(redact(strings.Join(lines, "\n"), secrets), "\n")
	return slices.DeleteFunc(lines[max(0, len(lines)-screenLines):], func(line string) bool { return line == "" })
}

func redact(text string, secrets []string) string {
	for _, secret := range secrets {
		text = withoutSecret(text, strings.TrimSpace(secret))
	}
	for _, pattern := range keyLike {
		replacement := redacted
		if pattern.NumSubexp() > 0 {
			replacement = "${1}" + redacted
		}
		text = pattern.ReplaceAllString(text, replacement)
	}
	return longWord.ReplaceAllStringFunc(text, func(word string) string {
		if strings.ContainsAny(word, "0123456789") && strings.ContainsFunc(word, unicode.IsLetter) {
			return redacted
		}
		return word
	})
}

// withoutSecret takes out every part of the secret that is long enough to tell something.
func withoutSecret(text, secret string) string {
	if len(secret) < minTail {
		return text // it would match everywhere
	}
	part := min(minPart, len(secret))
	parts := map[string]bool{}
	for i := 0; i+part <= len(secret); i++ {
		parts[secret[i:i+part]] = true
	}
	var out strings.Builder
	for at := 0; at < len(text); {
		n := 0
		switch {
		case at+part <= len(text) && parts[text[at:at+part]]:
			n = longestPart(text[at:], secret)
		case isTail(text, at, secret):
			n = len(tailWord(text[at:]))
		}
		if n == 0 {
			out.WriteByte(text[at])
			at++
			continue
		}
		out.WriteString(redacted)
		at += n
	}
	return out.String()
}

// longestPart is the length of the longest part of secret that text begins with.
func longestPart(text, secret string) int {
	longest := 0
	for from := range len(secret) {
		n := 0
		for n < len(text) && from+n < len(secret) && text[n] == secret[from+n] {
			n++
		}
		longest = max(longest, n)
	}
	return longest
}

func isWord(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func tailWord(text string) string {
	n := 0
	for n < len(text) && isWord(text[n]) {
		n++
	}
	return text[:n]
}

// isTail says that a word begins at the place which is the end of the secret.
func isTail(text string, at int, secret string) bool {
	if at > 0 && isWord(text[at-1]) {
		return false
	}
	word := tailWord(text[at:])
	return len(word) >= minTail && strings.HasSuffix(secret, word)
}
