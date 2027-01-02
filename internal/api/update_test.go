package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/update"
)

type fakeUpdates struct {
	started []string
	fails   error
	job     *update.Job
}

func (f *fakeUpdates) Status() update.Status {
	return update.Status{Current: "1.0.0", Check: true, Offer: &update.Offer{Version: "1.1.0", Notes: "https://notes.example"}, Job: f.job}
}
func (f *fakeUpdates) Look(context.Context) error { return errors.New("offline") }
func (f *fakeUpdates) Start(_ context.Context, version string) error {
	if f.fails == nil {
		f.started = append(f.started, version)
	}
	return f.fails
}

func TestAnUpdateNeedsALoginAndTheAppsOwnPage(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	own := with("Origin", r.page)
	const body = `{"version":"1.1.0"}`
	// A build from the source has none.
	if status, raw := r.call("GET", "/api/healthz", ""); status != 200 || strings.Contains(raw, `"update"`) {
		t.Errorf("%d %s", status, raw)
	}
	for _, path := range []string{"/api/update", "/api/update/check"} {
		if status, _ := r.call("POST", path, body); status != 404 {
			t.Errorf("%s of a build from the source: %d", path, status)
		}
	}

	fake := &fakeUpdates{}
	r.server.cfg.Updates = fake
	for name, c := range map[string]struct {
		change func(*http.Request)
		want   int
	}{
		"no credential":   {func(q *http.Request) { q.Header.Del(tokenHeader) }, 401},
		"no origin":       {browser(cookie), 401},
		"another port":    {browser(cookie, with("Origin", "http://"+testHost+":1")), 401},
		"another site":    {browser(cookie, with("Origin", "https://evil.example")), 403},
		"a foreign frame": {browser(cookie, own, with("Sec-Fetch-Site", "cross-site")), 401},
	} {
		if status, raw := r.call("POST", "/api/update", body, c.change); status != c.want || len(fake.started) != 0 {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	// The caller names no place to take it from.
	if status, _ := r.call("POST", "/api/update", `{"version":"1.1.0","url":"https://evil.example"}`, browser(cookie, own)); status != 400 {
		t.Errorf("an unknown field: %d", status)
	}
	if status, raw := r.call("POST", "/api/update", body, browser(cookie, own)); status != 202 || len(fake.started) != 1 || fake.started[0] != "1.1.0" {
		t.Errorf("%d %s %q", status, raw, fake.started)
	}
	if status, raw := r.call("GET", "/api/healthz", ""); status != 200 || !strings.Contains(raw, `"offer":{"version":"1.1.0","notes":"https://notes.example"}`) {
		t.Errorf("%d %s", status, raw)
	}
	if status, _ := r.call("POST", "/api/update/check", ""); status != 200 {
		t.Errorf("check: %d", status)
	}
	for err, reason := range map[error]string{update.ErrBusy: "update_busy", update.ErrNotOffered: "update_changed", update.ErrByHand: "update_by_hand"} {
		fake.fails = err
		if status, raw := r.call("POST", "/api/update", body); status != 409 || !strings.Contains(raw, reason) {
			t.Errorf("%v: %d %s", err, status, raw)
		}
	}
}
