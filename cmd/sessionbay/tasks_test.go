package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/install"
)

// program builds this program, since "taskctl" replaces the process.
func program(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sessionbay")
	if out, err := exec.Command("go", "build", "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return path
}

func TestTasksCommands(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root is refused")
	}
	if err := exec.Command("python3", "-I", "-c", "import sys; sys.exit(sys.version_info < (3, 11))").Run(); err != nil {
		t.Skip("no Python 3.11 or later here")
	}
	binary, home, repo := program(t), t.TempDir(), t.TempDir()
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com"}
	call := func(name string, args ...string) (int, string) {
		cmd := exec.Command(name, args...)
		cmd.Dir, cmd.Env = repo, env
		out, err := cmd.CombinedOutput()
		if err != nil && cmd.ProcessState == nil {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}
	// Python would import this one from the folder it is called in.
	if err := os.WriteFile(filepath.Join(repo, "json.py"), []byte("raise SystemExit('planted')"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".config", "sessionbay", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	// The ticket board is off until the configuration turns it on, also where it is installed.
	// What is there can still be seen and removed.
	refused := func() {
		t.Helper()
		for _, args := range [][]string{{"tasks"}, {"tasks", "install", "--mcp"},
			{"taskctl"}, {"taskctl", "--help"}, {"taskctl", "list"}, {"taskctl", "mcp"}} {
			code, out := call(binary, args...)
			if code != exitFailed || strings.Count(out, "\n") != 1 || !strings.Contains(out, "experimental: { tasks: true }") {
				t.Errorf("%q: %d %s", args, code, out)
			}
		}
		if _, out := call(binary, "--help"); strings.Contains(out, "sessionbay tasks") || strings.Contains(out, "taskctl") {
			t.Error("the help names it")
		}
	}
	configure := func(text string) {
		t.Helper()
		if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refused()
	for _, args := range [][]string{{"tasks", "status"}, {"tasks", "uninstall"}} {
		if code, out := call(binary, args...); code != exitOK || !strings.Contains(out, "not installed") {
			t.Errorf("%q: %d %s", args, code, out)
		}
	}
	configure("experimental: { jira: true }\n")
	refused()
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "sessionbay", "tasks")); err == nil {
		t.Error("a refused install left something")
	}
	configure("experimental: { tasks: maybe }\n")
	if code, out := call(binary, "taskctl", "list"); code != exitFailed || !strings.Contains(out, "config.yaml:1") {
		t.Errorf("a broken configuration: %d %s", code, out)
	}
	configure("listen: nonsense\nexperimental: { tasks: true }\n")
	if code, out := call(binary, "taskctl", "list"); code != exitFailed || !strings.Contains(out, "config.yaml:1") || strings.Contains(out, "tasks: true") {
		t.Errorf("an error elsewhere: %d %s", code, out)
	}
	configure("experimental: { tasks: true }\n")
	if _, out := call(binary, "--help"); !strings.Contains(out, "sessionbay tasks install") || !strings.Contains(out, "sessionbay taskctl") {
		t.Error("the help does not name it")
	}
	create := []string{"taskctl", "create", "--title", "First", "--type", "Task", "--priority", "P1", "--component", "Till", "--effort", "S"}
	for _, step := range []struct {
		code int
		says string
		args []string
	}{
		{exitOK, "not installed", []string{"tasks", "status"}},
		{exitFailed, "sessionbay tasks install", []string{"taskctl", "list"}},
		{exitUsage, "usage", []string{"tasks"}},
		{exitUsage, "usage", []string{"tasks", "status", "x"}},
		{exitOK, "is installed", []string{"tasks", "install"}},
		{exitOK, "tasks install --mcp", []string{"tasks", "status"}},
		{exitFailed, "project add", []string{"taskctl", "list"}},
		{exitFailed, "", []string{"taskctl", "project", "add", "shop", "--root", repo}}, // no repository yet
	} {
		if code, out := call(binary, step.args...); code != step.code || !strings.Contains(out, step.says) {
			t.Errorf("%q: %d %s", step.args, code, out)
		}
	}
	call("git", "init", "-q")
	for _, step := range []struct {
		code int
		says string
		args []string
	}{
		{exitOK, "added project shop", []string{"taskctl", "project", "add", "shop", "--root", repo}},
		{exitOK, "TASK-001", create},
		{exitOK, `"title": "First"`, []string{"taskctl", "--json", "read", "1"}},
		{2, "TASK-009", []string{"taskctl", "read", "TASK-009"}},
		{exitFailed, "tasks install --mcp", []string{"taskctl", "mcp"}},
	} {
		if code, out := call(binary, step.args...); code != step.code || !strings.Contains(out, step.says) {
			t.Errorf("%q: %d %s", step.args, code, out)
		}
	}
	configure("")
	refused()
	for _, step := range []struct {
		code int
		says string
		args []string
	}{
		{exitOK, "installed, with Python", []string{"tasks", "status"}}, // turned off, it kept all
		{exitOK, "not installed", []string{"tasks", "uninstall"}},
		{exitFailed, "experimental: { tasks: true }", []string{"taskctl", "list"}},
	} {
		if code, out := call(binary, step.args...); code != step.code || !strings.Contains(out, step.says) {
			t.Errorf("%q: %d %s", step.args, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "sessionbay", "tasks", "shop.json")); err != nil {
		t.Error("the settings must stay:", err)
	}
	if tickets, _ := filepath.Glob(filepath.Join(repo, "tasks", "todo", "TASK-001-*.md")); len(tickets) != 1 {
		t.Error("the ticket must stay")
	}
}

func TestDoctorKnowsWhetherTheTicketEngineIsOn(t *testing.T) {
	editorHome(t)
	on := &config.Config{}
	on.Experimental.Tasks = true
	for _, c := range []struct {
		cfg       *config.Config
		want, off bool
	}{{nil, false, false}, {&config.Config{}, true, true}, {on, true, false}} {
		h, _, err := doctorHost(c.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if (h.Tasks != nil) != c.want || h.TasksOff != c.off {
			t.Errorf("%+v: %v", c.cfg, h.Tasks)
		}
	}
}

func TestTheInstallerKnowsTheTicketEngine(t *testing.T) {
	editorHome(t)
	h, err := host(os.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	if h.Tasks == nil {
		t.Error("an uninstall would leave the ticket engine")
	}
	var _ install.Tasks = h.Tasks
}
