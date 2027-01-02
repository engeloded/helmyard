package config

import (
	"slices"
	"testing"
)

func TestAgentsDoNotGetTheTokensVariable(t *testing.T) {
	t.Setenv("HY_JIRA", "x")
	c := loaded(t, "tasks: {mode: jira, site: \"https://x.example\", email: a@b, token: {env: HY_JIRA}}\n")
	spec, err := c.Resolve(t.Context(), "claude")
	if err != nil || !slices.Contains(spec.Unset, "HY_JIRA") {
		t.Fatal(spec.Unset, err)
	}
	c.OldTasks.Token = SecretRef{}
	if spec, _ := c.Resolve(t.Context(), "claude"); len(spec.Unset) != 0 {
		t.Fatal(spec.Unset)
	}
}
