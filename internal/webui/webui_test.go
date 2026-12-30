package webui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, files fs.FS, method, path string) (*http.Response, string) {
	t.Helper()
	w := httptest.NewRecorder()
	handler(files).ServeHTTP(w, httptest.NewRequest(method, path, nil))
	res := w.Result()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(raw)
}

func TestServes(t *testing.T) {
	files := fstest.MapFS{}
	for name, content := range map[string]string{"index.html": "<p>the app", "sw.js": "worker", "manifest.webmanifest": "{}",
		"assets/app-1.js": "script", "assets/font-1.woff2": "font", "icon.png": "icon", ".gitkeep": ""} {
		files[name] = &fstest.MapFile{Data: []byte(content)}
	}
	const forever = "public, max-age=31536000, immutable"
	for _, c := range []struct {
		method, path string
		status       int
		body         string
		cache, kind  string
	}{
		{"GET", "/", 200, "<p>the app", "no-cache", "text/html"},
		{"GET", "/index.html", 200, "<p>the app", "no-cache", "text/html"},
		{"GET", "/login", 200, "<p>the app", "no-cache", "text/html"},
		{"GET", "/browser", 200, "<p>the app", "no-cache", "text/html"},
		{"GET", "/sessions/some.id", 200, "<p>the app", "no-cache", "text/html"},
		{"HEAD", "/", 200, "", "no-cache", "text/html"},
		{"GET", "/sw.js", 200, "worker", "no-cache", "text/javascript"},
		{"GET", "/manifest.webmanifest", 200, "{}", "no-cache", "application/manifest+json"},
		{"GET", "/icon.png", 200, "icon", "no-cache", "image/png"},
		{"GET", "/assets/app-1.js", 200, "script", forever, "text/javascript"},
		{"GET", "/assets/font-1.woff2", 200, "font", forever, "font/woff2"},
		{"GET", "/assets/app-2.js", 404, "", "no-cache", ""},
		{"GET", "/assets", 404, "", "no-cache", ""},
		{"GET", "/assets/", 404, "", "no-cache", ""},
		{"GET", "/vscode", 404, "", "no-cache", ""},
		{"GET", "/vscode/x", 404, "", "no-cache", ""},
		{"GET", "/a/../assets/app-1.js", 200, "script", forever, ""},
		{"GET", "/%2e%2e/%2e%2e/etc/passwd", 200, "<p>the app", "no-cache", "text/html"},
		{"POST", "/", 405, "", "no-cache", ""},
	} {
		res, body := get(t, files, c.method, c.path)
		if res.StatusCode != c.status || c.status == 200 && body != c.body || res.Header.Get("Cache-Control") != c.cache ||
			!strings.HasPrefix(res.Header.Get("Content-Type"), c.kind) {
			t.Errorf("%s %s: %d %q %v", c.method, c.path, res.StatusCode, body, res.Header)
		}
		for name, want := range map[string]string{
			"Content-Security-Policy": "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; " +
				"object-src 'none'; base-uri 'none'; frame-src 'self' http: https:; frame-ancestors 'self'",
			"Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff",
		} {
			if got := res.Header.Get(name); got != want {
				t.Errorf("%s: %s: %q", c.path, name, got)
			}
		}
	}
}

// A clone without Node still builds, and its pages say what is missing.
func TestWithoutABuild(t *testing.T) {
	for _, path := range []string{"/", "/login"} {
		res, body := get(t, fstest.MapFS{".gitkeep": {}}, "GET", path)
		if res.StatusCode != 503 || !strings.Contains(body, "make build") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
			t.Errorf("%s: %d %q", path, res.StatusCode, body)
		}
	}
	if _, err := fs.Stat(embedded, "dist"); err != nil {
		t.Error(err)
	}
	if Handler() == nil {
		t.Error("nothing to serve")
	}
}
