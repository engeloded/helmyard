package supervisor

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestDecide(t *testing.T) {
	user := func(text string) harness.Name { return harness.Name{Text: text, Origin: harness.NameByUser} }
	of := func(origin harness.NameOrigin, text string) harness.Name {
		return harness.Name{Text: text, Origin: origin}
	}
	known := func(seen, wanted string) *store.AgentName {
		return &store.AgentName{Conversation: "c", Seen: seen, Wanted: wanted}
	}
	const keep = "\x00" // no new label
	long := strings.Repeat("é", maxLabel+5)
	for what, c := range map[string]struct {
		label        string
		known        *store.AgentName
		conversation string
		now          harness.Name
		sent         string
		want         *store.AgentName // nil for nothing to write
		take         string
	}{
		"no conversation yet":        {"l", nil, "", user("x"), "", nil, keep},
		"a renamed agent":            {"old", known("old", ""), "c", user("new"), "", known("new", ""), "new"},
		"the same name":              {"l", known("x", ""), "c", user("x"), "", nil, keep},
		"the same but for blanks":    {"l", known("a b", ""), "c", user("a\tb"), "", nil, keep},
		"a name the agent made":      {"l", known("", ""), "c", of(harness.NameUnattributed, "made"), "", known("made", ""), keep},
		"a name of a hook":           {"l", known("", ""), "c", of(harness.NameByHook, "hooked"), "", known("hooked", ""), keep},
		"no name is no rename":       {"l", known("x", ""), "c", harness.Name{}, "", nil, keep},
		"a taken name":               {"l", known("x", ""), "c", of(harness.NameAdjusted, "l-some-words"), "", known("l-some-words", ""), "l-some-words"},
		"wanted arrived by the hook": {"w", known("x", "w"), "c", of(harness.NameByHook, "w"), "", known("w", ""), keep},
		"wanted arrived at a start":  {"w", known("x", "w"), "c", user("w"), "", known("w", ""), keep},
		"wanted was taken":           {"w", known("x", "w"), "c", of(harness.NameAdjusted, "w-a-b"), "", known("w-a-b", ""), keep},
		"another hook fights":        {"w", known("x", "w"), "c", of(harness.NameByHook, "theirs"), "", known("theirs", ""), keep},
		"agent's own while wanted":   {"w", known("x", "w"), "c", of(harness.NameUnattributed, "made"), "", known("made", "w"), keep},
		"renamed there after here":   {"w", known("x", "w"), "c", user("there"), "", known("there", ""), "there"},
		"wanted still waits":         {"w", known("x", "w"), "c", user("x"), "", nil, keep},
		"wanted is there already":    {"w", known("w", "w"), "c", user("w"), "", known("w", ""), keep},
		"moved to a named one":       {"l", known("x", ""), "d", user("other"), "", &store.AgentName{Conversation: "d", Seen: "other"}, keep},
		"moved to an unnamed one":    {"l", known("x", "w"), "d", harness.Name{}, "", &store.AgentName{Conversation: "d", Wanted: "w"}, keep},
		"moved to one of that name":  {"w", known("x", "w"), "d", user("w"), "", &store.AgentName{Conversation: "d", Seen: "w"}, keep},
		"first look, unlabelled":     {"", nil, "c", user("x"), "", known("x", ""), "x"},
		"first look, labelled":       {"l", nil, "c", user("x"), "", known("x", ""), keep},
		"first Codex title":          {"", nil, "c", of(harness.NameUnattributed, "made"), "", known("made", ""), "made"},
		"first look, unnamed":        {"", nil, "c", harness.Name{}, "", known("", ""), keep},
		"our own name coming back":   {"new", known("x", "new"), "c", user("old"), "old", known("old", "new"), keep},
		"a long name of the agent":   {"l", known("", ""), "c", user(long), "", known(long, ""), long[:maxLabel*2]},
		"a name with what steers":    {"l", known("", ""), "c", user("a\x1b[1m\u202eb"), "", known("a\x1b[1m\u202eb", ""), "a [1m b"},
		"a name of nothing to show":  {"l", known("x", ""), "c", user("\u202e"), "", known("\u202e", ""), keep},
	} {
		next, label := decide(c.label, c.known, c.conversation, c.now, c.sent)
		if (next == nil) != (c.want == nil) || next != nil && *next != *c.want {
			t.Errorf("%s: %+v, want %+v", what, next, c.want)
		}
		got := keep
		if label != nil {
			got = *label
		}
		if got != c.take {
			t.Errorf("%s: label %q, want %q", what, got, c.take)
		}
	}
}

