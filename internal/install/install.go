package install

import (
	"cmp"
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

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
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
	// Hooks, VSCode, Browser and Service are the answers given as flags; nil is none.
	Hooks, VSCode, Browser, Service *bool
	AcceptLicense, DryRun           bool
	// OtherHome allows the data folder of a SessionBay in another home.
	OtherHome bool
	// Login prints how to log a browser in.
	Login func(dataDir string) error
	// Listen is the address of this machine at which others may reach it, "" for none that was given.
	Listen string
	// Network opens SessionBay at the address, and asks the user how to reach it for "". It logs a browser in.
	Network func(ctx context.Context, address string) error
	// Headless says that the user's browser is on another computer, so that a new install asks that.
	Headless bool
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
	browser   bool
	service   bool
	stale     string // the manifest of an earlier data folder
	hookFiles []hooks.File
	noLinger  error // why linger could not be turned on
	fresh     bool  // nothing was installed before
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
		in.plan(ctx)
		return nil
	}
	if err := in.apply(ctx); err != nil {
		return err
	}
	return in.finish(ctx)
}

func (in *installation) apply(ctx context.Context) error {
	in.m.note(missing(filepath.Dir(in.p.data)))
	in.m.note(missing(filepath.Join(in.h.Home, ".local", "share")))
	lock, err := lockAppInstall(in.p.data)
	if err != nil {
		return err
	}
	defer lock.Close()
	if in.stale != "" {
		old, err := lockAppInstall(filepath.Dir(in.stale))
		if err != nil {
			return err
		}
		defer old.Close()
	}
	for _, s := range []struct {
		name string
		do   func(context.Context) error
	}{
		{"manifest", in.begin}, {"program", in.copyProgram}, {"hooks", in.installHooks},
		{"service", in.startService}, {"skills", func(ctx context.Context) error { in.h.updateSkills(ctx); return nil }},
	} {
		if err := s.do(ctx); err != nil {
			return err
		}
		if err := step(in.o.After, s.name); err != nil {
			return err
		}
	}
	return nil
}

