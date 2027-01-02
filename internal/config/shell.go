package config

import (
	"os"
	"slices"

	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// defaultShell is the user's own login shell.
func defaultShell() []string { return []string{loginshell.Find(os.Getenv("SHELL"))} }

// ShellSpec is what a session runs that is only a shell.
func (c *Config) ShellSpec() supervisor.AgentSpec {
	return supervisor.AgentSpec{
		Name: string(store.HarnessShell), Harness: store.HarnessShell, Command: slices.Clone(c.Shell), Unset: c.Withheld(),
	}
}

// Withheld are the variables that neither tmux nor anything in a session gets: the tokens of
// Jira and of ntfy are the daemon's alone.
func (c *Config) Withheld() (names []string) {
	for _, token := range c.taskTokens() {
		if token.Env != "" && !slices.Contains(names, token.Env) {
			names = append(names, token.Env)
		}
	}
	if c.Alerts.Ntfy.TokenEnv != "" {
		names = append(names, c.Alerts.Ntfy.TokenEnv)
	}
	return names
}

// taskTokens are where the tokens of all projects are, whatever their mode, and that of the old block.
func (c *Config) taskTokens() (out []SecretRef) {
	all := []Tasks{c.OldTasks}
	for _, name := range c.ProjectOrder {
		all = append(all, c.Projects[name].Tasks)
	}
	for _, t := range all {
		if t.Token.settings() != nil {
			out = append(out, t.Token)
		}
	}
	return out
}
