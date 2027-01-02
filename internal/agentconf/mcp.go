package agentconf

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
)

// Server is an MCP server of an agent, with nothing that can hold a key: no argument, variable,
// header, or path of an address.
type Server struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
	// Target is the program's name or the address's host.
	Target string `json:"target"`
	// Fixed means that it is only changed in the file.
	Fixed bool `json:"fixed,omitempty"`
	// Blocked means that a rule about its command or address keeps it off, whatever its name.
	Blocked bool   `json:"blocked,omitempty"`
	Note    string `json:"note,omitempty"`
}

// ServerChange adds a server, removes one, or turns it on or off.
type ServerChange struct {
	Name string `json:"name"`
	Do   string `json:"do"` // on | off | add | remove
	// URL or Command are what is added. Variable names the environment variable with its key.
	URL      string   `json:"url"`
	Command  []string `json:"command"`
	Variable string   `json:"variable"`
}

var (
	serverName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)
	variable   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,99}$`)
	// keyArgument matches an argument that gives a key along, with a space for the next argument.
	keyArgument = regexp.MustCompile(`(?i)(?:\b|_)(?:api|access)?(?:key|token|secret|password|passwd|bearer|authorization)["']?(?:\s*[:=]\s*|\s+)(?:bearer\s+)?["']?[^\s$"'-][^\s"']{5,}`)
)

// serverOf shows a server's entry, of which both agents call the parts the same.
func serverOf(name string, entry any) Server {
	out := Server{Name: name, On: true, Fixed: !serverName.MatchString(name)}
	m, _ := entry.(map[string]any)
	if address, _ := m["url"].(string); address != "" {
		out.Target = "an address"
		if u, err := url.Parse(address); err == nil && u.Hostname() != "" {
			out.Target = u.Hostname()
		}
		return out
	}
	command, _ := m["command"].(string)
	out.Target = "a command"
	if base := filepath.Base(command); command != "" && !strings.ContainsAny(base, " =") && config.KeyLine([]byte(base)) == 0 {
		out.Target = base
	}
	return out
}

func serversOf(entries any) []Server {
	all, _ := entries.(map[string]any)
	out := []Server{}
	for name, entry := range all {
		if config.KeyLine([]byte(name)) == 0 {
			out = append(out, serverOf(name, entry))
		}
	}
	slices.SortFunc(out, func(a, b Server) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// checkServers refuses what cannot be done with the servers that are there.
func checkServers(have []Server, changes []ServerChange) error {
	seen := map[string]bool{}
	for _, c := range changes {
		i := slices.IndexFunc(have, func(s Server) bool { return s.Name == c.Name })
		switch {
		case !serverName.MatchString(c.Name):
			return invalid("an MCP server's name has letters, digits, - and _")
		case seen[c.Name]:
			return invalid("the MCP server %s is changed twice", c.Name)
		case c.Do == "add" && i >= 0:
			return invalid("there is an MCP server %s already", c.Name)
		case c.Do != "add" && i < 0:
			return invalid("there is no MCP server %s", c.Name)
		case c.Do == "on" && have[i].Blocked:
			return invalid("%s: %s", c.Name, have[i].Note)
		case !slices.Contains([]string{"on", "off", "add", "remove"}, c.Do):
			return invalid("an MCP server is added, removed or turned on or off")
		}
		seen[c.Name] = true
		if c.Do == "add" {
			if err := c.check(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c ServerChange) check() error {
	if (c.URL == "") == (len(c.Command) == 0) {
		return invalid("an MCP server needs an address or a command")
	}
	if c.Variable != "" && (!variable.MatchString(c.Variable) || config.LooksPasted(c.Variable)) {
		return invalid("name the variable that holds the key, not the key itself")
	}
	const holdsKey = "this seems to hold a key: leave it out and name a variable that has it"
	if c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" || strings.ContainsAny(c.URL, " \t\r\n") {
			return invalid("an MCP server's address starts with https:// or http://")
		}
		if u.User != nil || config.KeyLine([]byte(c.URL)) > 0 || keyArgument.MatchString(u.RawQuery) || slices.ContainsFunc(partsOf(c.URL), config.LooksPasted) {
			return invalid("%s", holdsKey)
		}
		return nil
	}
	line := strings.Join(c.Command, " ")
	switch {
	case strings.TrimSpace(c.Command[0]) == "" || strings.HasPrefix(c.Command[0], "-") || strings.ContainsAny(line, "\x00\r\n"):
		return invalid("an MCP server's command starts with a program")
	case config.KeyLine([]byte(line)) > 0 || keyArgument.MatchString(line) || slices.ContainsFunc(c.Command, argumentHoldsKey):
		return invalid("%s", holdsKey)
	}
	return nil
}

func partsOf(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("/&=?#@:,; ", r) })
}

var (
	userInfo = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^/\s?#]*@`)
	// readable is a name out of words, such as a package's, which can have a number at their ends.
	readable = regexp.MustCompile(`^[a-z]{1,15}\d{0,3}(?:[-_.](?:[a-z]{1,15}\d{0,3}|\d{1,4}))*$`)
)

func argumentHoldsKey(arg string) bool {
	return userInfo.MatchString(arg) || slices.ContainsFunc(partsOf(arg), func(part string) bool {
		return config.LooksPasted(part) && !readable.MatchString(part)
	})
}

// entry is the server as the agent keeps it.
func (c ServerChange) entry(h store.Harness) map[string]any {
	out := map[string]any{}
	if c.URL != "" {
		out["url"] = c.URL
	} else {
		out["command"], out["args"] = c.Command[0], append([]string{}, c.Command[1:]...)
	}
	if h == store.HarnessCodex {
		switch {
		case c.Variable == "":
		case c.URL != "":
			out["bearer_token_env_var"] = c.Variable
		default:
			out["env_vars"] = []string{c.Variable}
		}
		return out
	}
	out["type"] = "stdio"
	if c.URL != "" {
		out["type"] = "http"
	}
	switch {
	case c.Variable == "":
	case c.URL != "":
		out["headers"] = map[string]string{"Authorization": "Bearer ${" + c.Variable + "}"}
	default:
		out["env"] = map[string]string{c.Variable: "${" + c.Variable + "}"}
	}
	return out
}

// risk is said before a server is added.
func (c ServerChange) risk() string {
	if c.Do != "add" || c.URL != "" {
		return ""
	}
	return "Every new session of the agent runs the command of " + c.Name + ", as you."
}
