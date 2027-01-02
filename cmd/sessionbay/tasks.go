package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/install"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/tasks"
	engine "github.com/engeloded/sessionbay/tasks"
)

// tasksOf is the ticket engine of the user whose home this is.
func tasksOf(home string, getenv func(string) string, out io.Writer) (*tasks.Tasks, error) {
	at, err := appdir.Find(home, getenv)
	if err != nil {
		return nil, err
	}
	return &tasks.Tasks{
		DataDir: at.Data, ConfigDir: at.ConfigDir, Engine: engine.Files,
		Run: service.Run, LookPath: exec.LookPath, Out: out,
	}, nil
}

// tasksCommand installs the ticket engine, removes it or says how it is.
func tasksCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	flags := flag.NewFlagSet("tasks "+args[0], flag.ContinueOnError)
	var do func(context.Context, *tasks.Tasks) error
	var home string
	var getenv func(string) string
	switch args[0] {
	case "install":
		mcp := flags.Bool("mcp", false, "")
		do = func(ctx context.Context, t *tasks.Tasks) error { return t.Install(ctx, *mcp) }
	case "uninstall":
		force := flags.Bool("force", false, "")
		do = func(ctx context.Context, t *tasks.Tasks) error {
			if !*force {
				if err := refuseUsedTasks(home, getenv); err != nil {
					return err
				}
			}
			if err := t.Uninstall(ctx); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "SessionBay Tasks is not installed. The projects' settings and tickets stay.")
			return nil
		}
	case "status":
		do = func(_ context.Context, t *tasks.Tasks) error { return tasksStatus(t, stdout) }
	default:
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	return installer(flags, args[1:], stdout, stderr, func(ctx context.Context, h *install.Host) error {
		if h.UID == 0 {
			return errors.New("do not run this as root: it is for the user who runs it")
		}
		home, getenv = h.Home, func(name string) string { return h.Env[name] }
		t, err := tasksOf(home, getenv, h.Out)
		if err != nil {
			return err
		}
		return do(ctx, t)
	})
}

// refuseUsedTasks refuses to remove the engine while a project of the file takes its tickets from it, which
// would leave a Tasks page that only fails. The browser refuses then too.
func refuseUsedTasks(home string, getenv func(string) string) error {
	at, err := appdir.Find(home, getenv)
	if err != nil {
		return err
	}
	c, err := config.Load(at.Config, home)
	if err != nil {
		return fmt.Errorf("cannot tell which projects use SessionBay Tasks, and --force removes it all the same: %w", err)
	}
	var used []string
	for _, name := range c.ProjectOrder {
		if c.Projects[name].Tasks.Mode == config.TasksBuiltin {
			used = append(used, name)
		}
	}
	if len(used) > 0 {
		return fmt.Errorf("SessionBay Tasks is used by %s: choose something else there first, or remove it all the same with --force", strings.Join(used, ", "))
	}
	return nil
}

func tasksStatus(t *tasks.Tasks, stdout io.Writer) error {
	status, err := t.Status()
	if err != nil {
		return err
	}
	if !status.Installed {
		fmt.Fprintln(stdout, "SessionBay Tasks is not installed. To install it: sessionbay tasks install")
		return nil
	}
	gone := ""
	if status.Missing {
		gone = ", which is gone: run sessionbay tasks install"
	}
	fmt.Fprintf(stdout, "SessionBay Tasks: installed, with Python %s (%s)%s\n", status.Version, status.Python, gone)
	server := "ready"
	if !status.MCP {
		server = "not installed: run sessionbay tasks install --mcp"
	}
	fmt.Fprintf(stdout, "MCP server: %s\n", server)
	return nil
}

// taskctlCommand becomes the ticket engine, which so has the caller's folder, input, output
// and exit code. All arguments are its own.
func taskctlCommand(args []string, stdout, stderr io.Writer) int {
	start, err := taskctlStart(args, stdout)
	if err == nil {
		err = unix.Exec(start.Program, start.Args, start.Env)
		err = fmt.Errorf("%s: %w", start.Program, err)
	}
	fmt.Fprintln(stderr, "sessionbay:", err)
	return exitFailed
}

func taskctlStart(args []string, stdout io.Writer) (tasks.Start, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return tasks.Start{}, err
	}
	t, err := tasksOf(home, os.Getenv, stdout)
	if err != nil {
		return tasks.Start{}, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return t.Start(ctx, args, os.Environ())
}
