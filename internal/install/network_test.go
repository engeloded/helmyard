package install

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// It is asked in a new install only, at a terminal of a machine without a screen, and only where nothing
// says yet where SessionBay is to be reached.
func TestWhenTheInstallerAsksHowToOpenSessionBay(t *testing.T) {
	off := false
	for name, c := range map[string]struct {
		change func(r *rig)
		want   string
	}{
		"a new install without a screen": {func(*rig) {}, "ask"},
		"without a terminal":             {func(r *rig) { r.host.Terminal = false }, "login"},
		"with a screen":                  {func(r *rig) { r.options.Headless = false }, "login"},
		"an update":                      {func(r *rig) { r.options.Login = nil }, ""},
		"without a service":              {func(r *rig) { r.options.Service = &off }, ""},
		"an address in the environment":  {func(r *rig) { r.host.Env["SESSIONBAY_ADDR"] = "127.0.0.1:7171" }, "login"},
		"an address in the file":         {func(r *rig) { r.configure("listen: 127.0.0.1:7171\n") }, "login"},
		"another file":                   {func(r *rig) { r.configure("tasks: {mode: off}\n") }, "ask"},
		"a file that is refused":         {func(r *rig) { r.configure("nope: 1\n") }, "login"},
		"installed before":               {func(r *rig) { r.check(r.install()) }, "login"},
		"an address as a flag":           {func(r *rig) { r.options.Listen, r.host.Terminal = "10.8.0.20", false }, "10.8.0.20"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.atTheUsualAddress()
			r.host.Terminal, r.options.Headless = true, true
			said := ""
			r.options.Login = func(string) error { said += "login"; return nil }
			r.options.Network = func(_ context.Context, address string) error {
				if said += address; address == "" {
					said += "ask"
				}
				return nil
			}
			c.change(r)
			said = ""
			r.check(r.install())
			if said != c.want {
				t.Errorf("%q, not %q", said, c.want)
			}
		})
	}
}

// atTheUsualAddress has nothing name an address. The usual one can be taken on the machine of the test, so
// the service counts as running there.
func (r *rig) atTheUsualAddress() {
	delete(r.host.Env, "SESSIONBAY_ADDR")
	r.daemonRuns()
	r.active = true
}

func (r *rig) configure(text string) {
	r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), text)
}

func TestAnAddressThatCannotBeOpened(t *testing.T) {
	r := newRig(t)
	r.options.Listen = "10.8.0.20"
	r.options.Network = func(context.Context, string) error { return errors.New("no such address") }
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "SESSIONBAY_ADDR") {
		t.Errorf("with the variable: %v", err)
	}
	r.atTheUsualAddress()
	before := r.tree()
	off := false
	r.options.Service = &off
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "service") || len(r.tree()) != len(before) {
		t.Errorf("without the service: %v", err)
	}
	r.options.Service, r.options.DryRun = nil, true
	if r.check(r.install()); !strings.Contains(r.out.String(), "at 10.8.0.20, over plain HTTP") {
		t.Error(r.out.String())
	}
	r.options.DryRun = false
	if err := r.install(); err == nil || !strings.Contains(err.Error(), "is installed, but something is wrong with the address 10.8.0.20: no such address") || !errors.Is(err, ErrNotOpen) {
		t.Errorf("%v", err)
	}
	// The question alone never fails an install.
	r = newRig(t)
	r.atTheUsualAddress()
	r.host.Terminal, r.options.Headless = true, true
	r.options.Login = func(string) error { return nil }
	r.options.Network = func(context.Context, string) error { return errors.New("no such address") }
	if r.check(r.install()); !strings.Contains(r.out.String(), "no such address\nTo choose again: sessionbay network") {
		t.Error(r.out.String())
	}
}

func TestWhyTheDaemonFailed(t *testing.T) {
	for _, name := range []string{"bash", "sh", "sessionbay"} {
		whyTheDaemonFailed(t, name)
	}
}

func whyTheDaemonFailed(t *testing.T, program string) {
	t.Helper()
	for state, want := range map[string]string{
		"ActiveState=active\nSubState=running\n": "", "ActiveState=activating\nSubState=start\n": "",
		"ActiveState=failed\nSubState=failed\n": "address already in use", "ActiveState=activating\nSubState=auto-restart\n": "address already in use",
	} {
		h := &Host{OS: "linux", Home: t.TempDir(), Env: map[string]string{}, Run: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "journalctl" {
				return strings.ReplaceAll("Jan 02 09:14:00 box NAME[7]: starting\nJan 02 09:14:01 box NAME[7]: address already in use\n"+
					"Jan 02 09:14:01 box systemd[1]: sessionbay.service: Failed, see bash[7]: it.\n", "NAME", program), nil
			}
			return state, nil
		}}
		if got := h.DaemonFailed(t.Context()); got != want {
			t.Errorf("%q: %q", state, got)
		}
		if h.OS = "darwin"; h.DaemonFailed(t.Context()) != "" {
			t.Error("certain on a Mac")
		}
	}
}