func TestRenamed(t *testing.T) {
	now := func(text string) harness.Name { return harness.Name{Text: text, Origin: harness.NameByUser} }
	known := &store.AgentName{Conversation: "c", Seen: "old", Wanted: "pending"}
	for what, c := range map[string]struct {
		label  string
		known  *store.AgentName
		readOf string // the conversation that was read, "" when nothing could be
		now    harness.Name
		sent   string
		want   store.AgentName
	}{
		"a new name":                {"mine", known, "c", now("old"), "", store.AgentName{Conversation: "c", Seen: "old", Wanted: "mine"}},
		"the agent's is read first": {"mine", known, "c", now("theirs"), "", store.AgentName{Conversation: "c", Seen: "theirs", Wanted: "mine"}},
		"the one it has":            {"old", known, "c", now("old"), "", store.AgentName{Conversation: "c", Seen: "old"}},
		"cleared":                   {"", known, "c", now("old"), "", store.AgentName{Conversation: "c", Seen: "old"}},
		"never looked at":           {"mine", nil, "c", now("x"), "", store.AgentName{Conversation: "c", Seen: "x", Wanted: "mine"}},
		"not readable":              {"mine", known, "", harness.Name{}, "", store.AgentName{Seen: "old", Wanted: "mine"}},
		"not readable, cleared":     {"", nil, "", harness.Name{}, "", store.AgentName{}},
		"another is on its way":     {"old", known, "c", now("old"), "pending", store.AgentName{Conversation: "c", Seen: "old", Wanted: "old"}},
	} {
		if got := renamed(c.label, c.known, c.readOf, c.now, c.sent); got != c.want {
			t.Errorf("%s: %+v, want %+v", what, got, c.want)
		}
	}
}

// nameModel is a session and its agent, of which only the rule connects the two.
type nameModel struct {
	codex bool

	conversation int
	agent        harness.Name

	label string
	known *store.AgentName
	// sent is the name that is on its way to a Codex.
	sent    string
	arrived bool
}

func (n *nameModel) id() string { return fmt.Sprint(n.conversation) }

func (n *nameModel) look(t *testing.T) (wrote bool) {
	t.Helper()
	sent := n.sent
	next, label := decide(n.label, n.known, n.id(), n.agent, sent)
	if label != nil {
		n.label = *label
	}
	if next != nil {
		n.known = next
	}
	if n.arrived {
		n.sent, n.arrived = "", false
	}
	return next != nil || label != nil
}

func (n *nameModel) here(name string) {
	next := renamed(name, n.known, n.id(), n.agent, n.sent)
	n.label, n.known = name, &next
}

// handOver is what the hook, or the request to Codex, does with what the ledger says. A request to
// Codex always follows a look, while the hook compares the name itself.
func (n *nameModel) handOver(t *testing.T) {
	t.Helper()
	if n.codex && n.sent == "" {
		n.look(t)
	}
	k := n.known
	if k == nil || k.Wanted == "" || k.Conversation != n.id() {
		return
	}
	if n.codex {
		if n.sent == "" {
			n.sent = k.Wanted
		}
		return
	}
	if harness.SameName(n.agent.Text, k.Seen) {
		n.agent = harness.Name{Text: k.Wanted, Origin: harness.NameByHook}
	}
}

func (n *nameModel) arrive() {
	if n.sent != "" && !n.arrived {
		n.agent, n.arrived = harness.Name{Text: n.sent, Origin: harness.NameByUser}, true
	}
}

// Whatever order renames of both sides, looks, handovers, restarts and moves come in, both names
// end as the last rename said, and then nothing more is written.
func TestTheLastRenameWins(t *testing.T) {
	for seed := range uint64(5000) {
		random := rand.New(rand.NewPCG(seed, 1))
		n := &nameModel{codex: seed%2 == 0}
		last, names, done := "", 0, []string{}
		for range 25 {
			step := random.IntN(7)
			switch step {
			case 0:
				names++
				last = fmt.Sprintf("here %d", names)
				n.here(last)
			case 1:
				if n.sent != "" {
					continue // at the very moment of a handover nobody can tell which came last
				}
				names++
				last = fmt.Sprintf("there %d", names)
				n.agent = harness.Name{Text: last, Origin: harness.NameByUser}
			case 2:
				if n.arrived || n.sent == "" {
					n.look(t)
				}
			case 3:
				n.handOver(t)
			case 4:
				n.arrive()
				if n.arrived {
					n.look(t)
				}
			case 5: // a restart loses what was on its way, once it is there
				if n.sent != "" && n.known.Wanted != n.sent {
					continue // renamed here again within that moment, too: it cannot be told apart
				}
				n.arrive()
				n.sent, n.arrived = "", false
			case 6: // /clear keeps the name, after a look as at most moments
				if n.sent == "" {
					n.look(t)
					n.conversation++
					n.look(t)
				}
			}
			done = append(done, fmt.Sprint(step))
		}
		for range 6 {
			n.arrive()
			n.look(t)
			n.handOver(t)
		}
		if n.label != last || last != "" && n.agent.Text != last {
			t.Fatalf("seed %d, steps %v: label %q, agent %q, last %q, %+v", seed, done, n.label, n.agent.Text, last, n.known)
		}
		if n.look(t) {
			t.Fatalf("seed %d: still writing: %+v", seed, n.known)
		}
	}
}
