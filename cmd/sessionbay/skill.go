package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/store"
)

// skillWords are what status says.
var skillWords = map[agentskill.State]string{
	agentskill.StateOK: "installed", agentskill.StateMissing: "not installed",
	agentskill.StateOld:    "installed, from another version: run sessionbay skill install ", // and the agent
	agentskill.StateEdited: "installed, and edited by hand",
	agentskill.StateLinked: "installed through a link, which is not changed",
}

// skillCommand installs the skill that tells the agents how to use this command, removes it or says how it is.
func skillCommand(args []string, stdout, stderr io.Writer) int {
	wrong := func() int {
		fmt.Fprint(stderr, usageOf("skill"))
		return exitUsage
	}
	if len(args) == 1 && slices.Contains(helpFlags, args[0]) {
		fmt.Fprint(stdout, usageOf("skill"))
		return exitOK
	}
	if len(args) == 0 || !slices.Contains([]string{"install", "uninstall", "status"}, args[0]) {
		return wrong()
	}
	flags := flag.NewFlagSet("skill "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "show the changes and write nothing")
	// The flag may stand before and after the agents.
	var agents []string
	for rest := args[1:]; ; {
		if flags.Parse(rest) != nil {
			return wrong()
		}
		if flags.NArg() == 0 {
			break
		}
		agents, rest = append(agents, flags.Arg(0)), flags.Args()[1:]
	}
	if slices.ContainsFunc(agents, func(name string) bool {
		return !slices.Contains([]string{string(store.HarnessClaude), string(store.HarnessCodex)}, name)
	}) {
		return wrong()
	}
	if err := skillFiles(args[0], agents, *dryRun, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	return exitOK
}

func skillFiles(action string, agents []string, dryRun bool, stdout, stderr io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := asSession(stderr); err != nil {
		return err
	}
	cfg, _, _ := loadConfig(io.Discard) // a bad one says nothing of where the agents are
	here, _ := agentsHere(cfg)
	var failed []error
	served := false
	files := agentskill.LinksLast(agentskill.DefaultFiles(home, os.Getenv))
	for _, file := range files {
		// Without a name it is for the agents of this machine. What is there can always be removed.
		if len(agents) > 0 && !slices.Contains(agents, string(file.Harness)) || len(agents) == 0 && action == "install" && !here(file.Harness) {
			continue
		}
		served = true
		if err := skillFile(action, file, dryRun, stdout); err != nil {
			failed = append(failed, err)
		}
	}
	if !served {
		return errors.New("neither Claude Code nor Codex is found on this machine")
	}
	if agentskill.Shared(files) {
		fmt.Fprintln(stdout, "A link makes one folder of both agents' skills, so this counts for Claude Code and Codex.")
	}
	if action == "install" && len(failed) == 0 {
		cost := agentskill.CostOf()
		fmt.Fprintf(stdout, "It adds about %d tokens to every session of these agents, also outside SessionBay, and about %d more when an agent reads it.\n"+
			"Messages to other sessions, and sessions that an agent starts, use far more.\n"+
			"To take it out: sessionbay skill uninstall\n", cost.Always, cost.Used)
	}
	return errors.Join(failed...)
}

func skillFile(action string, file agentskill.File, dryRun bool, stdout io.Writer) error {
	now := agentskill.Of(file)
	say := func(text string) { fmt.Fprintf(stdout, "%s: %s\n", file.Path, text) }
	switch {
	case action == "status" && now.State == agentskill.StateBlocked:
		say("not installed: " + now.Why)
		return nil
	case action == "status":
		words := skillWords[now.State]
		if now.State == agentskill.StateOld {
			words += string(file.Harness)
		}
		say(words)
		return nil
	case now.State == agentskill.StateLinked:
		say("nothing to change: " + now.Why)
		return nil
	case now.State == agentskill.StateBlocked && action == "uninstall":
		say("nothing to change: " + now.Why)
		return nil
	case now.State == agentskill.StateBlocked:
		return errors.New(now.Why)
	case now.State == agentskill.StateOK && action == "install", now.State == agentskill.StateMissing && action == "uninstall":
		say("nothing to change")
		return nil
	}
	what, do := "write the skill", agentskill.Install
	if action == "uninstall" {
		what, do = "remove the skill", agentskill.Remove
	}
	if now.State == agentskill.StateEdited {
		what += ", and keep a copy of your edits beside it"
	}
	if dryRun {
		say("would " + what)
		return nil
	}
	if err := do(file); err != nil {
		return err
	}
	say(what)
	return nil
}
