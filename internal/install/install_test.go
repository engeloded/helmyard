package install

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"crypto/sha256"
	"fmt"
	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/update"
)

func TestInstallAgainAndUpgrade(t *testing.T) {
	r := newRig(t)
	r.host.Env["SESSIONBAY_DATA_DIR"] = filepath.Join(r.home, "my data")
	logins := ""
	r.options.Login = func(dir string) error { logins = dir; return nil }
	r.check(r.install())
	p := r.paths()
	if r.read(p.program) != "program one" || !strings.Contains(r.read(p.unit), `SESSIONBAY_DATA_DIR=`+p.data+`"`) {
		t.Error("program or unit")
	}
	if !r.linger || logins != p.data || !strings.Contains(r.out.String(), "sessionbay doctor") {
		t.Error("linger, login or the last word")
	}
	want := []string{"systemctl --user daemon-reload", "loginctl show-user", "loginctl enable-linger",
		"systemctl --user enable sessionbay.service", "systemctl --user restart sessionbay.service", "GET /api/healthz"}
	at := 0
	for _, call := range r.calls {
		if at < len(want) && strings.HasPrefix(call, want[at]) {
			at++
		}
	}
	if at != len(want) {
		t.Errorf("%q", r.calls)
	}

	before := r.tree()
	r.check(r.install())
	if !maps.Equal(before, r.tree()) {
		t.Error("an install again changed files")
	}

	// Another shell that lacks the variable, and no terminal: the earlier answers and folders.
	delete(r.host.Env, "SESSIONBAY_DATA_DIR")
	r.write(r.source, "program two")
	r.options.Version, r.options.Hooks = "1.1.0", nil
	r.active = true
	r.daemonRuns()
	r.check(r.install())
	if r.read(p.program) != "program two" || r.read(p.previous) != "program one" ||
		!strings.Contains(r.read(p.unit), p.data) || !strings.Contains(r.read(p.manifest()), "1.1.0") {
		t.Error("the upgrade")
	}
	r.write(r.source, "program three")
	r.check(r.install())
	if r.read(p.previous) != "program two" {
		t.Error("previous is not the one before")
	}
}

func TestPackagedInstallerWaitsForEditorAndCanRunInsideAnAppUpgrade(t *testing.T) {
	r := newRig(t)
	data := r.paths().data
	editorLock, err := update.Lock(data)
	r.check(err)
	before := r.tree()
	if err := r.install(); !errors.Is(err, update.ErrBusy) {
		t.Errorf("packaged install during Editor update: %v", err)
	}
	if !maps.Equal(before, r.tree()) || r.called("systemctl --user restart") != 0 {
		t.Error("the app installer changed files or restarted the daemon during an Editor update")
	}
	r.check(editorLock.Close())

	app, err := update.Begin(data, "1.0.0", "1.1.0")
	r.check(err)
	defer func() { r.check(app.End(update.Done, nil)) }()
	r.check(r.install())
	if r.called("systemctl --user restart") != 1 {
		t.Errorf("nested app installer did not restart the daemon: %v", r.calls)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	r := newRig(t)
	r.options.DryRun, r.options.Hooks = true, nil
	before := r.tree()
	r.check(r.install())
	if !maps.Equal(before, r.tree()) || !strings.Contains(r.out.String(), "nothing is written") {
		t.Error(r.out.String())
	}
	if r.called("loginctl enable") != 0 || r.called("systemctl --user restart") != 0 || r.called("systemctl --user daemon") != 0 {
		t.Errorf("%q", r.calls)
	}
}

func TestEachFailedCheckWritesNothing(t *testing.T) {
	listen := func(r *rig, host string) {
		_, port, _ := net.SplitHostPort(r.host.Env["SESSIONBAY_ADDR"])
		l, err := net.Listen("tcp", net.JoinHostPort(host, port))
		if err != nil {
			r.t.Skip(err)
		}
		r.t.Cleanup(func() { _ = l.Close() })
	}
	for name, c := range map[string]struct {
		spoil func(r *rig)
		says  string
	}{
		"root": {func(r *rig) { r.host.UID = 0 }, "root"},
		"no tmux": {func(r *rig) {
			r.host.OSRelease = "ID=mint\nID_LIKE=\"ubuntu debian\"\n"
			r.host.LookPath = lacks("tmux")
		}, "sudo apt install tmux"},
		"old tmux":        {func(r *rig) { r.answers["tmux -V"] = "tmux 3.1c\n" }, "too old"},
		"no systemd":      {func(r *rig) { r.answers["systemctl --user is-system-running"] = "offline\n" }, "--no-service"},
		"port taken":      {func(r *rig) { listen(r, "127.0.0.1") }, "is taken"},
		"other port":      {func(r *rig) { listen(r, "::1") }, "is taken"},
		"foreign program": {func(r *rig) { r.write(r.paths().program, "another's") }, "not of this installer"},
		"link": {func(r *rig) {
			r.write(r.paths().program+".real", "x")
			r.check(os.Symlink(r.paths().program+".real", r.paths().program))
		}, "link"},
		"foreign unit":   {func(r *rig) { r.write(r.paths().unit, "[Service]\n") }, "not of this installer"},
		"bad hooks file": {func(r *rig) { r.write(filepath.Join(r.home, ".claude", "settings.json"), "{") }, "leave out --hooks"},
		"manual daemon":  {func(r *rig) { r.daemonRuns() }, "stop it first"},
		"line break":     {func(r *rig) { r.host.Env["SESSIONBAY_CONFIG"] = "/a\nb" }, "line break"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			c.spoil(r)
			before := r.tree()
			err := r.install()
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("%v", err)
			}
			if !maps.Equal(before, r.tree()) || r.called("loginctl enable") != 0 {
				t.Error("something was written")
			}
		})
	}
}

