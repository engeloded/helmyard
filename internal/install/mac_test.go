package install

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/service"
)

func newMac(t *testing.T) *rig {
	r := newRig(t)
	r.answers["tmux -V"] = "tmux 3.5a\n"
	r.host.OS = "darwin"
	r.host.FindAgent = func(context.Context, string, string) error { return nil }
	delete(r.host.Env, "XDG_RUNTIME_DIR")
	r.host.Env["SHELL"] = "/bin/zsh"
	r.host.Env["PATH"] = "/Users/x/.nvm/bin:relative:" + filepath.Join(r.home, ".local", "bin")
	return r
}

func (r *rig) agentFile() string {
	return filepath.Join(r.home, "Library", "LaunchAgents", "local.sessionbay.plist")
}

func (r *rig) none(prefixes ...string) {
	r.t.Helper()
	for _, call := range r.calls {
		if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(call, p) }) {
			r.t.Errorf("a Mac has no %s: %q", call, r.calls)
		}
	}
}

func TestMacInstallAndUninstall(t *testing.T) {
	r := newMac(t)
	r.check(r.install())
	plist := r.read(r.agentFile())
	env := service.Environment([]byte(plist))
	path := filepath.SplitList(env["PATH"])
	want := []string{"/Users/x/.nvm/bin", filepath.Join(r.home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}
	if len(path) < len(want) || !slices.Equal(path[:len(want)], want) {
		t.Errorf("PATH %q", path)
	}
	if env["LANG"] == "" || env["SESSIONBAY_ADDR"] == "" {
		t.Errorf("environment %v", env)
	}
	if !strings.Contains(plist, "<string>/bin/sh</string>") || env["SHELL"] != r.host.Env["SHELL"] {
		t.Error("it needs another shell than sh, or does not say which one is the user's")
	}
	if r.called("launchctl bootstrap gui/1000 "+r.agentFile()) != 1 {
		t.Errorf("calls %q", r.calls)
	}
	r.none("systemctl", "loginctl", "journalctl", "bash")

	// An upgrade replaces the loaded job.
	r.write(r.source, "program two")
	r.options.Version = "1.1.0"
	r.check(r.install())
	out, in := slices.Index(r.calls, "launchctl bootout gui/1000/local.sessionbay"), -1
	for i, call := range r.calls {
		if strings.HasPrefix(call, "launchctl bootstrap") {
			in = i
		}
	}
	if out < 0 || in < out {
		t.Errorf("calls %q", r.calls)
	}

	p := r.paths()
	r.write(filepath.Join(p.data, "daemon.log"), "log")
	r.check(os.MkdirAll(filepath.Join(p.data, "run"), 0o700))
	r.host.In = strings.NewReader("delete\n")
	r.check(r.uninstall(Removal{Purge: true}))
	if r.called("launchctl bootout gui/1000/local.sessionbay") != 1 {
		t.Errorf("calls %q", r.calls)
	}
	r.none("systemctl", "loginctl")
	for _, gone := range []string{r.agentFile(), p.program, p.data} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v\n%s", gone, err, r.out)
		}
	}
}

func TestMacInstallIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(r *rig)
		says   string
	}{
		"no tmux": {func(r *rig) {
			r.host.LookPath = lacks("tmux")
		}, "brew install tmux"},
		"no desktop session": {func(r *rig) { r.fails["launchctl print gui/1000"] = true }, "desktop"},
		"another daemon":     {func(r *rig) { r.daemonRuns() }, "stop it first"},
	} {
		r := newMac(t)
		c.break_(r)
		if err := r.install(); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Lstat(r.agentFile()); !os.IsNotExist(err) {
			t.Errorf("%s: wrote the job", name)
		}
	}
}

func TestMacLooksForAgentsWhereSessionsDo(t *testing.T) {
	r := newMac(t) // whose terminal has both
	r.host.FindAgent = func(_ context.Context, name, path string) error {
		if !strings.HasPrefix(path, "/Users/x/.nvm/bin:") || !strings.HasSuffix(path, ":/sbin") {
			t.Errorf("not the PATH of the service: %q", path)
		}
		if name == "codex" {
			return os.ErrNotExist
		}
		return nil
	}
	r.check(r.install())
	if out := r.out.String(); strings.Contains(out, "PATH of the login shell") {
		t.Errorf("one of the two is enough: %s", out)
	}
	r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), "agents: {claude: {harness: claude}, codex: {harness: codex}}\n")
	r.check(r.install())
	if out := r.out.String(); !strings.Contains(out, "warning: codex is not in the PATH of the login shell") || strings.Contains(out, "warning: claude") {
		t.Error(out)
	}
}

func TestMacInstallsAndRemovesVSCode(t *testing.T) {
	r := newMac(t)
	r.withEditor()
	yes := true
	r.options.VSCode, r.options.AcceptLicense = &yes, true
	r.check(r.install())
	if r.called("license true") != 1 || r.called("editor install true") != 1 {
		t.Errorf("%q", r.calls)
	}
	r.host.In = strings.NewReader("delete\n")
	r.check(r.uninstall(Removal{Purge: true}))
	if r.called("editor uninstall true") != 1 {
		t.Errorf("%q", r.calls)
	}
}

func TestMacShowsTheLogOfADaemonThatDoesNotStart(t *testing.T) {
	r := newMac(t)
	r.health = "0.0.1"
	r.options.Timeout = 1
	r.write(filepath.Join(r.paths().data, "daemon.log"), "the reason why\n")
	if err := r.install(); err == nil {
		t.Fatal("it started")
	}
	if !strings.Contains(r.out.String(), "the reason why") {
		t.Error(r.out.String())
	}
}
