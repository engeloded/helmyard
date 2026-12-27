package config

import (
	"slices"
	"strings"
	"testing"
)

const jiraBase = "tasks:\n  mode: jira\n  email: a@example.com\n  token: {env: T}\n"

func TestTasksDefaultsAndCloudID(t *testing.T) {
	c := loaded(t, jiraBase+"  site: https://x.example/\n")
	if c.Tasks.Site != "https://x.example" || c.Tasks.CloudID != "" ||
		c.Tasks.MyTickets != "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC" {
		t.Errorf("%+v", c.Tasks)
	}
	c = loaded(t, jiraBase+"  site: https://x.example\n  cloud_id: 0a1b-2C\n  my_tickets: mine\n")
	if c.Tasks.CloudID != "0a1b-2C" || c.Tasks.MyTickets != "mine" {
		t.Errorf("%+v", c.Tasks)
	}
}

func TestSiteIsAnOriginAndCloudIDPlain(t *testing.T) {
	for _, extra := range []string{
		"  site: https://x.example/jira\n", "  site: https://x.example//\n", "  site: \"https://x.example?a=1\"\n",
		"  site: \"https://x.example#a\"\n", "  site: https://u@x.example\n",
		"  site: https://x.example\n  cloud_id: ../x\n", "  site: https://x.example\n  cloud_id: \"a b\"\n",
	} {
		if _, err := load(t, jiraBase+extra); err == nil {
			t.Errorf("accepted %q", extra)
		}
	}
}

func TestActionsWithoutTasksWarn(t *testing.T) {
	warned := func(c *Config) bool {
		return slices.ContainsFunc(c.Warnings, func(w string) bool { return strings.Contains(w, "tasks.mode is off") })
	}
	if !warned(loaded(t, "actions:\n  a: {}\n")) {
		t.Error("no warning")
	}
	if warned(loaded(t, jiraBase+"  site: https://x.example\nactions:\n  a: {}\n")) || warned(loaded(t, "")) {
		t.Error("warned")
	}
}
