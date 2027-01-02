package doctor_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

type machine struct {
	doctor.Host
	answers map[string]string // by the command line; a missing one fails
}

// healthy is a host on which every check passes.
func healthy(t *testing.T) *machine {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	m := &machine{Host: doctor.Host{
		OS:  "linux", // the tests of macOS set theirs
		UID: 1000, User: "someone", DataDir: filepath.Join(dir, "data"), ConfigFile: filepath.Join(dir, "config.yaml"),
		Socket: filepath.Join(dir, "tmux.sock"), UnitFile: filepath.Join(dir, "sessionbay.service"), ProcDir: filepath.Join(dir, "proc"),
		Program: filepath.Join(dir, "sessionbay"), Version: "1.0.0", Commit: "abc",
		HookFiles: []hooks.File{{Harness: store.HarnessClaude, Path: filepath.Join(dir, "settings.json")}},
	}}
	m.answers = map[string]string{
		"tmux -V":                            "tmux 3.5a",
		"systemctl --version":                "systemd 257 (257.1)\n+PAM",
		"systemctl --user is-system-running": "running",
		"loginctl show-user 1000 --property=Linger --value":  "yes",
		"systemctl --user is-enabled sessionbay.service":     "enabled",
		"systemctl --user is-active sessionbay.service":      "active",
		"tmux -S " + m.Socket + " display-message -p #{pid}": "4321",
	}
	m.Run = func(_ context.Context, name string, args ...string) (string, error) {
		out, ok := m.answers[strings.Join(append([]string{name}, args...), " ")]
		if !ok {
			return "", errors.New("exit status 1")
		}
		return out + "\n", nil
	}
	write := func(path, content string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(m.ConfigFile, "")
	write(filepath.Join(m.DataDir, "daemon.json"), "{}")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(m.ConfigFile, old, old); err != nil {
		t.Fatal(err)
	}
	write(m.UnitFile, "")
	write(m.Socket, "")
	write(filepath.Join(m.ProcDir, "4321", "cgroup"), "0::/user.slice/app.slice/run-abc.scope\n")
	if _, err := hooks.Install(m.HookFiles[0], m.Program, false); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m *machine) checks(t *testing.T, running bool) map[string]doctor.Check {
	t.Helper()
	var daemon *doctor.Running
	if running {
		daemon = &doctor.Running{Version: "1.0.0", Commit: "abc"}
	}
	out := map[string]doctor.Check{}
	for _, c := range m.Host.Checks(context.Background(), daemon) {
		out[c.Area] = c
	}
	return out
}

func TestAHealthyHost(t *testing.T) {
	m := healthy(t)
	checks := m.checks(t, true)
	for _, area := range []string{"tmux", "systemd", "linger", "service", "config", "tmux server", "hooks claude"} {
		if c, ok := checks[area]; !ok || c.Level != doctor.OK {
			t.Errorf("%s: %+v", area, c)
		}
	}
	if _, ok := checks["vs code"]; ok {
		t.Error("VS Code is not installed")
	}
}

func TestHostFaults(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(m *machine)
		area   string
		level  doctor.Level
		text   string
	}{
		"no tmux":     {func(m *machine) { delete(m.answers, "tmux -V") }, "tmux", doctor.Fail, "missing"},
		"old tmux":    {func(m *machine) { m.answers["tmux -V"] = "tmux 3.1c" }, "tmux", doctor.Fail, "3.2"},
		"no systemd":  {func(m *machine) { delete(m.answers, "systemctl --user is-system-running") }, "systemd", doctor.Warn, "does not answer"},
		"no linger":   {func(m *machine) { m.answers["loginctl show-user 1000 --property=Linger --value"] = "no" }, "linger", doctor.Warn, "stop when you log out of this machine, and nothing starts at bootsudo loginctl enable-linger someone"},
		"no unit":     {func(m *machine) { _ = os.Remove(m.UnitFile) }, "service", doctor.Warn, "not installed"},
		"disabled":    {func(m *machine) { delete(m.answers, "systemctl --user is-enabled sessionbay.service") }, "service", doctor.Fail, "enabled"},
		"inactive":    {func(m *machine) { delete(m.answers, "systemctl --user is-active sessionbay.service") }, "service", doctor.Fail, "does not run"},
		"other build": {func(m *machine) { m.Commit = "def" }, "service", doctor.Fail, "restart"},
		"new config": {func(m *machine) {
			later := time.Now().Add(time.Hour)
			_ = os.Chtimes(m.ConfigFile, later, later)
		}, "config", doctor.Warn, "changed"},
		"tmux in the service": {func(m *machine) {
			_ = os.WriteFile(filepath.Join(m.ProcDir, "4321", "cgroup"), []byte("0::/user.slice/app.slice/sessionbay.service\n"), 0o600)
		}, "tmux server", doctor.Fail, "restart"},
		"other program's hooks": {func(m *machine) { m.Program += "-moved" }, "hooks claude", doctor.Warn, "not"},
	} {
		m := healthy(t)
		c.break_(m)
		got := m.checks(t, true)[c.area]
		if got.Level != c.level || !strings.Contains(got.Message+got.Fix, c.text) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTheApprovalOfCodex(t *testing.T) {
	m := healthy(t)
	dir := t.TempDir()
	file := hooks.File{Harness: store.HarnessCodex, Path: filepath.Join(dir, "hooks.json")}
	m.HookFiles = append(m.HookFiles, file)
	fake, err := filepath.Abs("../hooks/testdata/fake-codex.py")
	if err != nil {
		t.Fatal(err)
	}
	codex := hooks.Codex{Program: fake, Env: []string{"PATH=/usr/bin:/bin"}}
	var missing error
	m.Codex = func() (hooks.Codex, error) { return codex, missing }
	want := func(level doctor.Level, text string) {
		t.Helper()
		if got := m.checks(t, true)["hooks codex"]; got.Level != level || !strings.Contains(got.Message+got.Fix, text) {
			t.Errorf("%+v", got)
		}
	}
	want(doctor.Warn, "sessionbay hooks install")
	if _, err := hooks.Install(file, m.Program, false); err != nil {
		t.Fatal(err)
	}
	want(doctor.Warn, "sessionbay hooks approve")
	if _, err := codex.Approve(context.Background(), file, m.Program); err != nil {
		t.Fatal(err)
	}
	want(doctor.OK, "approved")
	missing = errors.New("no codex here")
	want(doctor.Warn, "not known: no codex here")
	// An agent that is not on the machine needs no hooks.
	m.Found = func(h store.Harness) bool { return h == store.HarnessClaude }
	if got, ok := m.checks(t, true)["hooks codex"]; ok {
		t.Errorf("%+v", got)
	}
}

func TestVSCodeIsCheckedWhenInstalled(t *testing.T) {
	m := healthy(t)
	socket := filepath.Join(m.DataDir, "s") // the path of a socket is short
	record := func(version string) {
		dir := editor.Dir(m.DataDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw := `{"version":"` + version + `","socket":"` + socket + `"}`
		if err := os.WriteFile(filepath.Join(dir, "installed.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record(editor.Pinned.Version)
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.Fail || !strings.Contains(c.Fix, "sessionbay-editor") {
		t.Errorf("%+v", c)
	}
	m.answers["systemctl --user is-active "+editor.UnitName] = "active"
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.Fail || !strings.Contains(c.Message, "socket") {
		t.Errorf("%+v", c)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.OK {
		t.Errorf("%+v", c)
	}
	record("0.1.0")
	if c := m.checks(t, true)["vs code"]; c.Level != doctor.Warn || !strings.Contains(c.Message, "0.1.0") {
		t.Errorf("%+v", c)
	}
}

// The skill is optional, so only one that is there and behind is told.
func TestAnOldSkillIsTold(t *testing.T) {
	m := healthy(t)
	file := agentskill.File{Harness: store.HarnessClaude, Path: filepath.Join(t.TempDir(), "sessionbay", "SKILL.md")}
	m.SkillFiles = []agentskill.File{file}
	quiet := func(why string) {
		t.Helper()
		if got, ok := m.checks(t, true)["skill claude"]; ok {
			t.Errorf("%s: %+v", why, got)
		}
	}
	quiet("not installed")
	if err := agentskill.Install(file); err != nil {
		t.Fatal(err)
	}
	quiet("as it should be")
	earlier := "earlier\n"
	sum := sha256.Sum256([]byte(earlier))
	text := fmt.Sprintf("%s<!-- sessionbay-skill %x -->\n", earlier, sum[:4])
	if err := os.WriteFile(file.Path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := m.checks(t, true)["skill claude"]; got.Level != doctor.Warn || got.Fix != "sessionbay skill install claude" {
		t.Errorf("%+v", got)
	}
}
