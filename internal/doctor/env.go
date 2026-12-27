package doctor

import (
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/config"
)

var (
	proxies  = []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY"}
	prefixes = []string{"AWS_", "ANTHROPIC_", "CLAUDE_CODE_"}
)

// Names are the variables of environ, sorted and without their values, that an agent can
// depend on: proxies, those of the providers and those the configuration takes keys from.
// An empty one counts as not there. cfg can be nil.
func Names(environ []string, cfg *config.Config) []string {
	var keys []string
	if cfg != nil {
		for _, agent := range cfg.Agents {
			if agent.APIKey != nil && agent.APIKey.Env != "" {
				keys = append(keys, agent.APIKey.Env)
			}
		}
	}
	out := []string{}
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		wanted := slices.Contains(proxies, strings.ToUpper(name)) || slices.Contains(keys, name) ||
			slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
		if wanted && value != "" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// environment names what this terminal has and the daemon has not.
func (r *run) environment(daemon []string) {
	lacks := slices.DeleteFunc(Names(r.o.Environ, r.o.Config), func(name string) bool { return slices.Contains(daemon, name) })
	if len(lacks) == 0 {
		r.add(Check{Area: "environment", Level: OK, Message: "the daemon has what this terminal has for the agents"})
		return
	}
	r.add(Check{"environment", Warn,
		"this terminal has " + strings.Join(lacks, ", ") + " and the daemon has not, so agents do not get them; a tmux server that runs keeps its old environment",
		"export them in your login profile (~/.zprofile on a Mac), then " + r.o.Host.restart()})
}
