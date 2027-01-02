package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func (r *rig) configPath() string { return filepath.Join(r.dir, "config.yaml") }

func (r *rig) json(method, path string, in any, want int) (out configBody, raw string) {
	r.t.Helper()
	body, err := json.Marshal(in)
	r.check(err)
	status, raw := r.call(method, path, string(body))
	if status != want {
		r.t.Fatalf("%s %s: %d %s", method, path, status, raw)
	}
	r.check(json.Unmarshal([]byte(raw), &out))
	return out, raw
}

func TestTheConfigurationIsReadSavedAndApplied(t *testing.T) {
	r := newRig(t)
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	first, raw := r.json("GET", "/api/config", nil, 200)
	if !first.Valid || first.Withheld != "" || !strings.Contains(first.Text, "/build {key}") || len(first.Fields) == 0 || first.Restart.Needed || !first.Restart.Available {
		t.Fatalf("%s", raw)
	}
	if strings.Contains(raw, "planted-secret") || first.Settings.Agents[0].APIKey.Env != "HY_TEST_KEY" || first.Settings.Agents[1].Command[0] != "codex" {
		t.Errorf("%s", raw)
	}

	text := "# a comment of mine\n" + first.Text + "shell: [zsh, -l]   # and one here\n"
	if check, _ := r.json("POST", "/api/config/validate", map[string]string{"text": text}, 200); !check.Valid || len(check.Changed) != 1 || check.Changed[0] != "shell" {
		t.Errorf("%+v", check)
	}
	if check, raw := r.json("POST", "/api/config/validate", map[string]string{"text": "\nnope: 1\n"}, 200); check.Valid || check.Settings != nil ||
		len(check.Problems) != 1 || check.Problems[0] != (configProblem{2, "nope", "unknown key"}) {
		t.Errorf("%s", raw)
	}
	bad, raw := r.json("PUT", "/api/config", map[string]string{"text": "nope: 1\n", "revision": first.Revision}, 422)
	if len(bad.Problems) != 1 || !strings.Contains(raw, `"invalid_config"`) {
		t.Errorf("%s", raw)
	}
	r.json("PUT", "/api/config", map[string]string{"text": text}, 400)
	if _, raw := r.json("PUT", "/api/config", map[string]string{"text": text, "revision": "other"}, 409); !strings.Contains(raw, `"config_changed"`) {
		t.Errorf("%s", raw)
	}
	if now, _ := os.ReadFile(r.configPath()); string(now) != first.Text {
		t.Fatal("a refused text was written")
	}

	saved, raw := r.json("PUT", "/api/config", map[string]string{"text": text, "revision": first.Revision}, 200)
	if saved.Text != text || !saved.Restart.Needed || saved.Backup == "" || saved.Settings.Shell[0] != "zsh" || saved.Revision == first.Revision {
		t.Errorf("%s", raw)
	}
	now, _ := os.ReadFile(r.configPath())
	old, _ := os.ReadFile(filepath.Join(r.dir, saved.Backup))
	if string(now) != text || string(old) != first.Text {
		t.Errorf("%q, backup %q", now, old)
	}
	if strings.Contains(logged.String(), "zsh") || !strings.Contains(logged.String(), "the command line saved") {
		t.Errorf("logged %q", logged.String())
	}

	r.service.absent = errors.New("the daemon does not run as a service")
	if _, raw := r.json("POST", "/api/config/apply", nil, 409); !strings.Contains(raw, `"no_service"`) || !strings.Contains(raw, "sessionbay serve") {
		t.Errorf("%s", raw)
	}
	r.service.absent = nil
	if _, raw := r.json("POST", "/api/config/apply", nil, 202); !strings.Contains(raw, `"restarting":true`) || r.service.restarted != 1 {
		t.Errorf("%s", raw)
	}
	// The service would not come up again with this.
	writeFile(t, r.configPath(), "nope: 1\n")
	if _, raw := r.json("POST", "/api/config/apply", nil, 409); !strings.Contains(raw, `"invalid_config"`) || r.service.restarted != 1 {
		t.Errorf("%s", raw)
	}
	writeFile(t, r.configPath(), first.Text)
	if _, raw := r.json("POST", "/api/config/apply", nil, 200); !strings.Contains(raw, `"restarting":false`) || r.service.restarted != 1 {
		t.Errorf("%s", raw)
	}
}