func TestWithoutServiceAndWithAnswersAtATerminal(t *testing.T) {
	r := newRig(t)
	r.answers["systemctl --user is-system-running"] = "offline\n"
	no := false
	r.options.Service, r.options.Hooks = &no, nil
	r.host.Terminal, r.host.In = true, strings.NewReader("")
	r.check(r.install())
	p := r.paths()
	if _, err := os.Stat(p.unit); !os.IsNotExist(err) || r.called("loginctl") != 0 {
		t.Error("a unit or linger without a service")
	}
	if _, err := os.Stat(filepath.Join(r.home, ".claude")); !os.IsNotExist(err) {
		t.Error("hooks that nobody asked for")
	}
	// Remembered, without a terminal.
	r.options.Service, r.host.Terminal = nil, false
	r.check(r.install())
}

// An upgrade brings the skill up to date where the user has it, and only there.
func TestAnUpgradeUpdatesTheSkillThatIsThere(t *testing.T) {
	old := "the text of an earlier version\n"
	old += fmt.Sprintf("<!-- sessionbay-skill %x -->\n", sha256.Sum256([]byte(old)))
	old = strings.Replace(old, old[strings.LastIndex(old, "skill ")+14:], " -->\n", 1) // the mark has 8 digits of it
	edited := "my words\n" + old
	r := newRig(t)
	named := filepath.Join(filepath.Dir(r.home), "claude of the login shell")
	r.host.LoginEnv = func(context.Context) (map[string]string, error) {
		return map[string]string{"CLAUDE_CONFIG_DIR": named}, nil
	}
	usual := agentskill.DefaultFiles(r.home, func(string) string { return "" })
	inShell := agentskill.DefaultFiles(r.home, func(string) string { return named })[0]
	r.check(r.install())
	for _, file := range append(usual, inShell) {
		if agentskill.Of(file).State != agentskill.StateMissing {
			t.Errorf("an install added %s", file.Path)
		}
	}
	r.write(inShell.Path, old)
	r.write(usual[1].Path, edited)
	if agentskill.Of(inShell).State != agentskill.StateOld || agentskill.Of(usual[1]).State != agentskill.StateEdited {
		t.Fatalf("%+v %+v", agentskill.Of(inShell), agentskill.Of(usual[1]))
	}
	r.options.DryRun = true
	r.check(r.install())
	r.options.DryRun = false
	if agentskill.Of(inShell).State != agentskill.StateOld || !strings.Contains(r.out.String(), "  update the skill for agents: "+inShell.Path) {
		t.Errorf("the dry run: %+v\n%s", agentskill.Of(inShell), r.out)
	}
	r.write(r.source, "program two")
	r.check(r.install())
	if agentskill.Of(inShell).State != agentskill.StateOK || !strings.Contains(r.out.String(), "updated the skill for agents: "+inShell.Path) {
		t.Errorf("it was not updated: %+v\n%s", agentskill.Of(inShell), r.out)
	}
	if got, err := os.ReadFile(usual[1].Path); err != nil || string(got) != edited {
		t.Errorf("the edited one was changed: %v %s", err, got)
	}
	if agentskill.Of(usual[0]).State != agentskill.StateMissing {
		t.Error("the upgrade added a skill")
	}
	// What cannot be written is a warning, and the upgrade succeeds.
	r.write(inShell.Path, old)
	folder := filepath.Dir(inShell.Path)
	r.check(os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	r.check(r.install())
	r.host.LoginEnv = func(context.Context) (map[string]string, error) { return nil, errors.New("no answer") }
	r.check(r.install())
	if !strings.Contains(r.out.String(), "could not be asked where Claude Code keeps its files: no answer") {
		t.Errorf("it does not say that it could not look everywhere:\n%s", r.out)
	}
	if os.Getuid() != 0 && !strings.Contains(r.out.String(), "was not updated: ") {
		t.Errorf("it does not say that the old text stays:\n%s", r.out)
	}
}

// Hooks are never installed or taken out but on the user's word, also by an upgrade.
func TestTheHooksStayAsTheyAreWithoutTheFlag(t *testing.T) {
	r := newRig(t)
	claude, codex := filepath.Join(r.home, ".claude", "settings.json"), filepath.Join(r.home, ".codex", "hooks.json")
	r.options.Hooks = nil
	r.check(r.install())
	for _, path := range []string{claude, codex} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s was made", path)
		}
	}
	if strings.Contains(strings.ToLower(r.out.String()), "hooks") {
		t.Error(r.out.String())
	}
	yes, no := true, false
	r.options.Hooks = &yes
	r.check(r.install())
	r.check(os.Remove(codex))
	before := r.read(claude)
	for _, answer := range []*bool{nil, &no} {
		r.options.Hooks = answer
		r.check(r.install())
		if _, err := os.Stat(codex); !os.IsNotExist(err) || r.read(claude) != before {
			t.Error("an upgrade changed the hooks")
		}
	}
}

