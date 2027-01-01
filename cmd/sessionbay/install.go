package main

import (
	"context"
	"encoding/json"
	"errors"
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

	"github.com/engeloded/sessionbay/internal/browser"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/install"
	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tailscale"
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
		In: os.Stdin, Out: stdout, Browser: browser.InstallRuntime,
		Open:      func(dataDir string) (install.API, error) { return client.Open(dataDir) },
		Tailscale: tailscale.Installed(), Cloudflared: cloudflared.Installed(home),
		Tunnel: func(folder string) *cloudflared.Service { return cloudflared.ServiceFor(home, folder) },
	}
	h.OpenEarlier = func(dataDir string) (install.API, error) { return client.OpenAs(dataDir, legacy.TokenHeader) }
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, legacy.EnvPrefix) {
			h.LegacyEnv = append(h.LegacyEnv, name)
			if name == legacy.SessionEnv {
				h.Env[name] = "1"
			}
		}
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
		h.InEditor = strings.Contains(cgroup, editor.UnitName) || strings.Contains(cgroup, legacy.EditorUnit) ||
			goos == "darwin" && (os.Getenv("TMPDIR") == editor.MacSocketDir(vscode.DataDir) || strings.HasSuffix(os.Getenv("TMPDIR"), "/"+legacy.Name+"/run/vs"))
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
		h.In = &interruptible{ctx: ctx, from: h.In}
		err = do(ctx, h)
	}
	if err != nil {
		fmt.Fprintln(stderr, "sessionbay:", withStart(err))
		if errors.Is(err, install.ErrNotOpen) {
			return exitNotOpen
		}
		return exitFailed
	}
	return exitOK
}

var errInterrupted = errors.New("interrupted")

// interruptible ends a read when the context does, so that one Ctrl-C ends a question. The read that waits
// is left behind, which is right only since the program ends then.
type interruptible struct {
	ctx  context.Context
	from io.Reader
}

func (r *interruptible) Read(to []byte) (int, error) {
	type result struct {
		n   int
		err error
	}
	own, done := make([]byte, len(to)), make(chan result, 1) // not into "to", which the caller has back by then
	go func() {
		n, err := r.from.Read(own)
		done <- result{n, err}
	}()
	select {
	case <-r.ctx.Done():
		return 0, errInterrupted
	case got := <-done:
		return copy(to, own[:got.n]), got.err
	}
}

func installCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	hooks := pair(flags, "hooks", "no-hooks")
	vscode := pair(flags, "vscode", "no-vscode")
	browser := pair(flags, "browser", "no-browser")
	service := pair(flags, "service", "no-service")
	license := flags.Bool("accept-vscode-license", false, "")
	dryRun := flags.Bool("dry-run", false, "")
	listen, public := flags.String("listen", "", ""), flags.Bool("public", false, "")
	move, force := flags.Bool("move", false, ""), flags.Bool("force", false, "")
	noLogin := flags.Bool("no-login", false, "") // an update has an older program give this and --no-vscode
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		o := install.Options{
			Version: version, Commit: commit, AcceptLicense: *license, DryRun: *dryRun, Move: *move, Force: *force,
			Login:  func(dataDir string) error { return printLogin(ctx, dataDir, stdout) },
			Listen: *listen, Headless: seatHere().away,
			Network: func(ctx context.Context, address string) error {
				if address != "" {
					return openingOn(ctx, h, stdout).at(address, *public)
				}
				return openingOn(ctx, h, stdout).ask()
			},
		}
		if *listen != "" { // refused before anything is installed
			if _, err := openingOn(ctx, h, stdout).mayOpen(*listen, *public); err != nil {
				return err
			}
		} else if *public {
			return errPublicAlone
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
		}{{hooks, &o.Hooks}, {vscode, &o.VSCode}, {browser, &o.Browser}, {service, &o.Service}} {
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
