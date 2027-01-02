package doctor_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/editor"
)

const job = "launchctl print gui/1000/local.sessionbay"

func healthyMac(t *testing.T) *machine {
	m := healthy(t)
	m.OS = "darwin"
	for name := range m.answers {
		if strings.HasPrefix(name, "systemctl") || strings.HasPrefix(name, "loginctl") {
			delete(m.answers, name)
		}
	}
	m.answers["launchctl print gui/1000"] = "gui/1000 = {}"
	m.answers[job] = "local.sessionbay = {\n\tstate = running\n\tpid = 100\n}"
	m.answers["ps -o pgid= -p 4321"] = " 4321"
	m.answers["ps -o pgid= -p 100"] = " 100"
	if _, err := appdir.BrowserHost(m.DataDir); err != nil {
		t.Fatal(err)
	}
	m.Lookup = func(_ context.Context, host string) ([]string, error) {
		if !strings.HasSuffix(host, ".sessionbay.localhost") {
			t.Errorf("looked for %q", host)
		}
		return []string{"::1", "127.0.0.1"}, nil
	}
	return m
}

func TestAHealthyMac(t *testing.T) {
	checks := healthyMac(t).checks(t, true)
	for _, area := range []string{"tmux", "launchd", "service", "config", "tmux server", "browser", "hooks claude"} {
		if c, ok := checks[area]; !ok || c.Level != doctor.OK {
			t.Errorf("%s: %+v", area, c)
		}
	}
	for _, area := range []string{"systemd", "linger", "vs code"} {
		if c, ok := checks[area]; ok {
			t.Errorf("a Mac has no %s: %+v", area, c)
		}
	}
}

func TestVSCodeOnAMacIsChecked(t *testing.T) {
	m := healthyMac(t)
	if err := os.MkdirAll(editor.Dir(m.DataDir), 0o700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(m.DataDir, "s")
	raw := `{"version":"` + editor.Pinned.Version + `","socket":"` + socket + `"}`
	if err := os.WriteFile(filepath.Join(editor.Dir(m.DataDir), "installed.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.Fail || c.Fix != "launchctl kickstart -k gui/$(id -u)/local.sessionbay.editor" {
		t.Errorf("%+v", c)
	}
	m.answers[job+".editor"] = "pid = 101"
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.OK {
		t.Errorf("%+v", c)
	}
}

func TestMacFaults(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(m *machine)
		area   string
		level  doctor.Level
		text   string
	}{
		"no tmux":     {func(m *machine) { delete(m.answers, "tmux -V") }, "tmux", doctor.Fail, "brew install tmux"},
		"old tmux":    {func(m *machine) { m.answers["tmux -V"] = "tmux 3.1c" }, "tmux", doctor.Fail, "brew upgrade tmux"},
		"no desktop":  {func(m *machine) { delete(m.answers, "launchctl print gui/1000") }, "launchd", doctor.Warn, "desktop"},
		"no job file": {func(m *machine) { _ = os.Remove(m.UnitFile) }, "service", doctor.Warn, "not installed"},
		"not loaded":  {func(m *machine) { delete(m.answers, job) }, "service", doctor.Fail, "launchctl bootstrap"},
		"not running": {func(m *machine) { m.answers[job] = "state = spawn scheduled" }, "service", doctor.Fail, "daemon.log"},
		"other build": {func(m *machine) { m.Commit = "def" }, "service", doctor.Fail, "launchctl kickstart"},
		"no such name": {func(m *machine) {
			m.Lookup = func(context.Context, string) ([]string, error) { return nil, errors.New("no such host") }
		}, "browser", doctor.Warn, "/etc/hosts"},
		"a name of another machine": {func(m *machine) {
			m.Lookup = func(context.Context, string) ([]string, error) { return []string{"192.0.2.1"}, nil }
		}, "browser", doctor.Warn, "Safari"},
		"shared group": {func(m *machine) { m.answers["ps -o pgid= -p 4321"] = " 100" },
			"tmux server", doctor.Fail, "process group"},
	} {
		m := healthyMac(t)
		c.break_(m)
		got := m.checks(t, true)[c.area]
		if got.Level != c.level || !strings.Contains(got.Message+got.Fix, c.text) || strings.Contains(got.Fix, "systemctl") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
