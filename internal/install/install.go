package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/appdir"
	"github.com/engeloded/helmyard/internal/hooks"
	"github.com/engeloded/helmyard/internal/service"
)

const (
	healthTimeout = 60 * time.Second
	healthPoll    = 200 * time.Millisecond
	journalLines  = 20
)

// Options is one install or upgrade.
type Options struct {
	// Source is the program to install.
	Source, Version, Commit string
	// Hooks, VSCode and Service are the answers given as flags; nil is none.
	Hooks, VSCode, Service *bool
	AcceptLicense, DryRun  bool
	// Login prints how to log a browser in.
	Login func(dataDir string) error
	// Timeout is how long the daemon may take to answer.
	Timeout time.Duration
	// After is for tests: an error cuts the install off after the named step.
	After func(step string) error
}

// installation is one run of Install.
type installation struct {
	h         *Host
	o         Options
	p         paths
	m         *manifest
	program   []byte
	unit      []byte
	hooks     bool
	vscode    bool
	service   bool
	stale     string // the manifest of an earlier data folder
	hookFiles []hooks.File
}

// Install puts the program, its hooks and its service into the user's home, or upgrades
// them. Everything that can be checked or asked is, before the first change.
func Install(ctx context.Context, h *Host, o Options) error {
	if !o.DryRun {
		if err := h.OutsideEditor(); err != nil {
			return err
		}
	}
	in := &installation{h: h, o: o}
	if err := in.prepare(ctx); err != nil {
		return err
	}
	if o.DryRun {
		in.plan()
		return nil
	}
	for _, s := range []struct {
		name string
		do   func(context.Context) error
	}{
		{"manifest", in.begin}, {"program", in.copyProgram}, {"hooks", in.installHooks},
		{"service", in.startService},
	} {
		if err := s.do(ctx); err != nil {
			return err
		}
		if err := step(o.After, s.name); err != nil {
			return err
		}
	}
	in.finish(ctx)
	return nil
}

// prepare reads, checks and asks. It writes nothing.
func (in *installation) prepare(ctx context.Context) error {
	var err error
	if in.p, err = in.h.resolve(in.h.Env); err != nil {
		return err
	}
	if in.m, err = in.earlier(); err != nil {
		return err
	}
	in.service = choose(in.o.Service, in.m.Answers.Service, true)
	if err := in.h.check(ctx, in.p, in.service); err != nil {
		return err
	}
	if in.program, err = os.ReadFile(in.o.Source); err != nil {
		return fmt.Errorf("read the program: %w", err)
	}
	if err := in.m.free(in.p.program, in.program); err != nil {
		return err
	}
	if old, exists, err := present(in.p.program); err != nil {
		return err
	} else if exists && hash(old) != hash(in.program) {
		if err := in.m.free(in.p.previous, old); err != nil {
			return err
		}
	}
	if in.service {
		if in.unit, err = in.definition(); err != nil {
			return err
		}
		if err := in.m.free(in.p.unit, in.unit); err != nil {
			return err
		}
	}
	return in.questions()
}

// earlier is the manifest of an earlier install, also of one with another data folder.
func (in *installation) earlier() (*manifest, error) {
	m, err := readManifest(in.p.manifest())
	if err != nil {
		return nil, err
	}
	if m == nil {
		before, err := in.h.resolve(nil)
		if err != nil {
			return nil, err
		}
		if m, err = readManifest(before.manifest()); err != nil {
			return nil, err
		}
		if m != nil && before.data != in.p.data {
			in.stale = before.manifest()
		}
	}
	if m == nil {
		m = &manifest{}
	}
	if m.Files == nil {
		m.Files = map[string]string{}
	}
	if m.Before == nil {
		m.Before = map[string]string{}
	}
	return m, nil
}

func choose(flag, earlier *bool, fallback bool) bool {
	for _, answer := range []*bool{flag, earlier} {
		if answer != nil {
			return *answer
		}
	}
	return fallback
}

// answer is the flag, else what somebody says now, with the earlier answer as the default.
func (in *installation) answer(flag, earlier *bool, fallback bool, question, flags string) (bool, error) {
	switch {
	case flag != nil:
		return *flag, nil
	case in.o.DryRun, !in.h.Terminal && earlier != nil:
		return choose(nil, earlier, fallback), nil
	case !in.h.Terminal:
		return false, fmt.Errorf("no terminal to ask %q: give %s", question, flags)
	}
	return in.h.ask(question, choose(nil, earlier, fallback))
}

