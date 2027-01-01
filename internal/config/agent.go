package config

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const (
	// codexProvider is the name under which a Codex agent's base URL is defined.
	codexProvider = "sessionbay"
	// codexKeyEnv is the variable that provider takes its key from.
	codexKeyEnv = "SESSIONBAY_AGENT_KEY"
	// claudeKeyEnv is the variable that Claude takes its own key from.
	claudeKeyEnv = "ANTHROPIC_API_KEY"
)

// Agent is one configured agent.
type Agent struct {
	Name    string
	Harness store.Harness
	Command []string // empty means the harness's program
	Models  []string // the first is the default
	BaseURL string
	APIKey  *SecretRef
}

// Agent returns the agent of that name.
func (c *Config) Agent(name string) (Agent, bool) {
	i := slices.IndexFunc(c.Agents, func(a Agent) bool { return a.Name == name })
	if i < 0 {
		return Agent{}, false
	}
	return c.Agents[i], true
}

// Names reports whether the file itself names this agent, and not only the defaults.
func (c *Config) Names(agent string) bool {
	return slices.Contains(c.Given, "agents."+agent) || slices.Contains(c.Given, "default_agent") && c.DefaultAgent == agent
}

// Programs are what an agent of this kind can be started with: the program's own name, and those
// that the agents name.
func (c *Config) Programs(h store.Harness) []string {
	out := []string{string(h)}
	for _, a := range c.Agents {
		if a.Harness == h && len(a.Command) > 0 && !slices.Contains(out, a.Command[0]) {
			out = append(out, a.Command[0])
		}
	}
	return out
}

// Resolve is the agent ready to be started, with its key read now. It is a
// supervisor.Resolver.
func (c *Config) Resolve(ctx context.Context, name string) (supervisor.AgentSpec, error) {
	agent, ok := c.Agent(name)
	if !ok {
		return supervisor.AgentSpec{}, fmt.Errorf("config: there is no agent %q", name)
	}
	key := ""
	if agent.APIKey != nil {
		var err error
		if key, err = agent.APIKey.Read(ctx); err != nil {
			return supervisor.AgentSpec{}, fmt.Errorf("config: agent %q: %w", name, err)
		}
	}
	spec := supervisor.AgentSpec{Name: agent.Name, Harness: agent.Harness, Command: slices.Clone(agent.Command), OtherProvider: agent.BaseURL != ""}
	if agent.Harness == store.HarnessCodex {
		spec = codexSpec(spec, agent.BaseURL, key)
		spec.UpdateCheck = c.Updates.Codex
	} else {
		spec = claudeSpec(spec, agent, key)
	}
	spec.Unset = append(spec.Unset, c.Withheld()...)
	return spec, nil
}

func claudeSpec(spec supervisor.AgentSpec, agent Agent, key string) supervisor.AgentSpec {
	env := map[string]string{}
	if agent.BaseURL != "" {
		env["ANTHROPIC_BASE_URL"] = agent.BaseURL
		// Claude also calls models in the background, by names another provider may not have.
		if len(agent.Models) > 0 {
			for _, family := range []string{"OPUS", "SONNET", "HAIKU"} {
				env["ANTHROPIC_DEFAULT_"+family+"_MODEL"] = agent.Models[0]
			}
		}
	}
	if len(env) > 0 {
		spec.Env = env
	}
	switch {
	case agent.BaseURL == "" || agent.APIKey != nil && agent.APIKey.Env == claudeKeyEnv:
		if key != "" {
			spec.Secrets = map[string]string{claudeKeyEnv: key}
		}
	default:
		if key != "" {
			spec.Secrets = map[string]string{"ANTHROPIC_AUTH_TOKEN": key}
		}
		// A key the user's shell exports is for Anthropic, and would go to the other provider.
		// An agent that names that variable as its api_key wants just that.
		spec.Unset = []string{claudeKeyEnv}
	}
	return spec
}