func lockAppInstall(dataDir string) (*os.File, error) {
	lock, err := update.LockApp(dataDir)
	if err != nil {
		return nil, err
	}
	if editor.Switching(dataDir) {
		return nil, errors.Join(errors.New("VS Code has an interrupted update: retry it or repair VS Code first"), lock.Close())
	}
	return lock, nil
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
	// A stale manifest is that of this home's earlier folder, and not of the chosen one. When this home's
	// program is listed the user allowed it before, and an update cannot give the flag again.
	if in.stale == "" && in.m.Files[in.p.program] == "" {
		if other := in.h.foreign(in.m, in.p); other != "" {
			if !in.o.OtherHome {
				return in.h.notYours("install", other, in.p)
			}
			in.h.say("warning: the data in %s belongs to the SessionBay at %s too", in.p.data, other)
		}
	}
	in.service = choose(in.o.Service, in.m.service(in.p), true)
	if in.o.Listen != "" {
		switch {
		case !in.service:
			return errors.New("--listen needs the service: without it, give the address to sessionbay serve --addr")
		case in.p.places.Addr != "":
			return fmt.Errorf("--listen has no effect while %s sets the address (%s): change that", appdir.AddrEnv, in.p.places.Addr)
		}
	}
	if err := in.h.check(ctx, in.p, in.service); err != nil {
		return err
	}
	// Last of the checks: nothing is installed for an install that would be refused.
	if err := in.h.needTmux(ctx, in.o.DryRun); err != nil {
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
	if in.fresh = m == nil; in.fresh {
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
	if err := in.askBrowser(); err != nil {
		return err
	}
	if in.h.Editor == nil {
		if in.o.VSCode != nil && *in.o.VSCode {
			in.h.say("warning: VS Code in the browser is not available for this machine")
		}
		return nil
	}
	return in.askEditor()
}

// askEditor shows VS Code's license for --vscode, before anything is changed. Without the flag
// VS Code is left as it is: the app's setup and Settings offer it.
func (in *installation) askEditor() error {
	if in.o.VSCode == nil {
		return nil
	}
	in.vscode = *in.o.VSCode
	if in.o.DryRun {
		return nil
	}
	if !in.vscode {
		if in.h.Editor.Installed() {
			in.h.say("VS Code stays as it is. To remove it: %s editor uninstall", in.command())
		}
		return nil
	}
	var err error
	in.vscode, err = in.h.Editor.License(in.o.AcceptLicense)
	if err != nil {
		return fmt.Errorf("%w. Without VS Code: --no-vscode", err)
	}
	if !in.vscode {
		in.h.say("The license was not accepted: no VS Code.")
	}
	return nil
}

func (in *installation) plan(ctx context.Context) {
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
	if in.browser {
		in.h.say("  install Chromium for Browser")
	}
	if in.o.Listen != "" {
		in.h.say("  open SessionBay to the network at %s, over plain HTTP", in.o.Listen)
	}
	for _, file := range in.h.skills(in.h.skillEnv(ctx)) {
		if agentskill.Of(file).State == agentskill.StateOld {
			in.h.say("  update the skill for agents: %s", file.Path)
		}
	}
	in.h.say("  note it in %s", in.p.manifest())
}

func (in *installation) save() error { return in.m.save(in.p.manifest()) }

func (in *installation) begin(context.Context) error {
	if err := appdir.Prepare(in.p.data); err != nil {
		return err
	}
	in.m.Version, in.m.Commit = in.o.Version, in.o.Commit
	in.m.answerService(in.p, in.service)
	if in.h.Editor != nil && in.o.VSCode != nil {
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
	return nil
}

func (in *installation) installHooks(context.Context) error {
	if !in.hooks {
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
			in.h.say("%s: warning: %s", file.Path, strings.ReplaceAll(warning, `"sessionbay `, `"`+in.command()+" "))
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
		Program: in.p.program, Log: in.p.log(), Env: agentEnv(in.h, in.p),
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
		in.noLinger = err // said at the end, where it is seen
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

// ErrNotOpen means that all is installed, and only the address of Options.Listen did not work out.
var ErrNotOpen = errors.New("SessionBay is installed, but something is wrong with the address")

// asks says that the user is asked how to open SessionBay: once, and not where that is settled already.
func (in *installation) asks() bool {
	return in.fresh && in.o.Headless && in.h.Terminal && in.o.Network != nil && in.o.Login != nil &&
		in.p.places.Addr == "" && !namesAddress(in.p.config, in.h.Home)
}

// reach says how to open SessionBay, or has the user choose. Only an address that was given as a flag
// fails the install.
func (in *installation) reach(ctx context.Context, command string) error {
	switch {
	case !in.service:
		return nil
	case in.o.Listen != "":
		if err := in.o.Network(ctx, in.o.Listen); err != nil {
			return fmt.Errorf("%w %s: %w", ErrNotOpen, in.o.Listen, err)
		}
	case in.asks():
		if err := in.o.Network(ctx, ""); err != nil {
			in.h.say("warning: %v\nTo choose again: %s network", err, command)
		}
	case in.o.Login != nil:
		if err := in.o.Login(in.p.data); err != nil {
			in.h.say("warning: %v: run %s login", err, command)
		}
	default:
		return nil
	}
	in.h.say("")
	return nil
}

func (in *installation) finish(ctx context.Context) error {
	command := in.command()
	if in.vscode {
		if err := in.h.Editor.Install(ctx, in.o.AcceptLicense); err != nil {
			in.h.say("warning: VS Code: %v\nTo try again: %s editor install", err, command)
		}
	}
	in.installBrowser(ctx)
	in.h.say("SessionBay %s is installed.\n", in.o.Version)
	failed := in.reach(ctx, command)
	in.h.say("Check the setup with: %s doctor", command)
	if in.noLinger != nil {
		in.h.say("\nwarning: linger could not be turned on: %v\n"+
			"Without it SessionBay AND its sessions stop when you log out of this machine, and nothing starts at boot. Run once:\n"+
			"  sudo loginctl enable-linger %s", in.noLinger, cmp.Or(in.h.User, `"$USER"`))
	}
	if in.o.Login != nil && command != appName { // an update tells nobody how to begin
		in.sayPath()
	}
	return failed
}

// sayPath says how the shell finds the program by its name.
func (in *installation) sayPath() {
	line := `echo 'export PATH="$HOME/.local/bin:$PATH"' >> `
	switch filepath.Base(in.h.Env["SHELL"]) {
	case "zsh":
		line += "~/.zshrc"
	case "fish":
		line = "fish_add_path ~/.local/bin"
	case "csh", "tcsh":
		line = `echo 'setenv PATH "$HOME/.local/bin:$PATH"' >> ~/.login`
	default:
		line += "~/.profile"
	}
	in.h.say("\nYour shell does not find sessionbay by its name yet, since ~/.local/bin is not in your PATH. Run this once:\n"+
		"  %s\nIt counts from your next login on. Until then, type %s", line, shownProgram)
}

func (in *installation) command() string { return Command(in.h.Home, in.h.Env["PATH"]) }

// shownProgram is the installed program as the user can type it whatever the PATH is.
const shownProgram = "~/.local/bin/" + appName

// Command is what to type for the program in a shell with this PATH: its name, or where the
// installer put it.
func Command(home, path string) string {
	bin := filepath.Join(home, ".local", "bin")
	if slices.ContainsFunc(filepath.SplitList(path), func(dir string) bool { return filepath.Clean(dir) == bin }) {
		return appName
	}
	if _, err := os.Stat(filepath.Join(bin, appName)); err != nil {
		return appName // it is somewhere else
	}
	return shownProgram
}