func TestTheAddressOfTheConfiguration(t *testing.T) {
	r := newRig(t)
	delete(r.host.Env, "SESSIONBAY_ADDR")
	r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), "listen: 0.0.0.0:7272\n")
	p := r.paths()
	if p.addr != "0.0.0.0:7272" || p.unitEnv["SESSIONBAY_ADDR"] != "" {
		t.Errorf("%q, unit %q", p.addr, p.unitEnv)
	}
}

// The variable counts more than the file, also when it names the usual address: without it in the
// unit the service would listen at the file's.
func TestTheVariableIsKeptWhereTheFileSaysOtherwise(t *testing.T) {
	r := newRig(t)
	file := filepath.Join(r.home, ".config", "sessionbay", "config.yaml")
	for _, c := range []struct{ file, env, unit string }{
		{"listen: 0.0.0.0:7272\n", defaultAddr, defaultAddr},
		{"listen: 0.0.0.0:7272\n", "0.0.0.0:7272", ""},
		{"", "127.0.0.1:7272", "127.0.0.1:7272"},
		{"", defaultAddr, ""},
	} {
		r.write(file, c.file)
		r.host.Env["SESSIONBAY_ADDR"] = c.env
		if p := r.paths(); p.addr != c.env || p.unitEnv["SESSIONBAY_ADDR"] != c.unit {
			t.Errorf("%+v: %q, unit %q", c, p.addr, p.unitEnv)
		}
	}
}

func TestARefusedLingerIsAWarning(t *testing.T) {
	r := newRig(t)
	r.fails["loginctl enable-linger"] = true
	r.check(r.install())
	out := r.out.String()
	if at := strings.Index(out, "stop when you log out"); at < strings.Index(out, "sessionbay doctor") || !strings.HasSuffix(out, "\n  sudo loginctl enable-linger someone\n") {
		t.Error("not said at the end")
	}
	if strings.Contains(r.read(r.paths().manifest()), `"linger": true`) {
		t.Error(out)
	}
}

func TestAgentsThatTheInstallerWarnsOf(t *testing.T) {
	const none = "warning: neither claude nor codex is in the PATH"
	for name, c := range map[string]struct {
		config  string
		missing []string
		want    []string
	}{
		"both there": {"", nil, nil}, "only claude": {"", []string{"codex"}, nil}, "only codex": {"", []string{"claude"}, nil},
		"none":             {"", []string{"claude", "codex"}, []string{none}},
		"a refused file":   {"nope: 1\n", []string{"claude", "codex"}, []string{none}},
		"a chosen default": {"default_agent: codex\n", []string{"codex"}, []string{"warning: codex is not"}},
		"a wrapper": {"agents: {work: {harness: claude, command: [my-wrapper]}, codex: {harness: codex}}\n", []string{"my-wrapper", "claude"},
			[]string{"warning: my-wrapper is not"}},
	} {
		r := newRig(t)
		if c.config != "" {
			r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), c.config)
		}
		r.host.FindAgent = func(_ context.Context, name, _ string) error {
			if slices.Contains(c.missing, name) {
				return errors.New("not there")
			}
			return nil
		}
		r.check(r.install())
		out := r.out.String()
		if strings.Count(out, "PATH of the login shell") != len(c.want) {
			t.Errorf("%s: %s", name, out)
		}
		for _, text := range c.want {
			if !strings.Contains(out, text) {
				t.Errorf("%s: no %q in %s", name, text, out)
			}
		}
	}
}

