package agentconf

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Claude Code also blocks servers by their command or address, as deniedMcpServers says. Such a rule
// can be for many servers, so it is told and not changed here.

const (
	blockedNote = "A rule for its command or address in " + denied + " blocks it. Change that in the file."
	unsureNote  = "A rule for commands or addresses in " + denied + " may block it: a variable decides."
)

// blockedByRule compares a server's entry with the rules that name no server.
func blockedByRule(doc map[string]any, entry any) (blocked bool, note string) {
	rules, _ := doc[denied].([]any)
	server, _ := entry.(map[string]any)
	address, _ := server["url"].(string)
	command, _ := server["command"].(string)
	line := []any{command}
	args, _ := server["args"].([]any)
	line = append(line, args...)
	for _, one := range rules {
		rule, _ := one.(map[string]any)
		matches, sure := false, true
		if pattern, ok := rule["serverUrl"].(string); ok && address != "" {
			matches, sure = matchesURL(pattern, address)
		} else if want, ok := rule["serverCommand"].([]any); ok && command != "" {
			matches = slices.Equal(want, line)
			sure = !hasVariable(want) && !hasVariable(line)
		}
		if matches {
			return true, blockedNote
		}
		if !sure {
			note = unsureNote
		}
	}
	return false, note
}

func hasVariable(line []any) bool {
	return slices.ContainsFunc(line, func(word any) bool { text, _ := word.(string); return strings.Contains(text, "${") })
}

var urlPattern = regexp.MustCompile(`^([^:/]+)://(\[[^\]]*\]|[^/:?#]+)(?::([^/?#]+))?(.*)$`)

// matchesURL follows Claude Code's rules for the patterns. sure is false when it cannot be told.
func matchesURL(pattern, address string) (matches, sure bool) {
	if strings.Contains(pattern+address, "${") {
		return false, false
	}
	p := urlPattern.FindStringSubmatch(pattern)
	u, err := url.Parse(address)
	if p == nil || err != nil {
		return false, false
	}
	scheme := strings.ToLower(u.Scheme)
	usual := map[string]string{"https": "443", "wss": "443", "http": "80", "ws": "80"}[scheme]
	port := u.Port()
	if port == "" {
		port = usual
	}
	wantPort := p[3]
	if wantPort == "" {
		if wantPort = usual; strings.Contains(p[2], "*") {
			wantPort = "*"
		}
	}
	host := func(name string) string { return strings.TrimSuffix(strings.ToLower(strings.Trim(name, "[]")), ".") }
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return glob(strings.ToLower(p[1]), scheme) && glob(host(p[2]), host(u.Hostname())) && glob(wantPort, port) && (p[4] == "" || glob(p[4], path)), true
}

func glob(pattern, text string) bool {
	return regexp.MustCompile(`^(?s:` + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`) + `)$`).MatchString(text)
}
