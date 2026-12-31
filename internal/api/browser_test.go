package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	nativebrowser "github.com/engeloded/helmyard/internal/browser"
)

func TestBrowserNavigationCanSupersedeWhileInputIsWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	input := make(chan nativebrowser.Command)
	navigation := make(chan nativebrowser.Command)
	inputFinished := make(chan struct{})
	send := startBrowserCommands(ctx, func(commandCtx context.Context, _ nativebrowser.CommandGuard, cmd nativebrowser.Command) {
		if cmd.Kind == "mouse" || cmd.Kind == "key" {
			select {
			case input <- cmd:
			case <-commandCtx.Done():
				return
			}
			select {
			case <-inputFinished:
			case <-commandCtx.Done():
			}
			return
		}
		select {
		case navigation <- cmd:
		case <-commandCtx.Done():
			return
		}
		<-commandCtx.Done()
	})
	var guard nativebrowser.CommandGuard
	offer := func(cmd nativebrowser.Command) {
		t.Helper()
		if !send(guard, cmd) {
			t.Fatalf("command was not accepted: %+v", cmd)
		}
	}
	offer(nativebrowser.Command{Kind: "mouse", Type: "mousePressed"})
	if got := nextBrowserCommand(t, ctx, input); got.Type != "mousePressed" {
		t.Fatalf("first input = %+v", got)
	}
	// A trackpad can produce more wheel input than Chromium can answer while
	// its renderer is busy. Navigation must still reach the socket reader.
	const wheels = 128
	const step = 96
	for range wheels {
		offer(nativebrowser.Command{Kind: "mouse", Type: "mouseWheel", X: 100, Y: 100, DeltaY: step})
	}
	offer(nativebrowser.Command{Kind: "key", Type: "keyUp"})
	offer(nativebrowser.Command{Kind: "navigate", URL: "https://first.example/"})
	if got := nextBrowserCommand(t, ctx, navigation); got.URL != "https://first.example/" {
		t.Fatalf("first navigation = %+v", got)
	}
	offer(nativebrowser.Command{Kind: "navigate", URL: "https://second.example/"})
	if got := nextBrowserCommand(t, ctx, navigation); got.URL != "https://second.example/" {
		t.Fatalf("second navigation = %+v", got)
	}
	close(inputFinished)
	var delta float64
	for {
		got := nextBrowserCommand(t, ctx, input)
		if got.Type == "keyUp" {
			break
		}
		if got.Type != "mouseWheel" || got.DeltaY <= 0 || got.DeltaY > 8192 {
			t.Fatalf("remaining input = %+v", got)
		}
		delta += got.DeltaY
	}
	if delta != wheels*step {
		t.Fatalf("wheel delta before key release = %g, want %d", delta, wheels*step)
	}
}

func nextBrowserCommand(t *testing.T, ctx context.Context, started <-chan nativebrowser.Command) nativebrowser.Command {
	t.Helper()
	select {
	case cmd := <-started:
		return cmd
	case <-ctx.Done():
		t.Fatal("browser command did not start")
		return nativebrowser.Command{}
	}
}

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
			}
			if status != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil ||
				got.Graphics != "unknown" {
				t.Fatalf("unexpected Browser runtime response: %d %s", status, body)
			}
		})
	}
}