func (in *installation) questions() error {
	// The hooks are the user's own decision, made in the app or with a command: they are installed
	// for --hooks only, and never asked for, also not by an upgrade.
	in.hooks = in.o.Hooks != nil && *in.o.Hooks
	in.hookFiles = hooks.DefaultFiles(in.h.Home, func(name string) string { return in.h.Env[name] })
	// A file that cannot be edited is found now, and what would change is shown.
	if in.hooks {
		for _, file := range in.hookFiles {
			result, err := hooks.Install(file, in.p.program, true)
			if err != nil {
				return fmt.Errorf("%w. Repair the file or leave out --hooks", err)
			}
			for _, change := range result.Changes {
				in.h.say("%s: would %s", file.Path, change)
			}
		}
	}
	if in.h.Editor == nil {
		if in.o.VSCode != nil && *in.o.VSCode {
			in.h.say("warning: VS Code in the browser is not available for this machine")
		}
		return nil
	}
	return in.askEditor()
}

// askEditor asks for VS Code, and for its license before anything is changed.
func (in *installation) askEditor() error {
	// "helmyard editor" can have changed the earlier answer since.
	earlier, installed := in.m.Answers.VSCode, in.h.Editor.Installed()
	if earlier != nil || installed {
		earlier = &installed
	}
	var err error
	in.vscode, err = in.answer(in.o.VSCode, earlier, false,
		"Install VS Code in the browser? It is Microsoft's, with a license of its own.", "--vscode or --no-vscode")
	if err != nil || in.o.DryRun {
		return err
	}
	if !in.vscode {
		if installed {
			in.h.say("VS Code stays as it is. To remove it: helmyard editor uninstall")
		}
		return nil
	}
	in.vscode, err = in.h.Editor.License(in.o.AcceptLicense)
	if err != nil {
		return fmt.Errorf("%w. Without VS Code: --no-vscode", err)
	}
	if !in.vscode {
		in.h.say("The license was not accepted: no VS Code.")
	}
	return nil
}

func (in *installation) plan() {
	in.h.say("dry run, nothing is written. The install would:")
	in.h.say("  copy the program to %s", in.p.program)
	if in.hooks {
		in.h.say("  install the agents' hooks")
	}
	switch {
	case in.service && in.h.mac():
		in.h.say("  write %s, and load it into launchd: it starts at login", in.p.unit)
	case in.service:
		in.h.say("  write %s, turn linger on, enable and restart the service", in.p.unit)
	}
	if in.vscode {
		in.h.say("  install VS Code")
	}
	in.h.say("  note it in %s", in.p.manifest())
}

func (in *installation) save() error { return in.m.save(in.p.manifest()) }