// codexSpec defines a provider on the command line, since Codex takes no base URL from the
// environment.
func codexSpec(spec supervisor.AgentSpec, baseURL, key string) supervisor.AgentSpec {
	if baseURL == "" {
		return spec
	}
	if len(spec.Command) == 0 {
		spec.Command = []string{"codex"}
	}
	prefix := "model_providers." + codexProvider + "."
	options := []string{"model_provider=" + codexProvider, prefix + "name=" + codexProvider, prefix + "base_url=" + strconv.Quote(baseURL)}
	if key != "" {
		options = append(options, prefix+"env_key="+codexKeyEnv)
		spec.Secrets = map[string]string{codexKeyEnv: key}
	}
	for _, option := range options {
		spec.Command = append(spec.Command, "-c", option)
	}
	return spec
}

func (r *reader) agents(n *yaml.Node, f field) (out []Agent) {
	r.entries(n, f, func(name string, key, value *yaml.Node, at field) {
		r.name(key, at, name)
		out = append(out, r.agent(name, key, value, at))
	})
	if n.Kind == yaml.MappingNode && len(n.Content) == 0 {
		r.fail(n, f, "needs at least one agent")
	}
	return out
}

func (r *reader) agent(name string, key, n *yaml.Node, f field) Agent {
	a := Agent{Name: name}
	r.mapping(n, f, keys{
		"harness": oneOf(r, &a.Harness, store.HarnessClaude, store.HarnessCodex),
		"command": func(n *yaml.Node, f field) { a.Command = r.commandLine(n, f) },
		"models": func(n *yaml.Node, f field) {
			r.list(n, f, func(item *yaml.Node, model string) {
				if model == "" || strings.HasPrefix(model, "-") {
					r.fail(item, f, "a model cannot be empty or start with a dash")
					return
				}
				a.Models = append(a.Models, model)
			})
		},
		"base_url": func(n *yaml.Node, f field) {
			value, ok := r.text(n, f)
			if !ok {
				return
			}
			if _, ok := webURL(value, "http", "https"); !ok {
				r.fail(n, f, "needs an http or https URL without user info")
				return
			}
			a.BaseURL = value
		},
		"api_key": func(n *yaml.Node, f field) {
			ref := r.secret(n, f)
			a.APIKey = &ref
		},
	})
	if n.Kind == yaml.MappingNode && r.at[f.path+".harness"] == nil {
		r.fail(key, f.child("harness"), "is required")
	}
	if at := r.at[f.path+".api_key"]; at != nil && a.Harness == store.HarnessCodex && r.at[f.path+".base_url"] == nil {
		r.fail(at, f.child("api_key"), "a Codex agent needs base_url for a key of its own")
	}
	return a
}

// commandLine reads a command that may also be written as one line. A command that prints a key
// is not read so: a key that was pasted there would be taken for a program.
func (r *reader) commandLine(n *yaml.Node, f field) []string {
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" {
		words, err := splitCommand(n.Value)
		switch {
		case err != nil:
			r.fail(n, f, "%s", err)
		case len(words) == 0:
			r.fail(n, f, "is empty")
		default:
			words[0] = r.program(n, f, words[0])
		}
		return words
	}
	return r.command(n, f)
}

// command reads a program and its first arguments. The program is a plain name, which is
// looked up, or an absolute path.
func (r *reader) command(n *yaml.Node, f field) (out []string) {
	r.list(n, f, func(item *yaml.Node, value string) {
		if len(out) == 0 {
			value = r.program(item, f, value)
		}
		out = append(out, value)
	})
	if n.Kind == yaml.SequenceNode && len(n.Content) == 0 {
		r.fail(n, f, "is empty")
	}
	return out
}

func (r *reader) program(n *yaml.Node, f field, value string) string {
	rest, inHome := strings.CutPrefix(value, "~/")
	switch {
	case inHome:
		return filepath.Join(r.home, rest)
	case value == "" || (strings.ContainsRune(value, '/') && !filepath.IsAbs(value)):
		r.fail(n, f, "the program needs an absolute path, ~/ or a plain name")
	}
	return value
}
