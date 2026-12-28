package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"runtime"
	"strings"
	"syscall"

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/editor"
	"github.com/engeloded/helmyard/internal/install"
	"github.com/engeloded/helmyard/internal/service"
	"github.com/engeloded/helmyard/internal/supervisor"
)

// host is what the installer is told of this user and machine.
func host(stdout io.Writer) (*install.Host, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, name := range install.Variables {
		if value := os.Getenv(name); value != "" {
			env[name] = value
		}
	}
	h := &install.Host{
		OS: goos, Home: home, UID: os.Getuid(), Env: env, LoginEnv: supervisor.LoginEnv, Run: service.Run, LookPath: exec.LookPath,
		In: os.Stdin, Out: stdout,
		Open: func(dataDir string) (install.API, error) { return client.Open(dataDir) },
	}
	if u, err := user.Current(); err == nil {
		h.User = u.Username
	}
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		h.OSRelease = string(raw) // only for a hint
	}
	// Not ended with the context: a package manager that is killed halfway leaves a mess, and
	// Ctrl-C at the terminal reaches it anyway.
	h.Interactive = func(_ context.Context, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, os.Stderr
		return cmd.Run()
	}
	cgroup := "" // the units that this process runs in
	if raw, err := os.ReadFile("/proc/self/cgroup"); err == nil {
		cgroup = string(raw)
	}
	h.Terminal = isTerminal(os.Stdin.Fd())
	if goos == "darwin" {
		h.FindAgent = func(name, path string) error {
			path, err := supervisor.LoginPath(goos, os.Getenv("SHELL"), path)
			if err == nil {
				_, err = supervisor.FindProgram(name, path)
			}
			return err
		}
	}
	if editor.Supported(goos, runtime.GOARCH) {
		vscode, err := editorOf(h)
		if err != nil {
			return nil, err
		}
		h.Editor = vscode
		// A Mac has no cgroups, but the terminals of the editor have its folder for temporary files.
		h.InEditor = strings.Contains(cgroup, editor.UnitName) || goos == "darwin" && os.Getenv("TMPDIR") == editor.MacSocketDir(vscode.DataDir)
	}
	if h.Tasks, err = tasksOf(home, func(name string) string { return env[name] }, stdout); err != nil {
		return nil, err
	}
	return h, nil
}

// pair is a yes and a no flag of one answer. Neither given is nil.
func pair(flags *flag.FlagSet, yes, no string) func() (*bool, error) {
	on := flags.Bool(yes, false, "")
	off := flags.Bool(no, false, "")
	return func() (*bool, error) {
		switch {
		case *on && *off:
			return nil, fmt.Errorf("--%s and --%s exclude each other", yes, no)
		case *on || *off:
			return on, nil
		}
		return nil, nil
	}
}

// installer runs do with the host, and ends it on a signal.
func installer(flags *flag.FlagSet, args []string, stdout, stderr io.Writer, do func(context.Context, *install.Host) error) int {
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		fmt.Fprint(stderr, usage())
		return exitUsage
	}
	h, err := host(stdout)
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		context.AfterFunc(ctx, stop) // a second signal ends it at once
		err = do(ctx, h)
	}
	if err != nil {
		fmt.Fprintln(stderr, "helmyard:", err)
		return exitFailed
	}
	return exitOK
}

func installCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	hooks := pair(flags, "hooks", "no-hooks")
	vscode := pair(flags, "vscode", "no-vscode")
	service := pair(flags, "service", "no-service")
	license := flags.Bool("accept-vscode-license", false, "")
	dryRun := flags.Bool("dry-run", false, "")
	listen := flags.String("listen", "", "")
	noLogin := flags.Bool("no-login", false, "") // an update has an older program give this and --no-vscode
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		o := install.Options{
			Version: version, Commit: commit, AcceptLicense: *license, DryRun: *dryRun,
			Login:  func(dataDir string) error { return printLogin(ctx, dataDir, stdout) },
			Listen: *listen, Headless: seatHere().away,
			Network: func(ctx context.Context, address string) error {
				if address != "" {
					return openingOn(ctx, h, stdout).at(address)
				}
				return openingOn(ctx, h, stdout).ask()
			},
		}
		if *listen != "" {
			if _, err := listenAddress(*listen); err != nil {
				return err
			}
		}
		if *noLogin {
			o.Login = nil
		}
		var err error
		if o.Source, err = os.Executable(); err != nil {
			return err
		}
		for _, answer := range []struct {
			flag func() (*bool, error)
			to   **bool
		}{{hooks, &o.Hooks}, {vscode, &o.VSCode}, {service, &o.Service}} {
			if *answer.to, err = answer.flag(); err != nil {
				return err
			}
		}
		return install.Install(ctx, h, o)
	})
}

func printLogin(ctx context.Context, dataDir string, stdout io.Writer) error {
	daemon, err := client.Open(dataDir)
	if err != nil {
		return err
	}
	raw, err := daemon.Do(ctx, http.MethodPost, "/api/login/code", nil)
	if err != nil {
		return err
	}
	var got loginCode
	if err := json.Unmarshal(raw, &got); err != nil {
		return err
	}
	got.print(stdout)
	return nil
}

func uninstallCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	stop := flags.Bool("stop-sessions", false, "")
	purge := flags.Bool("purge", false, "")
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		return install.Uninstall(ctx, h, install.Removal{StopSessions: *stop, Purge: *purge})
	})
}
