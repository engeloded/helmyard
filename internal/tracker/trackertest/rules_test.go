package trackertest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// breaks names, for each way in which the fake can break a rule, the case that has to fail then.
var breaks = map[string]string{
	"declares more": "refused lists", "frees a list": "refused values",
	"ignores the limit": "pages", "ignores a filter": "pages", "skips a row": "pages", "puts none first": "sorts", "counts a cut list": "cut",
	"reads all of a large source": "large", "miscounts": "groups", "takes words for a query": "hostile", "takes a star for all": "hostile",
	"counts rows for a place": "moving", "does not compare the values": "move with values", "takes a move for done": "move with values",
	"clears what was not touched": "move with values", "sends twice": "move without an answer", "goes back to another value": "back",
	"does not compare an own field": "own", "same words": "same names", "has a form without a title": "form", "does not say what it lost": "form",
	"offers what is outside": "borders", "takes what is outside": "borders", "reads what was moved away": "borders",
	"puts the reason into its words": "silent", "logs a title": "silent",
	"ignores every": "every", "says a priority only by its label": "values beside labels", "shows the key of a ticket that moved away": "moved at once", "gives no key and does not say unread": "moved at once", "lets a key past the filters": "hidden", "does not find a hidden ticket by its key alone": "hidden",
	"does not say that it finds direct ones": "direct", "declares a filter without values": "declared", "keeps the time of a date": "between",
	"joins a search without parentheses": "raw", "takes me for everybody": "me", "lists what is hidden": "hidden", "cannot find a hidden key": "hidden",
	"gets a level wrong": "types", "drops those without a value": "not", "leaves nothing out": "not", "leaves the ends out": "between",
	"compares numbers as words": "between", "does not find a filter by its id": "more filters", "ignores a found filter": "more filters",
	"does not turn a sort round": "flip", "ignores a search of its own": "raw", "lets a search out": "raw", "counts a search of its own": "raw", "says that nothing holds": "tree", "frees nothing": "order view",
	"groups by what is no filter": "declared", "takes a made-up move": "move beyond what is asked", "takes a field that is not asked": "move beyond what is asked",
	"takes any value": "move beyond what is asked", "forgets what is required": "move beyond what is asked", "trusts an old look": "move beyond what is asked",
	"says what is there in its words": "silent",
	"lets no ticket change a field":   "change", "drops members": "change",
	"writes in a check": "check", "sends the login elsewhere": "check", "sends a refused login again": "refused login",
}

const breakEnv = "TRACKERTEST_BREAK"

func TestTheFakeKeepsTheRules(t *testing.T) {
	runMore(t, fakeWorld(""))
	RunCheck(t, checkWorld(""))
	changes(t, "")
	// A case that is not run proves nothing.
	shared := started(t, fakeWorld(""))
	for _, c := range mores {
		if !c.when(shared) {
			t.Errorf("the fake does not try %q", c.name)
		}
	}
}

// changes runs the case "change" alone, as the fake is not whole enough for the other old ones.
func changes(t *testing.T, broken string) {
	t.Helper()
	t.Run("change", started(t, fakeWorld(broken)).change)
}

// TestBroken runs the cases with a rule switched off, in a process of its own: it has to fail.
func TestBroken(t *testing.T) {
	broken := os.Getenv(breakEnv)
	switch breaks[broken] {
	case "":
		return
	case "check", "refused login":
		RunCheck(t, checkWorld(broken))
	case "change":
		changes(t, broken)
	default:
		runMore(t, fakeWorld(broken))
	}
}

func TestEachCaseFailsWhenItsRuleIsBroken(t *testing.T) {
	for broken, name := range breaks {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			run := exec.Command(os.Args[0], "-test.run=^TestBroken$/^"+strings.ReplaceAll(name, " ", "_")+"$")
			run.Env = append(os.Environ(), breakEnv+"="+broken)
			out, err := run.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "--- FAIL: TestBroken/"+strings.ReplaceAll(name, " ", "_")) {
				t.Errorf("the case %q does not fail: %v\n%s", name, err, out)
			}
		})
	}
}
