package api

import (
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/github"
	"github.com/engeloded/sessionbay/internal/notifier"
)

type fakePulls struct {
	state         github.State
	installed     bool
	opened, tried int
}

func (f *fakePulls) State() github.State { s := f.state; s.Installed = f.installed; return s }
func (f *fakePulls) Installed() bool     { return f.installed }
func (f *fakePulls) Open()               { f.opened++ }
func (f *fakePulls) Retry()              { f.tried++ }
func (f *fakePulls) Turn(on bool)        { f.state.On = on }

func TestPullRoutes(t *testing.T) {
	r := newRig(t)
	pulls := &fakePulls{installed: true}
	r.server.cfg.Pulls = pulls
	want := func(method, path, body string, status int, answer string) {
		t.Helper()
		got, said := r.call(method, path, body)
		if got != status || !strings.Contains(said, answer) {
			t.Errorf("%s %s %s: %d %s", method, path, body, got, said)
		}
	}
	want("GET", "/api/pulls", "", 200, `{"status":"off","stale":false,"refreshing":false,"truncated":false,"partial":false,"items":[]}`)
	want("GET", "/api/healthz", "", 200, `"github":"off"`)
	for _, body := range []string{"", `{}`, `{"on":"yes"}`, `{"on":true,"more":1}`} {
		want("PUT", "/api/pulls/connection", body, 400, "")
	}
	want("PUT", "/api/pulls/connection", `{"on":true}`, 200, `"status":"on"`)
	if chosen, err := r.store.Preferences(github.Preference); err != nil || chosen[github.Preference] != "on" || !pulls.state.On {
		t.Errorf("%v %v", chosen, err)
	}
	pulls.state.Items = []github.Pull{
		{ID: "PR_1", Role: github.RoleMine, Group: github.GroupFailed, Title: "Add a cart"},
		{ID: "PR_2", Role: github.RoleMine, Group: github.GroupReady},
		{ID: "PR_3", Role: github.RoleMine, Group: github.GroupRunning},
		{ID: "PR_4", Role: github.RoleMine, Group: github.GroupWaiting},
		{ID: "PR_5", Role: github.RoleReview},
	}
	pulls.state.FetchedAt = r.server.now()
	pulls.state.ChangedAt = time.Now()
	want("GET", "/api/pulls", "", 200, `"title":"Add a cart"`)
	want("POST", "/api/pulls/refresh", "", 202, `"stale":false`)
	want("GET", "/api/healthz", "", 200, `"github":"on"`)
	if pulls.opened != 2 || pulls.tried != 1 {
		t.Errorf("opened %d, tried %d", pulls.opened, pulls.tried)
	}
	if err := r.server.Refresh(0); err != nil {
		t.Fatal(err)
	}
	want("GET", "/api/sessions/derived", "", 200, `"pulls":{"failed":1,"ready":1,"running":1,"waiting":1,"review":1,"updated_at":`)
	pulls.state.FetchedAt = r.server.now().Add(-time.Hour)
	want("GET", "/api/pulls", "", 200, `"stale":true`)
	want("PUT", "/api/pulls/connection", `{"on":false}`, 200, `"status":"off"`)
	if err := r.server.Refresh(0); err != nil {
		t.Fatal(err)
	}
	if _, body := r.call("GET", "/api/sessions/derived", ""); strings.Contains(body, `"pulls"`) {
		t.Errorf("counts while off: %s", body)
	}
	pulls.installed = false
	want("GET", "/api/pulls", "", 200, `"status":"missing"`)
	if _, body := r.call("GET", "/api/healthz", ""); strings.Contains(body, `"github"`) {
		t.Errorf("healthz without gh: %s", body)
	}
}

func TestPullRoutesWithoutThem(t *testing.T) {
	r := newRig(t)
	if status, body := r.call("GET", "/api/pulls", ""); status != 200 || !strings.Contains(body, `"status":"missing"`) {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := r.call("POST", "/api/pulls/refresh", ""); status != 202 {
		t.Errorf("%d", status)
	}
	if status, _ := r.call("PUT", "/api/pulls/connection", `{"on":true}`); status != 400 {
		t.Errorf("%d", status)
	}
}

// A pull request's bell is of no session: it is no activity of one on Home, and no other SessionBay
// hears of it.
func TestPullBellsStayHere(t *testing.T) {
	r := newRig(t)
	r.check(r.bell.Send(t.Context(), notifier.Event{Key: "pr|1", Title: "Checks failed: acme/shop #12", Asks: notifier.PullFailed, Page: "/pulls?pr=PR_1"}))
	if _, body := r.call("GET", "/api/home", ""); strings.Contains(body, "acme") || !strings.Contains(body, `"activity":[]`) {
		t.Errorf("home: %s", body)
	}
	if _, body := r.call("GET", "/api/notifications", ""); !strings.Contains(body, `"page":"/pulls?pr=PR_1"`) || !strings.Contains(body, `"edge":"pull"`) {
		t.Errorf("bells: %s", body)
	}
	registration, _ := r.connectPeer()
	if _, body := r.call("GET", "/api/notifications", "", asPeer(registration.Secret)); strings.Contains(body, "acme") {
		t.Errorf("a peer hears of it: %s", body)
	}
}
