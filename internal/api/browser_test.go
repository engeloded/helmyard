package api

import (
	"net/http"
	"testing"
)

func TestBrowserRequiresDesktopLoginAndOwnOrigin(t *testing.T) {
	r := newRig(t)
	page := browser(r.login(), func(req *http.Request) { req.Header.Set("Origin", r.page) })
	for _, tc := range []struct {
		path   string
		adjust func(*http.Request)
		want   int
	}{
		{"/api/browser/stream", func(*http.Request) {}, 403},
		{"/api/browser/inspect", func(*http.Request) {}, 403},
		{"/api/browser/stream", func(req *http.Request) { page(req); req.Header.Set("User-Agent", "iPhone Mobile") }, 403},
		{"/api/browser/stream", func(req *http.Request) { page(req); req.Header.Del("Origin") }, 403},
		{"/api/browser/stream", page, 400},
		{"/api/browser/inspect", page, 403},
	} {
		got, _ := r.call("GET", tc.path, "", tc.adjust)
		if got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.path, got, tc.want)
		}
	}
}
