package config

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestAgentCommandOfAnotherHarnessIsWarnedOf(t *testing.T) {
	for want, a := range map[string]Agent{
		"codex":  {Harness: store.HarnessClaude, Command: []string{"wrap", "--harness", "codex"}},
		"claude": {Harness: store.HarnessCodex, Command: []string{"/usr/bin/claude"}},
		"":       {Harness: store.HarnessClaude, Command: []string{"wrap", "--model", "codex"}},
	} {
		if got := otherHarness(a); got != want {
			t.Errorf("%v: %q, want %q", a.Command, got, want)
		}
	}
}