func TestASecretInTheFileIsNotShown(t *testing.T) {
	r := newRig(t)
	for _, text := range []string{
		"agents:\n  a:\n    harness: claude\n    api_key: planted-in-the-file\n",
		"agents:\n  a:\n    harness: claude\n    command: [x, planted-secret-0123456789]\n    api_key: {env: HY_TEST_KEY}\n",
	} {
		writeFile(t, r.configPath(), text)
		got, raw := r.json("GET", "/api/config", nil, 200)
		if got.Withheld == "" || got.Text != "" || got.Settings != nil || strings.Contains(raw, "planted") {
			t.Errorf("%s", raw)
		}
	}
}

// Who was not shown the file cannot know what a save would throw away.
func TestAWithheldFileIsNotReplaced(t *testing.T) {
	r := newRig(t)
	const held = "agents:\n  a:\n    harness: claude\n    api_key: planted-in-the-file\n"
	writeFile(t, r.configPath(), held)
	got, _ := r.json("GET", "/api/config", nil, 200)
	for _, text := range []string{"", "shell: [zsh]\n"} {
		if _, raw := r.json("PUT", "/api/config", map[string]string{"text": text, "revision": got.Revision}, 409); !strings.Contains(raw, `"config_withheld"`) || strings.Contains(raw, "planted") {
			t.Errorf("%s", raw)
		}
	}
	if now, _ := os.ReadFile(r.configPath()); string(now) != held {
		t.Errorf("written: %q", now)
	}
}

// No browser saves or applies a file that would shut out the page it does it from.
func TestTheOwnOriginStaysAllowed(t *testing.T) {
	r := newRig(t)
	first, _ := r.json("GET", "/api/config", nil, 200)
	without := strings.Replace(first.Text, `allowed_origins: ["https://Tunnel.example"]`, "", 1)
	from := func(origin string) func(*http.Request) {
		return func(q *http.Request) { q.Header.Set("Origin", origin) }
	}
	put := func(text, revision, origin string) (int, string) {
		body, err := json.Marshal(map[string]string{"text": text, "revision": revision})
		r.check(err)
		return r.call("PUT", "/api/config", string(body), from(origin))
	}
	if status, raw := put(without, first.Revision, "https://tunnel.example"); status != 409 || !strings.Contains(raw, `"origin_not_allowed"`) {
		t.Errorf("%d %s", status, raw)
	}
	if now, _ := os.ReadFile(r.configPath()); string(now) != first.Text {
		t.Fatal("a refused text was written")
	}
	writeFile(t, r.configPath(), without)
	if status, raw := r.call("POST", "/api/config/apply", "", from("https://tunnel.example")); status != 409 || !strings.Contains(raw, `"origin_not_allowed"`) || r.service.restarted != 0 {
		t.Errorf("%d %s", status, raw)
	}
	// This machine's own names are allowed whatever the file says.
	revision := func() string { got, _ := r.json("GET", "/api/config", nil, 200); return got.Revision }
	for i, origin := range []string{r.page, "http://localhost:1", "http://" + testHost + ":1", ""} {
		if status, raw := put(without+strings.Repeat("#", i+1)+"\n", revision(), origin); status != 200 {
			t.Errorf("%q: %d %s", origin, status, raw)
		}
	}
	if status, raw := r.call("POST", "/api/config/apply", "", from(r.page)); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
}

// A browser changes the configuration from the app's own page, and no other page can.
func TestTheConfigurationNeedsTheAppsOwnPage(t *testing.T) {
	r := newRig(t)
	first, _ := r.json("GET", "/api/config", nil, 200)
	body, err := json.Marshal(map[string]string{"text": first.Text + "shell: [zsh]\n", "revision": first.Revision})
	r.check(err)
	cookie := r.login()
	browser := func(origin string) func(*http.Request) {
		return func(q *http.Request) {
			q.Header.Del(tokenHeader)
			q.Host = strings.TrimPrefix(r.page, "http://")
			q.AddCookie(cookie)
			q.Header.Set("Origin", origin)
		}
	}
	for origin, want := range map[string]int{"http://" + testHost + ":1": 401, "https://evil.example": 403, "": 401} {
		if status, raw := r.call("PUT", "/api/config", string(body), browser(origin)); status != want {
			t.Errorf("%q: %d %s", origin, status, raw)
		}
	}
	if status, raw := r.call("PUT", "/api/config", string(body), browser(r.page)); status != 200 {
		t.Errorf("%d %s", status, raw)
	}
}

