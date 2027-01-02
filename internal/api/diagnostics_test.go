package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/jira/jiratest"
)

var diagnosticRoutes = []string{"GET /api/diagnostics", "POST /api/diagnostics/jira", "GET /api/sessions/a/transcript", "GET /api/sessions/a/screen"}

func TestDiagnosticsAreForTheCommandLineOnly(t *testing.T) {
	r := newRig(t)
	r.add("a")
	cookie := r.login()
	for _, route := range diagnosticRoutes {
		method, path, _ := strings.Cut(route, " ")
		if status, body := r.call(method, path, "", browser(cookie, with("Origin", r.page))); status != 403 {
			t.Errorf("%s from a browser: %d %s", route, status, body)
		}
		if status, body := r.call(method, path, ""); status != 200 {
			t.Errorf("%s: %d %s", route, status, body)
		}
	}
}

func TestDiagnosticsNameWhatTheDaemonHasAndNoValue(t *testing.T) {
	t.Setenv("AWS_PROFILE", "planted-value")
	r := newRig(t)
	r.server.cfg.Programs = func(name string) (string, error) { return "", errors.New("no program " + name) }
	status, body := r.call("GET", "/api/diagnostics", "")
	if status != 200 || !strings.Contains(body, `"AWS_PROFILE"`) || !strings.Contains(body, `"program_error":"wrapper was not found in the PATH`) {
		t.Errorf("%d %s", status, body)
	}
	for _, secret := range []string{"planted-value", "planted-secret"} {
		if strings.Contains(body, secret) {
			t.Errorf("a value is in the answer: %s", body)
		}
	}
}

func TestTranscriptOfASessionWithoutOne(t *testing.T) {
	r := newRig(t)
	r.add("a")
	if status, body := r.call("GET", "/api/sessions/a/transcript", ""); status != 200 || body != `{"found":false,"answered":false}` {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := r.call("GET", "/api/sessions/nobody/transcript", ""); status != 404 {
		t.Errorf("an unknown session: %d", status)
	}
}

func TestTheScreenIsShownWithoutKeys(t *testing.T) {
	t.Setenv("SOME_API_KEY", "horse-battery-staple")
	r := newRig(t)
	r.add("a")
	r.sup.screen = "Trust this folder?\nplanted-secret-0123456789\nends in 456789\nhorse-battery-staple"
	status, body := r.call("GET", "/api/sessions/a/screen", "")
	if status != 200 || !strings.Contains(body, "Trust this folder?") {
		t.Errorf("%d %s", status, body)
	}
	for _, part := range []string{"planted", "456789", "horse", "staple"} {
		if strings.Contains(body, part) {
			t.Errorf("%q is in %s", part, body)
		}
	}
	// Without the keys nobody knows what to take out.
	t.Setenv("HY_TEST_KEY", "")
	if status, body := r.call("GET", "/api/sessions/a/screen", ""); status == 200 || strings.Contains(body, "Trust") {
		t.Errorf("%d %s", status, body)
	}
}

// A login that Jira refused is not sent again by the diagnosis, unless it is asked for.
func TestTheDiagnosisKeepsARefusedLogin(t *testing.T) {
	fake := jiratest.New(func(wrong string) { t.Error(wrong) })
	t.Cleanup(fake.Close)
	fake.Accept("another")
	r := newRig(t)
	t.Setenv("HY_TEST_KEY", jiratest.Token)
	for name, p := range r.server.cfg.Config.Projects {
		if p.Tasks.Mode == config.TasksJira {
			p.Tasks.Site, p.Tasks.Email = fake.URL, jiratest.Email
			r.server.cfg.Config.Projects[name] = p
		}
	}
	r.server.cfg.JiraTransport, r.server.cfg.JiraRefusals = fake.Transport(), jira.NewRefusals()
	for range 2 {
		if status, body := r.call("POST", "/api/diagnostics/jira", ""); status != 200 || !strings.Contains(body, "refused the login") {
			t.Fatalf("%d %s", status, body)
		}
	}
	if n := fake.Requests(); n != 1 {
		t.Errorf("sent %d times", n)
	}
	if _, body := r.call("POST", "/api/diagnostics/jira?fresh=true", ""); fake.Requests() != 2 {
		t.Errorf("not asked anew: %d %s", fake.Requests(), body)
	}
}