func (in *installation) begin(context.Context) error {
	in.m.note(missing(filepath.Dir(in.p.data)))
	in.m.note(missing(filepath.Join(in.h.Home, ".local", "share")))
	if err := appdir.Prepare(in.p.data); err != nil {
		return err
	}
	in.m.Version, in.m.Commit = in.o.Version, in.o.Commit
	in.m.Answers.Service = &in.service
	if in.h.Editor != nil {
		in.m.Answers.VSCode = &in.vscode
	}
	if err := in.save(); err != nil {
		return err
	}
	if err := in.p.places.Remember(in.h.Home); err != nil {
		return err
	}
	if in.stale != "" {
		if err := os.Remove(in.stale); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (in *installation) copyProgram(context.Context) error {
	old, exists, err := present(in.p.program)
	if err != nil {
		return err
	}
	if exists && hash(old) != hash(in.program) {
		if err := in.m.put(in.p.manifest(), in.p.previous, old, 0o755); err != nil {
			return err
		}
	}
	if err := in.m.put(in.p.manifest(), in.p.program, in.program, 0o755); err != nil {
		return err
	}
	if bin := filepath.Dir(in.p.program); !slices.Contains(filepath.SplitList(in.h.Env["PATH"]), bin) {
		in.h.say("warning: %s is not in your PATH", bin)
	}
	return nil
}

func (in *installation) installHooks(context.Context) error {
	if !in.hooks {
		in.h.say("The agents' hooks stay as they are. \"Needs you\" works with them only: install them in the app, or with helmyard hooks install")
		return nil
	}
	for _, file := range in.hookFiles {
		i := slices.IndexFunc(in.m.Hooks, func(h hookFile) bool { return h.Path == file.Path })
		if i < 0 {
			_, err := os.Lstat(file.Path)
			in.m.Hooks = append(in.m.Hooks, hookFile{file.Harness, file.Path, errors.Is(err, fs.ErrNotExist)})
			in.m.note(missing(filepath.Dir(file.Path)))
			if err := in.save(); err != nil {
				return err
			}
		}
		result, err := hooks.Install(file, in.p.program, false)
		if err != nil {
			return err
		}
		for _, warning := range result.Warnings {
			in.h.say("%s: warning: %s", file.Path, warning)
		}
	}
	return nil
}

func unitName(p paths) string { return filepath.Base(p.unit) }

func (in *installation) startService(ctx context.Context) error {
	if !in.service {
		in.h.say("no service: start the daemon with %s serve; nothing starts at boot", in.p.program)
		return nil
	}
	if err := in.m.put(in.p.manifest(), in.p.unit, in.unit, 0o644); err != nil {
		return err
	}
	if err := step(in.o.After, "unit"); err != nil {
		return err
	}
	if in.h.mac() {
		return in.load(ctx)
	}
	systemd := in.h.manager()
	if err := systemd.DaemonReload(ctx); err != nil {
		return err
	}
	if err := in.linger(ctx); err != nil {
		return err
	}
	if err := step(in.o.After, "linger"); err != nil {
		return err
	}
	if err := systemd.Enable(ctx, unitName(in.p)); err != nil {
		return err
	}
	if err := step(in.o.After, "enable"); err != nil {
		return err
	}
	err := systemd.Restart(ctx, unitName(in.p))
	if err == nil {
		err = in.healthy(ctx)
	}
	if err != nil {
		in.h.say("%s", strings.TrimRight(systemd.Journal(ctx, unitName(in.p), journalLines), "\n"))
		return fmt.Errorf("the service did not start: %w", err)
	}
	return nil
}

// load hands the daemon to launchd, which starts it now and at each login.
func (in *installation) load(ctx context.Context) error {
	err := in.h.launchd().Load(ctx, in.p.unit)
	if err == nil {
		if err := step(in.o.After, "enable"); err != nil {
			return err
		}
		err = in.healthy(ctx)
	}
	if err != nil {
		in.h.say("%s", strings.TrimRight(service.Tail(in.p.log(), journalLines), "\n"))
		return fmt.Errorf("the service did not start: %w", err)
	}
	return nil
}

// definition is the file that the service manager starts the daemon from.
func (in *installation) definition() ([]byte, error) {
	if !in.h.mac() {
		return service.DaemonUnit(in.p.unitEnv)
	}
	return service.LaunchAgent(service.Agent{
		Shell: service.LoginShell(in.h.Env["SHELL"]), Program: in.p.program, Log: in.p.log(), Env: agentEnv(in.h, in.p),
	})
}

// agentEnv is what the daemon needs of the terminal that installs, and where its files are.
func agentEnv(h *Host, p paths) map[string]string {
	env := service.UserEnv(h.Home, func(name string) string { return h.Env[name] })
	maps.Copy(env, p.unitEnv)
	return env
}

// linger lets the service start at boot, with nobody logged in.
func (in *installation) linger(ctx context.Context) error {
	systemd := in.h.manager()
	if systemd.Linger(ctx, in.h.UID) {
		return nil
	}
	in.m.Linger = true // noted first, so that an install that is cut off still owns it
	if err := in.save(); err != nil {
		return err
	}
	if err := systemd.SetLinger(ctx, true); err != nil {
		in.h.say("warning: %v\nwithout linger nothing starts at boot: run  sudo loginctl enable-linger %s", err, in.h.User)
		in.m.Linger = false
		return in.save()
	}
	return nil
}

// healthy waits until the daemon of this version answers.
func (in *installation) healthy(ctx context.Context) error {
	timeout := in.o.Timeout
	if timeout == 0 {
		timeout = healthTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := in.health(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no answer of the new version within %s: %w", timeout, err)
		case <-time.After(healthPoll):
		}
	}
}

func (in *installation) finish(ctx context.Context) {
	if in.vscode {
		if err := in.h.Editor.Install(ctx, in.o.AcceptLicense); err != nil {
			in.h.say("warning: VS Code: %v\nTo try again: helmyard editor install", err)
		}
	}
	in.h.say("Helmyard %s is installed.", in.o.Version)
	if in.service && in.o.Login != nil {
		if err := in.o.Login(in.p.data); err != nil {
			in.h.say("warning: %v: run helmyard login", err)
		}
	}
	in.h.say("Check the setup with: helmyard doctor")
}