// The way into the PATH is said once, last, and what is to be typed works before it was gone.
func TestAnInstallOutsideThePATH(t *testing.T) {
	const command = "~/.local/bin/sessionbay"
	for _, c := range []struct{ shell, profile string }{{"/usr/bin/zsh", "~/.zshrc"}, {"/bin/bash", "~/.profile"}, {"/bin/dash", "~/.profile"}, {"", "~/.profile"}} {
		r := newRig(t)
		r.host.Env["PATH"], r.host.Env["SHELL"] = "/usr/bin:/bin", c.shell
		r.options.Login = func(string) error { r.host.say("LOGIN"); return nil }
		r.fails["loginctl enable-linger"], r.answers["loginctl enable-linger"] = true, "Access denied\n"
		r.check(r.install())
		_, end, _ := strings.Cut(r.out.String(), "SessionBay 1.0.0")
		want := ` is installed.

LOGIN

Check the setup with: ~/.local/bin/sessionbay doctor

warning: linger could not be turned on: loginctl enable-linger: exit status 1: Access denied
Without it SessionBay AND its sessions stop when you log out of this machine, and nothing starts at boot. Run once:
  sudo loginctl enable-linger someone

Your shell does not find sessionbay by its name yet, since ~/.local/bin is not in your PATH. Run this once:
  echo 'export PATH="$HOME/.local/bin:$PATH"' >> ` + c.profile + `
It counts from your next login on. Until then, type ~/.local/bin/sessionbay
`
		if end != want {
			t.Errorf("%s\nwant\n%s", end, want)
		}
		if out := r.out.String(); strings.Contains(out, "not in your PATH\n") || strings.Contains(out, `"sessionbay hooks`) || !strings.Contains(out, `"`+command+` hooks approve"`) {
			t.Error(out)
		}
		if got := Command(r.home, "/bin:"+filepath.Join(r.home, ".local", "bin")+"/"); got != "sessionbay" {
			t.Errorf("%q", got)
		}
		if got := Command(t.TempDir(), "/bin"); got != "sessionbay" {
			t.Errorf("without an install: %q", got)
		}
	}
	// An update has nobody to tell.
	r := newRig(t)
	r.host.Env["PATH"] = "/usr/bin"
	r.check(r.install())
	if strings.Contains(r.out.String(), "export PATH") {
		t.Error(r.out.String())
	}
}

func TestAServiceThatDoesNotStartShowsItsJournal(t *testing.T) {
	r := newRig(t)
	r.health = "0.9"
	r.answers["journalctl --user --unit sessionbay.service --lines 20 --no-pager"] = "the reason\n"
	if err := r.install(); err == nil || !strings.Contains(r.out.String(), "the reason") {
		t.Errorf("%v\n%s", err, r.out)
	}
}

var installSteps = []string{"manifest", "program", "hooks", "unit", "linger", "enable", "service", "skills"}

func TestCutOffAfterEachStepAndRunAgain(t *testing.T) {
	cut := errors.New("cut")
	for _, at := range installSteps {
		for _, then := range []string{"install", "upgrade", "uninstall"} {
			t.Run(at+" then "+then, func(t *testing.T) {
				r := newRig(t)
				seen := []string{}
				r.options.After = func(step string) error {
					seen = append(seen, step)
					if step == at {
						return cut
					}
					return nil
				}
				if err := r.install(); !errors.Is(err, cut) {
					t.Fatalf("%v after %q", err, seen)
				}
				r.options.After = nil
				if then == "uninstall" {
					r.check(r.uninstall(Removal{}))
					got := slices.Sorted(maps.Keys(r.tree(".local/share/sessionbay")))
					// Linger stays without a terminal to ask.
					if !r.linger && !slices.Equal(got, []string{".", ".local", ".local/share"}) {
						t.Errorf("left: %q", got)
					}
					return
				}
				if then == "upgrade" {
					r.write(r.source, "program two")
				}
				r.check(r.install())
				if r.read(r.paths().program) != r.read(r.source) {
					t.Error("the program")
				}
			})
		}
	}
}
