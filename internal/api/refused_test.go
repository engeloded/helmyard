package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/editor"
)

func TestAPageAtAnAddressThatIsNotAllowed(t *testing.T) {
	r := newRig(t)
	const word = `{"error":"this host or origin is not allowed"}`
	ask := func(method, path, host, origin string) *httptest.ResponseRecorder {
		q := httptest.NewRequest(method, "/", nil)
		q.URL.Path, q.Host = path, host // as it is, not cleaned
		if origin != "" {
			q.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(w, q)
		return w
	}
	const evil = "evil.example:7171"
	for _, c := range []struct {
		method, path, host, origin string
		page                       bool
	}{
		{"GET", "/", evil, "", true}, {"HEAD", "/", evil, "", true}, {"GET", "/login", evil, "", true}, {"GET", "/sessions/x", evil, "", true},
		{"GET", "/apix", evil, "", true}, {"GET", "/api/../login", evil, "", true}, {"GET", "/", "127.0.0.1:7171", "https://evil.example", true},
		{"GET", "/api", evil, "", false}, {"GET", "/api/healthz", evil, "", false}, {"HEAD", "/api/healthz", evil, "", false},
		{"GET", "//api/x", evil, "", false}, {"GET", "/x/../api", evil, "", false}, {"GET", "/x/../api/healthz", evil, "", false},
		{"GET", "/api/healthz", "127.0.0.1:7171", "https://evil.example", false},
		{"GET", editor.BasePath, evil, "", false}, {"GET", editor.BasePath + "/x", evil, "", false}, {"GET", "/x/.." + editor.BasePath, evil, "", false},
		{"POST", "/", evil, "", false}, {"PUT", "/login", evil, "", false}, {"OPTIONS", "/", evil, "", false}, {"POST", "/api/login", evil, "", false},
	} {
		w := ask(c.method, c.path, c.host, c.origin)
		body, h := w.Body.String(), w.Header()
		name := c.method + " " + c.path + " at " + c.host
		if w.Code != http.StatusForbidden || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: %d %v", name, w.Code, h)
		}
		if !c.page {
			if strings.TrimSpace(body) != word || h.Get("Content-Type") != "application/json" {
				t.Errorf("%s: %v %s", name, h, body)
			}
			continue
		}
		if body != refusedPage || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("Cache-Control") != "no-store" ||
			!strings.HasPrefix(h.Get("Content-Security-Policy"), "default-src 'none'; ") {
			t.Errorf("%s: %v %s", name, h, body)
		}
	}
	for _, private := range []string{r.server.cfg.BrowserHost, r.server.cfg.Port, r.server.cfg.Version, "evil", "<script", "127.0.0.1", "localhost"} {
		if private != "" && strings.Contains(refusedPage, private) {
			t.Errorf("the page tells %q", private)
		}
	}
	// Where a browser may be, nothing changed.
	if w := ask("GET", "/", "127.0.0.1:7171", ""); w.Code == http.StatusForbidden {
		t.Error(w.Code, w.Body)
	}
	// Over a connection a HEAD has no body.
	request, err := http.NewRequest("HEAD", r.http.URL+"/", nil)
	r.check(err)
	request.Host = evil
	response, err := http.DefaultClient.Do(request)
	r.check(err)
	r.check(response.Body.Close())
	if response.StatusCode != http.StatusForbidden || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
		t.Errorf("%d %v", response.StatusCode, response.Header)
	}
}