func TestLaunchAShell(t *testing.T) {
	r := newRig(t)
	r.golden("POST", "/api/sessions", `{"shell":true,"prompt":"x","cwd":"/w"}`, 400, `{"error":"a shell takes no agent, model, effort, permission_mode, prompt, action or temporary"}`)
	r.golden("POST", "/api/sessions", `{"shell":true,"temporary":true,"cwd":"/w"}`, 400, `{"error":"a shell takes no agent, model, effort, permission_mode, prompt, action or temporary"}`)
	if status, raw := r.call("POST", "/api/sessions", `{"shell":true,"cwd":"/w","label":"l","group":"g","recovery":"ask","ticket_key":"AB-1"}`); status != 201 || !strings.Contains(raw, `"harness":"shell"`) {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.sup.launches[0]; got.Agent.Harness != store.HarnessShell || len(got.Agent.Command) != 1 || got.PermissionMode != "" || got.Model != "" ||
		got.Label != "l" || got.GroupName != "g" || got.Recovery != store.RecoveryAsk || got.TicketKey != "AB-1" {
		t.Errorf("%+v", got)
	}

	shell := func(s *store.Session) {
		s.Agent, s.Harness, s.PermissionMode, s.ConversationID = "shell", store.HarnessShell, "", ""
	}
	r.add("a", shell)
	r.sup.exited["a"] = false
	r.golden("PATCH", "/api/sessions/a", `{"temporary":true}`, 400, `{"error":"a shell cannot be temporary"}`)
	for route := range r.server.chatRoutes() {
		method, path, _ := strings.Cut(strings.NewReplacer("{id}", "a", "{message}", "x", "{photo}", "x").Replace(route), " ")
		if status, raw := r.call(method, path, `{}`); status != 409 || !strings.Contains(raw, `"reason":"shell"`) {
			t.Errorf("%s: %d %s", route, status, raw)
		}
	}
	// What is started from a shell stands alone, or no reboot would bring it back.
	if status, raw := r.call("POST", "/api/sessions", `{"parent_id":"a","agent":"other"}`); status != 201 {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.sup.launches[1]; got.ParentSessionID != "" || got.Cwd != r.dir || got.PermissionMode != store.PermissionAsk {
		t.Errorf("%+v", got)
	}
	r.sup.exited["a"] = true
	if status, raw := r.call("GET", "/api/sessions/a", ""); status != 200 || !strings.Contains(raw, `"resumable":true`) {
		t.Errorf("%d %s", status, raw)
	}
}

// A key that a save wrote would have the page withhold the file from then on.
func TestAPastedKeyIsNotSaved(t *testing.T) {
	r := newRig(t)
	first, _ := r.json("GET", "/api/config", nil, 200)
	for _, text := range []string{
		first.Text + "# token: planted0123456789abcdef\n",
		"agents:\n  a:\n    harness: claude\n    api_key: planted-in-the-text\n",
	} {
		check, raw := r.json("POST", "/api/config/validate", map[string]string{"text": text}, 200)
		if check.Valid || check.Settings != nil || len(check.Problems) == 0 || !strings.Contains(raw, "key") || strings.Contains(raw, "planted0") || strings.Contains(raw, "planted-in") {
			t.Errorf("%s", raw)
		}
		if _, raw := r.json("PUT", "/api/config", map[string]string{"text": text, "revision": first.Revision}, 422); strings.Contains(raw, "planted0") || strings.Contains(raw, "planted-in") {
			t.Errorf("%s", raw)
		}
	}
	if now, _ := os.ReadFile(r.configPath()); string(now) != first.Text {
		t.Errorf("written: %q", now)
	}
}
