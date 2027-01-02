package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tmux"
)

func doctorCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print the checks as JSON")
	yes := flags.Bool("yes", false, "run the agents without asking")
	noAgents := flags.Bool("no-agents", false, "do not run the agents")
	agent := flags.String("agent", "", "check only this agent")
	fresh := flags.Bool("fresh", false, "send a login to Jira that it refused before")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 || *noAgents && (*yes || *agent != "") {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	cfg, _, configErr := loadConfig(io.Discard)
	sessionErr := asSession(stderr) // it judges what the sessions find, not this terminal
	host, dataDir, err := doctorHost(cfg)
	cwd, cwdErr := os.Getwd()
	if err := errors.Join(sessionErr, err, cwdErr); err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second signal ends it at once

	o := doctor.Options{
		Host: host, Environ: os.Environ(), NoAgents: *noAgents, FreshLogin: *fresh, Agent: *agent, Cwd: cwd,
		Progress: stdout, Confirm: confirmAgents(*yes, stderr),
		Emit: func(c doctor.Check) { fmt.Fprintln(stdout, c) },
	}
	if *asJSON {
		o.Progress, o.Emit = stderr, nil
	}
	o.Config, o.ConfigError = cfg, configErr
	host.Found, host.Codex = agentsHere(o.Config)
	if api, err := client.Open(dataDir); err == nil {
		o.API = api
	}
	checks := doctor.Run(ctx, o)
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(checks); err != nil {
			fmt.Fprintln(stderr, "sessionbay:", err)
			return exitFailed
		}
	}
	if slices.ContainsFunc(checks, func(c doctor.Check) bool { return c.Level == doctor.Fail }) {
		return exitFailed
	}
	return exitOK
}

// doctorHost is what doctor looks at on this machine, and the data folder. The configuration
// is nil when it is refused: then nobody knows about the ticket board, and it is not looked at.
func doctorHost(cfg *config.Config) (*doctor.Host, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, "", err
	}
	dataDir, err := appdir.DataDir()
	if err != nil {
		return nil, "", err
	}
	configFile, _, err := appdir.ConfigFile()
	if err != nil {
		return nil, "", err
	}
	program, err := hooks.Program(home)
	if err != nil {
		return nil, "", err
	}
	h := &doctor.Host{
		Run: service.Run, UID: os.Getuid(), DataDir: dataDir, ConfigFile: configFile,
		OS: goos, UnitFile: appdir.UnitFileOn(goos, home),
		ProcDir: "/proc",
		Program: program, Version: version, Commit: commit, HookFiles: hooks.DefaultFiles(home, os.Getenv),
		SkillFiles: agentskill.DefaultFiles(home, os.Getenv),
		Tailscale:  tailscale.Installed(),
		// The service is looked at only when the data folder says that there is a tunnel.
		Cloudflared: cloudflared.Installed(home), Tunnel: cloudflared.ServiceFor(home, remote.TunnelDir(dataDir)),
	}
	if who, err := user.Current(); err == nil {
		h.User = who.Username
	}
	if h.Tasks, err = tasksOf(home, os.Getenv, io.Discard); err != nil {
		return nil, "", err
	}
	if dir, err := tmux.DefaultDir(); err == nil {
		h.Socket = filepath.Join(dir, "tmux.sock")
	}
	return h, dataDir, nil
}

// confirmAgents asks on the terminal, unless --yes said it already.
func confirmAgents(yes bool, stderr io.Writer) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		if yes {
			return true, nil
		}
		if !isTerminal(os.Stdin.Fd()) {
			return false, errors.New("nobody to ask, pass --yes")
		}
		fmt.Fprint(stderr, "Run them? [y/N] ")
		answer := make(chan string, 1)
		go func() {
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			answer <- strings.ToLower(strings.TrimSpace(line))
		}()
		select {
		case <-ctx.Done():
			return false, errors.New("interrupted")
		case line := <-answer:
			return line == "y" || line == "yes", nil
		}
	}
}
