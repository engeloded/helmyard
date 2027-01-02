package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/jira/jiratest"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// tasks adds a tasks section to the rig's configuration.
func (r *rig) tasks(yaml string) {
	r.t.Helper()
	path := filepath.Join(r.dir, "config.yaml")
	raw, err := os.ReadFile(path)
	r.check(err)
	r.check(os.WriteFile(path, append(raw, yaml...), 0o600))
	r.opts.Config, err = config.Load(path, r.dir)
	r.check(err)
}

func (r *rig) get(d *Daemon, path string) (int, string) {
	r.t.Helper()
	token, err := appdir.ReadToken(r.opts.DataDir)
	r.check(err)
	req, err := http.NewRequest("GET", "http://"+d.Addr()+path, nil)
	r.check(err)
	req.Header.Set("X-SessionBay-Token", token)
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	r.check(err)
	return res.StatusCode, string(body)
}

func TestTicketsAreLoadedAndNotStoredInTheLedger(t *testing.T) {
	logged := &bytes.Buffer{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	fake := jiratest.New(func(what string) { t.Error(what) })
	t.Cleanup(fake.Close)
	fake.Put(jiratest.Ticket{Key: "AB-1", Title: "marker-title", Type: "Task"})
	fake.Mine("AB-1")
	r.check(os.WriteFile(filepath.Join(r.dir, "jira-token"), []byte(jiratest.Token+"\n"), 0o600))
	r.tasks("experimental: {jira: true}\nprojects: {shop: {folder: " + filepath.Join(r.dir, "work") + ", tasks: {mode: jira, site: \"" + fake.URL + "\", email: " + jiratest.Email + ", token: {file: " +
		filepath.Join(r.dir, "jira-token") + "}}}}\nactions:\n  chat: {}\n")
	r.opts.JiraTransport = fake.Transport()
	r.check(os.MkdirAll(r.opts.DataDir, 0o700))
	left := filepath.Join(r.opts.DataDir, ".jira-cache-123")
	r.check(os.WriteFile(left, []byte("{}"), 0o600))
	d, stop := r.serve()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("the temporary file is still there", err)
	}
	r.waitFor("the tickets", func() bool {
		_, raw := r.get(d, "/api/tasks/tickets?project=shop&board=mine")
		return strings.Contains(raw, "marker-title")
	})
	status, prompt := r.get(d, "/api/actions")
	if status != 200 {
		t.Fatal(status, prompt)
	}
	spec, err := r.opts.Config.Resolve(context.Background(), "wrapped")
	r.check(err)
	// The default prompt is only the key.
	row, err := d.Supervisor().Launch(context.Background(), supervisor.LaunchRequest{Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "AB-1", TicketKey: "AB-1"})
	r.check(err)
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	r.waitFor("the ticket's title on its group", func() bool {
		_, raw := r.get(d, "/api/sessions/derived")
		return strings.Contains(raw, `"title":"marker-title"`) && strings.Contains(raw, row.ID)
	})
	stop()
	ledger, err := filepath.Glob(filepath.Join(r.opts.DataDir, "ledger.db*"))
	r.check(err)
	for _, file := range ledger {
		raw, err := os.ReadFile(file)
		r.check(err)
		if bytes.Contains(raw, []byte("marker-title")) || bytes.Contains(raw, []byte(jiratest.Token)) {
			t.Error("in", file)
		}
	}
	if strings.Contains(logged.String(), "marker-title") || strings.Contains(logged.String(), jiratest.Token) {
		t.Error(logged)
	}
	if _, err := os.Stat(filepath.Join(r.opts.DataDir, jiraCacheFile("shop"))); err != nil {
		t.Error(err)
	}
}

func TestOffLeavesNoTrace(t *testing.T) {
	r := newRig(t)
	fake := jiratest.New(func(what string) { t.Error(what) })
	t.Cleanup(fake.Close)
	ran := filepath.Join(r.dir, "secret-ran")
	r.tasks("projects: {shop: {folder: " + filepath.Join(r.dir, "work") + ", tasks: {mode: off, site: \"" + fake.URL + "\", email: " + jiratest.Email + ", token: {command: [touch, " + ran + "]}}}}\n")
	r.opts.JiraTransport = fake.Transport()
	r.check(os.MkdirAll(r.opts.DataDir, 0o700))
	cache := filepath.Join(r.opts.DataDir, "jira-cache.json")
	r.check(os.WriteFile(cache, []byte("{}"), 0o600))
	left := filepath.Join(r.opts.DataDir, ".jira-cache-123")
	r.check(os.WriteFile(left, []byte("{}"), 0o600))
	d, stop := r.serve()
	for _, path := range []string{"/api/tasks", "/api/tasks/tickets", "/api/actions"} {
		if status, raw := r.get(d, path); status != 404 {
			t.Error(path, status, raw)
		}
	}
	stop()
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Error("the cache is still there", err)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Error("the temporary file is still there", err)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Error("the secret's command ran")
	}
	if n := fake.Requests(); n != 0 {
		t.Error(n, "requests")
	}
}

// Without the experimental feature, mode jira reads nothing and asks nobody.
func TestJiraIsOffWithoutTheExperimentalFeature(t *testing.T) {
	r := newRig(t)
	fake := jiratest.New(func(what string) { t.Error(what) })
	t.Cleanup(fake.Close)
	ran := filepath.Join(r.dir, "ran")
	r.tasks("projects: {shop: {folder: " + filepath.Join(r.dir, "work") + ", tasks: {mode: jira, site: \"" + fake.URL + "\", email: " + jiratest.Email + ", token: {command: [touch, " + ran + "]}}}}\nactions:\n  chat: {}\n")
	r.opts.JiraTransport = fake.Transport()
	cfg := r.opts.Config
	if cfg.Projects["shop"].Tasks.Mode != config.TasksOff || cfg.Actions != nil || len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], "experimental.jira") {
		t.Fatalf("%q %v %q", cfg.Projects["shop"].Tasks.Mode, cfg.Actions, cfg.Warnings)
	}
	d, stop := r.serve()
	defer stop()
	for _, path := range []string{"/api/tasks", "/api/tasks/tickets", "/api/actions"} {
		if status, body := r.get(d, path); status != 404 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if _, body := r.get(d, "/api/healthz"); !strings.Contains(body, `"tasks":"off"`) || strings.Contains(body, `"jira"`) {
		t.Errorf("healthz %s", body)
	}
	_, body := r.get(d, "/api/config")
	var file struct{ Fields []config.Field }
	r.check(json.Unmarshal([]byte(body), &file))
	if len(file.Fields) == 0 || slices.ContainsFunc(file.Fields, func(f config.Field) bool {
		return strings.Contains(strings.ToLower(f.Path+f.Description), "jira") || strings.HasPrefix(f.Path, "actions")
	}) {
		t.Errorf("fields %s", body)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the token was read")
	}
}
