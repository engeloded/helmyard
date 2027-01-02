package config

import (
	"slices"
	"strings"
	"testing"
)

const jiraBase = "experimental: {jira: true}\ntasks:\n  mode: jira\n  email: a@example.com\n  token: {env: T}\n"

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

func TestJiraIsOffUntilTheExperimentIsOn(t *testing.T) {
	c := loaded(t, "tasks: {mode: jira}\nactions:\n  a: {}\n")
	if c.Tasks.Mode != TasksOff || c.Actions != nil || len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], "experimental.jira") {
		t.Errorf("%q %v %q", c.Tasks.Mode, c.Actions, c.Warnings)
	}
	if c := loaded(t, "actions:\n  a: {}\n"); c.Actions != nil || len(c.Warnings) != 0 {
		t.Errorf("%v %q", c.Actions, c.Warnings)
	}
}

func TestActionsWithoutTasksWarn(t *testing.T) {
	warned := func(c *Config) bool {
		return slices.ContainsFunc(c.Warnings, func(w string) bool { return strings.Contains(w, "tasks.mode is off") })
	}
	if !warned(loaded(t, "experimental: {jira: true}\nactions:\n  a: {}\n")) {
		t.Error("no warning")
	}
	if warned(loaded(t, jiraBase+"  site: https://x.example\nactions:\n  a: {}\n")) || warned(loaded(t, "")) {
		t.Error("warned")
	}
}

func TestTheOtherSources(t *testing.T) {
	c := loaded(t, "experimental: {github: true}\ntasks: {mode: github, boards: [someone/shop], write: true}\nactions:\n  a: {}\n")
	if c.Tasks.Mode != TasksGitHub || !c.Tasks.Write || !slices.Equal(c.Tasks.Boards, []string{"someone/shop"}) || len(c.Actions) != 1 || len(c.Warnings) != 0 {
		t.Errorf("%+v %q", c.Tasks, c.Warnings)
	}
	if got := c.TicketPattern.FindString("look at someone/shop#12 now"); got != "someone/shop#12" {
		t.Errorf("found %q", got)
	}
	if c := loaded(t, "experimental: {github: true}\ntasks: {mode: github}\nticket_pattern: \"X-[0-9]+\"\n"); c.TicketPattern.String() != "X-[0-9]+" {
		t.Error("the user's own pattern is lost")
	}
	if c := loaded(t, "experimental: {tasks: true}\ntasks: {mode: builtin}\n"); c.Tasks.Mode != TasksBuiltin || len(c.Warnings) != 0 {
		t.Errorf("%+v %q", c.Tasks, c.Warnings)
	}
	// Each needs its own switch.
	for text, need := range map[string]string{"experimental: {jira: true}\ntasks: {mode: github}\n": "experimental.github", "tasks: {mode: builtin}\n": "experimental.tasks"} {
		if c := loaded(t, text); c.Tasks.Mode != TasksOff || len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], need) {
			t.Errorf("%q %q", c.Tasks.Mode, c.Warnings)
		}
	}
	if got := (Experimental{Jira: true, Tasks: true}).Modes(); !slices.Equal(got, []string{TasksJira, TasksBuiltin}) {
		t.Error(got)
	}
}

func TestStartingMovesNoTicketUnlessAsked(t *testing.T) {
	const jira = jiraBase + "  site: https://x.example\n"
	for name, one := range map[string]struct {
		text string
		on   bool
		warn string
	}{
		"off by default":     {jira + "  write: true\n", false, ""},
		"on":                 {jira + "  write: true\n  start_moves_ticket: true\n", true, ""},
		"jira without write": {jira + "  start_moves_ticket: true\n", true, "tasks.write"},
		"github":             {"experimental: {github: true}\ntasks: {mode: github, write: true, start_moves_ticket: true}\n", true, "no status"},
		"own boards":         {"experimental: {tasks: true}\ntasks: {mode: builtin, start_moves_ticket: true}\n", true, ""},
	} {
		c := loaded(t, one.text)
		if c.Tasks.StartMoves != one.on || c.Settings().Tasks.StartMoves != one.on {
			t.Errorf("%s: %v", name, c.Tasks.StartMoves)
		}
		if got := strings.Join(c.Warnings, " "); one.warn == "" && got != "" || !strings.Contains(got, one.warn) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if _, err := load(t, jira+"  start_moves_ticket: soon\n"); err == nil {
		t.Error("accepted a word")
	}
}
