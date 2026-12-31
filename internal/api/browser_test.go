package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"testing"
)

func TestBrowserRequiresDesktopLoginAndOwnOrigin(t *testing.T) {
	r := newRig(t)
	page := browser(r.login(), func(req *http.Request) { req.Header.Set("Origin", r.page) })
	for _, tc := range []struct {
		method string
		path   string
		adjust func(*http.Request)
		want   int
	}{
		{"GET", "/api/browser/stream", func(*http.Request) {}, 403},
		{"GET", "/api/browser/inspect", func(*http.Request) {}, 403},
		{"GET", "/api/browser/runtime", func(*http.Request) {}, 403},
		{"POST", "/api/browser/pane/close", func(*http.Request) {}, 403},
		{"POST", "/api/browser/pane/close", func(req *http.Request) { req.Header.Del(tokenHeader) }, 401},
		{"POST", "/api/browser/pane/close", func(req *http.Request) { page(req); req.Header.Del("Origin") }, 401},
		{"POST", "/api/browser/pane/close", page, 400},
		{"GET", "/api/browser/devtools/devtools_app.html", func(*http.Request) {}, 403},
		{"POST", "/api/browser/runtime/install", func(req *http.Request) { req.Header.Set("Origin", r.page) }, 403},
		{"POST", "/api/browser/runtime/remove", func(req *http.Request) { page(req); req.Header.Set("Origin", "https://unrelated.invalid") }, 403},
		{"GET", "/api/browser/stream", func(req *http.Request) { page(req); req.Header.Set("User-Agent", "iPhone Mobile") }, 403},
		{"GET", "/api/browser/stream", func(req *http.Request) { page(req); req.Header.Del("Origin") }, 403},
		{"GET", "/api/browser/stream", page, 400},
		{"GET", "/api/browser/inspect", page, 403},
	} {
		got, _ := r.call(tc.method, tc.path, "", tc.adjust)
		if got != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestBrowserRuntimeGraphicsWithoutRunningChromium(t *testing.T) {
	r := newRig(t)
	page := browser(r.login())
	for _, userAgent := range []string{"Desktop", "iPhone Mobile"} {
		t.Run(userAgent, func(t *testing.T) {
			status, body := r.call(http.MethodGet, "/api/browser/runtime", "", page, func(req *http.Request) {
				req.Header.Set("User-Agent", userAgent)
			})
			var got struct {
				Graphics string
				HostOS   string
			}
			if status != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil ||
				got.Graphics != "unknown" || got.HostOS != runtime.GOOS {
				t.Fatalf("unexpected Browser runtime response: %d %s", status, body)
			}
		})
	}
}
