package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// agentsHere looks for the agents in this terminal's PATH. Without a configuration it knows their
// own names only.
func agentsHere(c *config.Config) (found func(store.Harness) bool, codex func() (hooks.Codex, error)) {
	if c == nil {
		c = &config.Config{}
	}
	return func(h store.Harness) bool {
			return slices.ContainsFunc(c.Programs(h), func(name string) bool { _, err := exec.LookPath(name); return err == nil })
		}, func() (hooks.Codex, error) {
			return hooks.CodexAmong(c.Programs(store.HarnessCodex), exec.LookPath, os.Environ())
		}
}

// asSession gives this process the folders of the agents and the PATH that sessions get, which a command
// over SSH does not have by itself. What else is in the PATH of this terminal is looked at after that.
func asSession(stderr io.Writer) error {
	var login map[string]string
	var err error
	loginshell.UntilSignal(func(ctx context.Context) { login, err = supervisor.LoginEnv(ctx) })
	if err != nil {
		fmt.Fprintf(stderr, "warning: your login shell could not be asked (%v). Agents are looked for with this terminal's own\n"+
			"environment. If your profile sets CLAUDE_CONFIG_DIR or CODEX_HOME, check that the files named here are the right ones.\n", err)
	}
	for name, value := range login {
		if name == "PATH" {
			value += string(filepath.ListSeparator) + os.Getenv(name)
		}
		set := os.Setenv(name, value)
		if value == "" {
			set = os.Unsetenv(name)
		}
		if set != nil {
			return set
		}
	}
	return nil
}

// hooksCommand installs the agents' hooks, has Codex approve them, removes them or says how they are.
func hooksCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || !slices.Contains([]string{"install", "approve", "uninstall", "status"}, args[0]) {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	action := args[0]
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	if err := asSession(stderr); err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	files := hooks.DefaultFiles(home, os.Getenv)
	flags := flag.NewFlagSet("hooks "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "show the changes and write nothing")
	for i := range files {
		name, usage := "claude-settings", "Claude's settings file"
		if files[i].Harness == store.HarnessCodex {
			name, usage = "codex-hooks", "Codex's hooks file"
		}
		flags.StringVar(&files[i].Path, name, files[i].Path, usage)
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	program, err := hooks.Program(home)
	if err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	// One agent's unusable file does not keep the other from being served.
	var failed []error
	for _, file := range files {
		if err := hookFile(action, file, program, *dryRun, stdout); err != nil {
			failed = append(failed, err)
		}
	}
	if err := errors.Join(failed...); err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	return exitOK
}

func hookFile(action string, file hooks.File, program string, dryRun bool, stdout io.Writer) error {
	cfg, _, _ := loadConfig(io.Discard) // a bad one says nothing of where Codex is
	_, codex := agentsHere(cfg)
	setup := &hooks.Setup{Files: []hooks.File{file}, Program: program, Codex: codex}
	if action == "approve" {
		if file.Harness != store.HarnessCodex {
			return nil // Claude asks for no approval
		}
		return approveHooks(setup, file, dryRun, stdout)
	}
	if action == "status" {
		installed, err := hooks.Installed(file)
		if err != nil {
			return err
		}
		state := "not installed"
		if installed {
			state = "installed"
			if now := setup.Of(context.Background(), file); file.Harness == store.HarnessCodex {
				state += approvalWords[now.State]
			}
		}
		fmt.Fprintf(stdout, "%s: %s\n", file.Path, state)
		return nil
	}
	var result hooks.Result
	var err error
	if action == "install" {
		result, err = hooks.Install(file, program, dryRun)
	} else {
		result, err = hooks.Uninstall(file, dryRun)
	}
	if err != nil {
		return err
	}
	if !result.Changed {
		fmt.Fprintf(stdout, "%s: nothing to change\n", file.Path)
	}
	would := ""
	if dryRun {
		would = "would "
	}
	for _, change := range result.Changes {
		fmt.Fprintf(stdout, "%s: %s%s\n", file.Path, would, change)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(stdout, "%s: warning: %s\n", file.Path, warning)
	}
	return nil
}

// approvalWords are what status adds for Codex.
var approvalWords = map[hooks.State]string{
	hooks.StateOK: ", approved", hooks.StateMissing: ", for another program: run sessionbay hooks install",
	hooks.StateUnapproved: ", not approved: run sessionbay hooks approve", hooks.StateOff: ", turned off in Codex: type /hooks there",
	hooks.StateUnknown: ", approval not known: start codex and type /hooks",
}

func approveHooks(setup *hooks.Setup, file hooks.File, dryRun bool, stdout io.Writer) error {
	ctx := context.Background()
	now := setup.Of(ctx, file)
	switch now.State {
	case hooks.StateOK, hooks.StateOff:
		fmt.Fprintf(stdout, "%s: nothing to approve\n", file.Path)
		return nil
	case hooks.StateMissing:
		return errors.New("the hooks are not installed: run sessionbay hooks install")
	case hooks.StateUnapproved:
	default:
		return fmt.Errorf("%s. Start codex and type /hooks to approve them there", now.Why)
	}
	would := ""
	if dryRun {
		would = "would "
	}
	for _, line := range now.Plan {
		fmt.Fprintf(stdout, "%s: %s%s\n", file.Path, would, line)
	}
	if dryRun {
		return nil
	}
	if err := setup.Approve(ctx, now.Plan); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: Codex keeps the approval here\n", filepath.Join(filepath.Dir(file.Path), "config.toml"))
	return nil
}
