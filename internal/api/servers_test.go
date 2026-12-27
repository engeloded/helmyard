package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestServersAreForWhoIsLoggedIn(t *testing.T) {
	const list = `"servers":[{"name":"Desk","url":"https://desk.example"}]`
	r := newRigWith(t, func(c string) string { return c + "servers: [{name: Desk, url: https://desk.example}]\n" })
	if _, raw := r.call("GET", "/api/healthz", ""); !strings.Contains(raw, list) {
		t.Errorf("logged in: %s", raw)
	}
	if _, raw := r.call("GET", "/api/healthz", "", noToken); strings.Contains(raw, "desk") {
		t.Errorf("not logged in: %s", raw)
	}
	if _, raw := newRig(t).call("GET", "/api/healthz", ""); strings.Contains(raw, `"servers"`) {
		t.Errorf("without any: %s", raw)
	}
}

// A link on another Helmyard opens the app. The browser leaves the strict cookie out of that one
// request and says that another site asks; the page then asks for itself, with the cookie.
func TestArrivingByALinkOfAnotherServer(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	for _, site := range []string{"cross-site", "same-site"} { // the latter: another port or name of this host
		arrive := func(q *http.Request) {
			noToken(q)
			q.Host = strings.TrimPrefix(r.page, "http://")
			q.Header.Set("Sec-Fetch-Site", site)
			q.Header.Set("Sec-Fetch-Mode", "navigate")
			q.Header.Set("Sec-Fetch-Dest", "document")
		}
		if status, raw := r.call("GET", "/", "", arrive); status != 200 || raw != "a page" {
			t.Errorf("%s: the page: %d %s", site, status, raw)
		}
		// The link opens a page and nothing else, even if a browser sent the cookie along.
		for _, path := range []string{"/api/agents", "/vscode/"} {
			sent := func(q *http.Request) { arrive(q); q.Header.Set("Cookie", cookie.Name+"="+cookie.Value) }
			if status, _ := r.call("GET", path, "", sent); status != 401 {
				t.Errorf("%s: %s: %d", site, path, status)
			}
		}
	}
	own := with("Sec-Fetch-Site", "same-origin")
	if status, _ := r.call("GET", "/api/login", "", browser(cookie, own)); status != 204 {
		t.Errorf("the page of who is logged in: %d", status)
	}
	if status, _ := r.call("GET", "/api/login", "", noToken, own); status != 401 {
		t.Errorf("the page of who is not: %d", status)
	}
}
