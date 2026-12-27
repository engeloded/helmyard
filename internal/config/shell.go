package config

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/supervisor"
)

// defaultShell is the user's own shell, else bash.
func defaultShell() []string {
	shell := os.Getenv("SHELL")
	if !filepath.IsAbs(shell) {
		shell = ""
	}
	return []string{cmp.Or(shell, "bash")}
}

// ShellSpec is what a session runs that is only a shell.
func (c *Config) ShellSpec() supervisor.AgentSpec {
	return supervisor.AgentSpec{
		Name: string(store.HarnessShell), Harness: store.HarnessShell, Command: slices.Clone(c.Shell), Unset: c.Withheld(),
	}
}

// Withheld are the variables that neither tmux nor anything in a session gets: the tokens of
// Jira and of ntfy are the daemon's alone.
func (c *Config) Withheld() (names []string) {
	if c.Tasks.Mode == TasksJira && c.Tasks.Token.Env != "" {
		names = append(names, c.Tasks.Token.Env)
	}
	if c.Alerts.Ntfy.TokenEnv != "" {
		names = append(names, c.Alerts.Ntfy.TokenEnv)
	}
	return names
}
