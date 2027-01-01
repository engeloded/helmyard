package doctor

import (
	"context"
	"strings"
	"testing"
)

func TestAnAddressThatIsWaitedForIsSaid(t *testing.T) {
	r := &run{o: Options{}}
	r.waits("")
	r.waits("10.8.0.20:7171")
	const want = "warning network: SessionBay waits for 10.8.0.20:7171, an address that this machine does not have now. Until then it is reached directly only from this machine (fix: bring the address up, such as by starting its VPN, or choose another: sessionbay network)"
	if len(r.checks) != 1 || r.checks[0].String() != want {
		t.Error(r.checks)
	}
}

func TestAgentsThatWaitForARestartAndAMissingDefaultAreSaid(t *testing.T) {
	r := &run{o: Options{}}
	r.unusedDefault("")
	r.agents(context.Background(), []AgentState{{Name: "fresh", Pending: true}})
	r.unusedDefault("work")
	said := ""
	for _, c := range r.checks {
		said += c.String() + "\n"
	}
	for _, want := range []string{"restart SessionBay to use it", "the default agent work cannot be used"} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in %s", want, said)
		}
	}
	if len(r.checks) != 2 {
		t.Error(said)
	}
}
