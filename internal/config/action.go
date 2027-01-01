package config

import (
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/engeloded/sessionbay/internal/store"
)

// defaultPrompt is only the key: other people can write a ticket's text, so putting it in a
// prompt could steer the agent.
const defaultPrompt = "{key}"

// Action is a button that starts a session for a ticket.
type Action struct {
	Name, Label string
	For         Match
	Prompt      map[store.Harness]string // one for each harness
	Agent       string
	AfterReboot store.Recovery
}

// Match says which tickets an action is for. Each empty list matches all.
type Match struct{ Type, Project, Label, Status []string }

// ActionDefault is what an action's sessions do after a reboot, "" when it does not say.
func (c *Config) ActionDefault(name string) store.Recovery {
	i := slices.IndexFunc(c.Actions, func(a Action) bool { return a.Name == name })
	if i < 0 {
		return ""
	}
	return c.Actions[i].AfterReboot
}

func (r *reader) actions(n *yaml.Node, f field) (out []Action) {
	r.entries(n, f, func(name string, key, value *yaml.Node, at field) {
		r.name(key, at, name)
		a := Action{Name: name, Label: name, Prompt: map[store.Harness]string{store.HarnessClaude: defaultPrompt, store.HarnessCodex: defaultPrompt}}
		r.mapping(value, at, keys{
			"label":        r.into(&a.Label),
			"for":          func(n *yaml.Node, f field) { r.match(n, f, &a.For) },
			"prompt":       func(n *yaml.Node, f field) { r.prompt(n, f, a.Prompt) },
			"agent":        r.into(&a.Agent),
			"after_reboot": oneOf(r, &a.AfterReboot, recoveries...),
		})
		out = append(out, a)
	})
	return out
}

func (r *reader) match(n *yaml.Node, f field, m *Match) {
	values := func(to *[]string) func(*yaml.Node, field) {
		return func(n *yaml.Node, f field) {
			switch n.Kind {
			case yaml.ScalarNode:
				if value, ok := r.text(n, f); ok {
					*to = []string{value}
				}
			case yaml.SequenceNode:
				r.list(n, f, func(_ *yaml.Node, value string) { *to = append(*to, value) })
			default:
				r.fail(n, f, "needs text or a list")
			}
		}
	}
	r.mapping(n, f, keys{"type": values(&m.Type), "project": values(&m.Project), "label": values(&m.Label), "status": values(&m.Status)})
}

var (
	placeholder  = regexp.MustCompile(`\{[A-Za-z_]+\}`)
	placeholders = []string{"{key}", "{url}", "{type}", "{project}", "{title}"}
)

func (r *reader) template(n *yaml.Node, f field) (string, bool) {
	text, ok := r.text(n, f)
	for _, found := range placeholder.FindAllString(text, -1) {
		if !slices.Contains(placeholders, found) {
			r.fail(n, f, "unknown placeholder %s", found)
		}
	}
	return text, ok
}

// prompt reads one template for all harnesses, or one for each.
func (r *reader) prompt(n *yaml.Node, f field, to map[store.Harness]string) {
	set := func(h store.Harness) func(*yaml.Node, field) {
		return func(n *yaml.Node, f field) {
			if text, ok := r.template(n, f); ok {
				to[h] = text
			}
		}
	}
	if n.Kind == yaml.MappingNode {
		r.mapping(n, f, keys{"claude": set(store.HarnessClaude), "codex": set(store.HarnessCodex)})
		return
	}
	if text, ok := r.template(n, f); ok {
		to[store.HarnessClaude], to[store.HarnessCodex] = text, text
	}
}
