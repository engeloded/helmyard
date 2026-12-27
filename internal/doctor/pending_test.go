package doctor

import (
	"context"
	"strings"
	"testing"
)

func TestAgentsThatWaitForARestartAndAMissingDefaultAreSaid(t *testing.T) {
	r := &run{o: Options{}}
	r.unusedDefault("")
	r.agents(context.Background(), []AgentState{{Name: "fresh", Pending: true}})
	r.unusedDefault("work")
	said := ""
	for _, c := range r.checks {
		said += c.String() + "\n"
	}
	for _, want := range []string{"restart Helmyard to use it", "the default agent work cannot be used"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in %s", want, said)
		}
	}
	if len(r.checks) != 2 {
		t.Error(said)
	}
}
