package pullurl

import (
	"regexp"
	"strings"
)

// Canonical accepts a GitHub.com pull request permalink and returns its canonical form.
func Canonical(text string) string {
	match := pullURL.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil || match[2] == "." || match[2] == ".." {
		return ""
	}
	return "https://github.com/" + strings.ToLower(match[1]) + "/" + strings.ToLower(match[2]) + "/pull/" + match[3]
}

var pullURL = regexp.MustCompile(`^(?i:https://github\.com)/([a-zA-Z0-9-]{1,39})/([a-zA-Z0-9_.-]{1,100})/pull/([1-9][0-9]{0,15})/?(?:[?#][^\s]*)?$`)
