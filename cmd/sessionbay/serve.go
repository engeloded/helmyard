package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/daemon"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// addrEnv sets the address where no flag does.
const addrEnv = "SESSIONBAY_ADDR"

func serve(args []string, _, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", "", "address and port to listen on; also $"+addrEnv+" or listen in the configuration")
	// launchd restarts a daemon that ends badly, and cannot be told which statuses a restart
	// does not mend, as systemd can. Under it those end well.
	underLaunchd := flags.Bool("launchd", false, "run as the launchd service")
	final := func(status int) int {
		if *underLaunchd {
			return exitOK
		}
		return status
	}
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	login := askLogin(stderr)
	// A daemon that was started from a session is not part of it.
	for _, name := range []string{tmux.SessionEnv, tmux.RunEnv} {
		if err := os.Unsetenv(name); err != nil {
			fmt.Fprintln(stderr, "sessionbay:", err)
			return exitFailed
		}
	}
	cfg, path, err := loadConfig(stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return final(service.ExitRefused)
	}
	if err := runDaemon(cfg, path, *addr, login); err != nil {
		switch {
		case errors.Is(err, store.ErrInUse):
			fmt.Fprintln(stderr, "sessionbay: a daemon runs already with this data folder")
			return final(service.ExitInUse)
		case errors.Is(err, daemon.ErrAddress):
			fmt.Fprintln(stderr, "sessionbay:", err)
			return final(service.ExitRefused)
		}
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	return exitOK
}

// serviceProfileTimeout is for each way to ask the login shell at the start of the service. The installer waits
// a minute for the daemon.
const serviceProfileTimeout = 15 * time.Second

// askLogin gives the process what a terminal of the user has, if the service asks for that. It returns what
// supervisor.Config.Login takes. Without an answer the daemon goes on as it was started.
func askLogin(stderr io.Writer) *loginshell.Shell {
	if os.Getenv(service.AskLoginEnv) == "" {
		return nil
	}
	_ = os.Unsetenv(service.AskLoginEnv) // what the daemon starts is not to ask
	program, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "sessionbay: warning:", err)
		return nil
	}
	best := loginshell.Users()
	var state loginshell.State
	var shell loginshell.Shell
	loginshell.UntilSignal(func(ctx context.Context) {
		state, shell, err = loginshell.Ask(ctx, program, loginshell.Shell{}, serviceProfileTimeout)
	})
	if err == nil {
		err = state.SetEnv()
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintf(stderr, "sessionbay: warning: your login shell gives no answer, so sessions start without its environment until it does: %v\n", err)
		return &loginshell.Shell{}
	case err != nil:
		fmt.Fprintf(stderr, "sessionbay: warning: your login shell could not be asked for its environment: %v\n", err)
		best.Silent = true
		return &best // it may do better in the terminal of a session
	case slices.Contains(best.Flags, "-i") && !slices.Contains(shell.Flags, "-i"):
		fmt.Fprintf(stderr, "sessionbay: warning: %s gives no answer when it is interactive, so .zshrc is not read\n", shell.Path)
	}
	return &shell
}

// runDaemon runs until a signal asks it to end. A second signal ends it at once.
func runDaemon(cfg *config.Config, configPath, addr string, login *loginshell.Shell) error {
	_, named, err := appdir.ConfigFile()
	if err != nil {
		return err
	}
	dataDir, err := appdir.DataDir()
	if err != nil {
		return err
	}
	tmuxDir, err := tmux.DefaultDir()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	by := ""
	switch env := os.Getenv(addrEnv); {
	case addr != "":
		by = "--addr"
	case env != "":
		addr, by = env, addrEnv
	default:
		addr = cfg.Listen
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	updates, err := releases(cfg, dataDir)
	if err != nil {
		log.Printf("no updates of SessionBay are looked for: %v", err)
	}
	engine, err := tasksOf(home, os.Getenv, io.Discard)
	if err != nil {
		return err
	}
	// An install from the page runs pip, which has no business with the tokens of this process.
	engine.Run = service.RunWithout(cfg.Withheld())
	d, err := daemon.Start(ctx, daemon.Options{Config: cfg, DataDir: dataDir, Addr: addr, AddrBy: by, TmuxDir: tmuxDir,
		Version: version, Commit: commit, ConfigPath: configPath, ConfigNamed: named, Login: login, Service: service.Run, Tailscale: tailscale.Installed(),
		Cloudflared: cloudflared.Installed(home), Tunnel: func(folder string) *cloudflared.Service { return cloudflared.ServiceFor(home, folder) }, Updates: updates, Tasks: engine})
	if err != nil {
		return err
	}
	log.Printf("listening on %s, data in %s", d.Addr(), dataDir)
	return d.Run(ctx)
}

// loadConfig reads the configuration and prints its warnings. It returns the file's path.
func loadConfig(stderr io.Writer) (*config.Config, string, error) {
	path, named, err := appdir.ConfigFile()
	if err != nil {
		return nil, "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, "", fmt.Errorf("sessionbay: %w", err)
	}
	// Only the default file may be absent. Stat follows links, so one to nowhere counts too.
	if named {
		if _, err := os.Stat(path); err != nil {
			return nil, path, fmt.Errorf("sessionbay: the file named by $%s: %w", appdir.ConfigEnv, err)
		}
	}
	cfg, err := config.Load(path, home)
	if err != nil {
		return nil, path, err
	}
	for _, warning := range cfg.Warnings {
		fmt.Fprintln(stderr, "sessionbay: warning:", warning)
	}
	return cfg, path, nil
}

func configCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "check" {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	_, path, err := loadConfig(stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsage
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stdout, "no file at %s: the defaults apply\n", path)
		return exitOK
	}
	fmt.Fprintf(stdout, "%s is valid\n", path)
	return exitOK
}
