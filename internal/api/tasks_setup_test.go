package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/update"
)

// taskHost has a fake Python and a tiny engine.
type taskHost struct {
	version string // "" for no Python at all
	pip     error
	// wait holds the download until it is closed or the job ends.
	wait chan struct{}
}

func (r *rig) taskHost() *taskHost {
	h := &taskHost{version: "3 13"}
	python := filepath.Join(r.dir, "python3")
	writeFile(r.t, python, "")
	run := func(ctx context.Context, name string, args ...string) (string, error) {
		call := strings.Join(args, " ")
		switch {
		case strings.Contains(call, "version_info"):
			return h.version + " " + python + "\n", nil
		case strings.Contains(call, "-m venv"):
			bin := filepath.Join(args[len(args)-1], "bin")
			return "", errors.Join(os.MkdirAll(bin, 0o700), os.WriteFile(filepath.Join(bin, "python"), nil, 0o600))
		case strings.Contains(call, "-m pip"):
			if h.wait != nil {
				select {
				case <-h.wait:
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			return "https://me:planted-secret@packages.example", h.pip
		}
		_, err := os.Stat(name)
		return "", err
	}
	engine := fstest.MapFS{"taskctl.py": {Data: []byte("x")}, "requirements.txt": {Data: []byte("x")}, "requirements-macos.txt": {Data: []byte("x")}}
	r.server.cfg.TaskEngine = func(out io.Writer) *tasks.Tasks {
		return &tasks.Tasks{DataDir: r.dir, ConfigDir: r.dir, Engine: engine, Run: run, Out: out, LookPath: func(name string) (string, error) {
			if h.version == "" || name != "python3" {
				return "", os.ErrNotExist
			}
			return python, nil
		}}
	}
	return h
}

type tasksAnswer struct {
	Supported, Installed, Usable, MCP bool
	Python, Problem                   string
	Job                               *installJobView
}

func (r *rig) tasksAnswer(method, path string, want int) (a tasksAnswer) {
	r.t.Helper()
	status, raw := r.call(method, path, "")
	if status != want {
		r.t.Fatalf("%s %s: %d %s", method, path, status, raw)
	}
	r.check(json.Unmarshal([]byte(raw), &a))
	return a
}

func (r *rig) tasksDone() tasksAnswer {
	r.t.Helper()
	for range 500 {
		if a := r.tasksAnswer("GET", "/api/setup/tasks", 200); a.Job != nil && !a.Job.Running {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("the job does not end")
	return tasksAnswer{}
}

func TestTheTicketEngineIsInstalledOnAClick(t *testing.T) {
	r := newRig(t)
	r.taskHost()
	if a := r.tasksAnswer("GET", "/api/setup/tasks", 200); !a.Supported || a.Installed || a.Usable || a.Python != "3.13" || a.Problem != "" || a.Job != nil {
		t.Fatalf("%+v", a)
	}
	if _, err := os.Stat(tasks.Dir(r.dir)); !os.IsNotExist(err) {
		t.Fatal("a look installed something")
	}
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	if a := r.tasksDone(); a.Job.Error != "" || !a.Usable || !a.MCP {
		t.Errorf("%+v %+v", a, a.Job)
	}
}

func TestAMissingPythonIsSaidPlainly(t *testing.T) {
	r := newRig(t)
	h := r.taskHost()
	for version, words := range map[string]string{"": "none was found", "3 9": "is Python 3.9"} {
		h.version = version
		a := r.tasksAnswer("GET", "/api/setup/tasks", 200)
		if a.Usable || !strings.HasPrefix(a.Problem, "Python 3.11 or later is needed") || !strings.Contains(a.Problem, words) {
			t.Errorf("%q: %+v", version, a)
		}
		r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
		if a := r.tasksDone(); a.Installed || !strings.Contains(a.Job.Error, words) {
			t.Errorf("%q: %+v", version, a.Job)
		}
	}
}

func TestWithoutItsPackagesTheBoardStillWorksAndNoOutputIsShown(t *testing.T) {
	r := newRig(t)
	r.taskHost().pip = errors.New("exit status 1")
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	a := r.tasksDone()
	if !a.Usable || a.MCP || !strings.Contains(a.Job.Error, "packages of the MCP server were not installed") {
		t.Errorf("%+v %+v", a, a.Job)
	}
	if strings.Contains(a.Job.Error, "planted") || strings.Contains(strings.Join(a.Job.Steps, ""), "planted") {
		t.Errorf("%+v", a.Job)
	}
}

func TestAnInstallOfTheTicketEngineAndARestartKeepApart(t *testing.T) {
	r := newRig(t)
	h := r.taskHost()
	h.wait = make(chan struct{})
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	if status, body := r.call("POST", "/api/setup/tasks/install", ""); status != 409 || !strings.Contains(body, "tasks_busy") {
		t.Errorf("twice: %d %s", status, body)
	}
	raw, err := os.ReadFile(r.configPath())
	r.check(err)
	writeFile(t, r.configPath(), string(raw)+"group_by: [folder]\n")
	if status, body := r.call("POST", "/api/config/apply", ""); status != 409 || !strings.Contains(body, "tasks_busy") || r.service.restarted != 0 {
		t.Errorf("%d %s", status, body)
	}
	updates := &fakeUpdates{}
	r.server.cfg.Updates = updates
	if status, body := r.call("POST", "/api/update", `{"version":"1.1.0"}`); status != 409 || !strings.Contains(body, "tasks_busy") || len(updates.started) != 0 {
		t.Errorf("an update during an install: %d %s", status, body)
	}
	close(h.wait)
	r.tasksDone()
	updates.job = &update.Job{Running: true}
	if status, body := r.call("POST", "/api/setup/tasks/install", ""); status != 409 || !strings.Contains(body, "update_busy") {
		t.Errorf("an install during an update: %d %s", status, body)
	}
	updates.job = nil
	if status, body := r.call("POST", "/api/config/apply", `{"revision":"another"}`); status != 409 || !strings.Contains(body, "config_changed") || r.service.restarted != 0 {
		t.Errorf("a file that nobody approved: %d %s", status, body)
	}
	if status, body := r.call("POST", "/api/config/apply", ""); status != 202 {
		t.Errorf("%d %s", status, body)
	}
	if status, body := r.call("POST", "/api/setup/tasks/install", ""); status != 409 || !strings.Contains(body, "restarting") {
		t.Errorf("during a restart: %d %s", status, body)
	}
	// A restart that failed late does not refuse for ever.
	r.server.updateMu.Lock()
	r.server.restartAsked = time.Now().Add(-restartWait)
	r.server.updateMu.Unlock()
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	r.tasksDone()
}

func TestTheSetupNamesWhatJiraNeeds(t *testing.T) {
	r := newRig(t)
	_, raw := r.call("GET", "/api/setup", "")
	for _, path := range jiraSetup {
		if !strings.Contains(raw, `"path":"`+path+`"`) {
			t.Errorf("without %s: %s", path, raw)
		}
	}
	if a := r.tasksAnswer("GET", "/api/setup/tasks", 200); a.Supported {
		t.Errorf("%+v", a)
	}
	if status, _ := r.call("POST", "/api/setup/tasks/install", ""); status != 404 {
		t.Error(status)
	}
}

func TestSessionBayTasksCanOnlyBeChosenOnceItIsInstalled(t *testing.T) {
	r := newRig(t)
	h := r.taskHost()
	raw, err := os.ReadFile(r.configPath())
	r.check(err)
	work := filepath.Join(r.dir, "shop")
	r.check(os.MkdirAll(work, 0o700))
	with := strings.NewReplacer("experimental: {jira: true}", "experimental: {jira: true, tasks: true}",
		"projects:\n", "projects:\n  shop: {folder: "+work+", tasks: {mode: builtin}}\n").Replace(string(raw))
	validate := func() string {
		t.Helper()
		text, err := json.Marshal(map[string]string{"text": with})
		r.check(err)
		status, body := r.call("POST", "/api/config/validate", string(text))
		if status != 200 {
			t.Fatalf("%d %s", status, body)
		}
		return body
	}
	if body := validate(); !strings.Contains(body, `"valid":false`) || !strings.Contains(body, `"projects.shop.tasks.mode"`) || !strings.Contains(body, "is not installed") {
		t.Errorf("before the install: %s", body)
	}
	h.version = "3 9"
	if body := validate(); !strings.Contains(body, `"valid":false`) || !strings.Contains(body, "is Python 3.9") {
		t.Errorf("with an old Python: %s", body)
	}
	// Written by hand, it is not applied from a page either.
	writeFile(t, r.configPath(), with)
	if status, body := r.call("POST", "/api/config/apply", ""); status != 409 || !strings.Contains(body, "projects.shop.tasks.mode") || r.service.restarted != 0 {
		t.Errorf("%d %s", status, body)
	}
	writeFile(t, r.configPath(), string(raw))

	h.version = "3 13"
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	r.tasksDone()
	if body := validate(); !strings.Contains(body, `"valid":true`) {
		t.Errorf("after the install: %s", body)
	}
	board := filepath.Join(tasks.Dir(r.dir), "boards", "shop.db")
	r.check(os.MkdirAll(filepath.Dir(board), 0o700))
	writeFile(t, board, "tickets")
	writeFile(t, r.configPath(), with)
	if status, body := r.call("POST", "/api/setup/tasks/uninstall", ""); status != 409 || !strings.Contains(body, "tasks_in_use") || !strings.Contains(body, "shop") {
		t.Errorf("while a project uses it: %d %s", status, body)
	}
	writeFile(t, r.configPath(), string(raw))
	r.tasksAnswer("POST", "/api/setup/tasks/uninstall", 202)
	if a := r.tasksDone(); a.Installed || a.Job.Action != "uninstall" || a.Job.Error != "" {
		t.Errorf("%+v %+v", a, a.Job)
	}
	if kept, err := os.ReadFile(board); err != nil || string(kept) != "tickets" {
		t.Errorf("the board: %q %v", kept, err)
	}
}

func TestNothingIsSavedOrReservedWhileARestartOrARemovalGoesOn(t *testing.T) {
	r := newRig(t)
	r.taskHost()
	raw, err := os.ReadFile(r.configPath())
	r.check(err)
	r.tasksAnswer("POST", "/api/setup/tasks/install", 202)
	r.tasksDone()
	work := filepath.Join(r.dir, "shop")
	r.check(os.MkdirAll(work, 0o700))
	with := strings.NewReplacer("experimental: {jira: true}", "experimental: {jira: true, tasks: true}",
		"projects:\n", "projects:\n  shop: {folder: "+work+", tasks: {mode: builtin}}\n").Replace(string(raw))
	save := func(text string) (int, string) {
		t.Helper()
		file, err := config.ReadFile(r.configPath())
		r.check(err)
		body, err := json.Marshal(map[string]string{"text": text, "revision": file.Revision})
		r.check(err)
		return r.call("PUT", "/api/config", string(body))
	}
	// A removal under way: its files may still be there, and nothing may choose them any more.
	job := &r.server.tasksJob
	job.mu.Lock()
	job.action, job.running = engineUninstall, true
	job.mu.Unlock()
	if status, body := save(with); status != 422 || !strings.Contains(body, "is being removed") {
		t.Errorf("during a removal: %d %s", status, body)
	}
	job.end(nil)
	if status, body := save(with); status != 200 {
		t.Errorf("after it: %d %s", status, body)
	}

	if status, body := r.call("POST", "/api/config/apply", ""); status != 202 {
		t.Fatalf("%d %s", status, body)
	}
	if status, body := save(string(raw)); status != 409 || !strings.Contains(body, "restarting") {
		t.Errorf("a save during a restart: %d %s", status, body)
	}
	if status, body := r.call("POST", "/api/config/apply", ""); status != 409 || !strings.Contains(body, "restarting") {
		t.Errorf("a second restart: %d %s", status, body)
	}
	if !r.server.restartPending() {
		t.Error("the second one took the reservation of the first back")
	}
}
