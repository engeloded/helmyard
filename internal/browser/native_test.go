//go:build browsernative

package browser

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	browserruntime "github.com/engeloded/helmyard/internal/browser/runtime"
)

func TestNativeChromium(t *testing.T) {
	data := t.TempDir()
	pair := nativePair(t, data)
	t.Logf("Chromium %s %s, DevTools %s", pair.Version, pair.Revision, frontendRevision)
	t.Run("popup and service worker", func(t *testing.T) { nativePages(t, pair) })
	t.Run("local development reload", func(t *testing.T) { nativeReload(t, pair) })
	t.Run("independent panes", func(t *testing.T) { nativePanes(t, data) })
	t.Run("strict TLS", func(t *testing.T) { nativeTLS(t, pair) })
	t.Run("slow hostname redirect", func(t *testing.T) { nativeHostnameRedirect(t, pair) })
	if runtime.GOOS == "linux" {
		t.Run("Chromium sandbox", func(t *testing.T) {
			child := nativeChild(t, pair, scope{})
			mustNavigate(t, child, child.root.Session, "chrome://sandbox")
			waitValue(t, child, child.root.Session, `String(document.body.innerText.includes('You are adequately sandboxed'))`, "true")
		})
	}
	// GPU hosts can require hardware compositing. CI can use Chromium's software fallback.
	if os.Getenv("HELMYARD_NATIVE_REQUIRE_GPU") == "1" {
		t.Run("hardware compositor", func(t *testing.T) { nativeHardwareCompositor(t, pair) })
	}
	if address := os.Getenv("HELMYARD_NATIVE_PUBLIC_URL"); address != "" {
		t.Run("public HTTPS", func(t *testing.T) {
			child := nativeChild(t, pair, scope{})
			mustNavigate(t, child, child.root.Session, address)
			waitValue(t, child, child.root.Session, "document.title", "Example Domain")
		})
	}
}

func nativeHardwareCompositor(t *testing.T, pair browserruntime.Pair) {
	t.Helper()
	child := nativeChild(t, pair, scope{})
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	var info struct {
		GPU struct {
			FeatureStatus map[string]string
			AuxAttributes struct{ GLRenderer string }
		}
	}
	if err := child.pipe.call(ctx, "", "SystemInfo.getInfo", nil, &info); err != nil {
		t.Fatal(err)
	}
	status, renderer := info.GPU.FeatureStatus["gpu_compositing"], info.GPU.AuxAttributes.GLRenderer
	if status != "enabled" || renderer == "" {
		t.Fatalf("expected GPU compositing, got status %q with renderer %q", status, renderer)
	}
	normalizedRenderer := strings.ToLower(renderer)
	for _, software := range []string{"swiftshader", "llvmpipe", "softpipe", "lavapipe", "software"} {
		if strings.Contains(normalizedRenderer, software) {
			t.Fatalf("GPU compositing uses software renderer %q", renderer)
		}
	}
	t.Logf("GPU compositing enabled with renderer %q", renderer)
}

func nativePair(t *testing.T, data string) browserruntime.Pair {
	t.Helper()
	executable := os.Getenv("HELMYARD_NATIVE_TEST_CHROMIUM")
	if executable == "" {
		if err := InstallRuntime(t.Context(), data); err != nil {
			t.Fatal(err)
		}
		pair, err := browserruntime.New(data).Active()
		if err != nil {
			t.Fatal(err)
		}
		return pair
	}
	pair := browserruntime.Pair{Dir: t.TempDir(), Executable: executable, Version: "159.0.8154.112", Revision: "@320e043c27115e490236803d38a3bac84239eff5"}
	if err := stageFrontend(pair); err != nil {
		t.Fatal(err)
	}
	if err := probeRuntime(t.Context(), pair); err != nil {
		t.Fatal(err)
	}
	stageNativePair(t, data, pair)
	return pair
}

func authorizeFixture(t *testing.T, address string) scope {
	t.Helper()
	ep, err := parseAddress(address)
	if err != nil {
		t.Fatal(err)
	}
	return scope{approved: map[endpoint][]netip.Addr{ep: {netip.AddrFrom4([4]byte{127, 0, 0, 1})}}}
}

func nativeChild(t *testing.T, pair browserruntime.Pair, policy scope) *chromium {
	t.Helper()
	scratch, err := newChromiumScratch()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratch) })
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	child, err := launchChromium(ctx, pair, filepath.Join(t.TempDir(), "profile"), scratch, policy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(child.close)
	return child
}

func nativeHostnameRedirect(t *testing.T, pair browserruntime.Pair) {
	var destination string
	site := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/landing" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5500 * time.Millisecond):
			}
			http.Redirect(w, r, destination, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Redirect destination</title>")
	}))
	_, port, err := net.SplitHostPort(site.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	start := "http://" + net.JoinHostPort("browser-fixture.test", port)
	destination = "http://" + net.JoinHostPort("www.browser-fixture.test", port) + "/landing"
	site.Start()
	defer site.Close()
	policy := authorizeFixture(t, start)
	for endpoint, ips := range authorizeFixture(t, destination).approved {
		policy.approved[endpoint] = ips
	}
	child := nativeChild(t, pair, policy)
	page := &pane{child: child, root: child.root}
	if _, err := page.navigateLocked(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	waitValue(t, child, child.root.Session, "document.title", "Redirect destination")
}

func nativePages(t *testing.T, pair browserruntime.Pair) {
	var denied, automatic atomic.Int32
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		denied.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer blocked.Close()
	site := newNativeSite(t, blocked.URL, &automatic)
	defer site.Close()
	policy := authorizeFixture(t, site.URL)
	child := nativeChild(t, pair, policy)
	manager := New(t.TempDir())
	store := manager.newPane(randomSecret(), "fixture")
	store.child, store.root = child, child.root
	manager.panes[store.id] = store
	manager.processes[child] = &browserProcess{child: child, panes: map[*pane]struct{}{store: {}}}
	t.Cleanup(manager.Close)
	view := &View{ID: "native-fixture", p: store, wake: make(chan struct{}, 1), done: make(chan struct{})}
	store.views[view.ID], store.owner = view, view.ID
	go store.watch(child)
	root := child.root.Session
	mustNavigate(t, child, root, site.URL)
	waitValue(t, child, root, "document.title", "Worker and WebSocket ready")
	if automatic.Load() != 0 {
		t.Fatal("Chromium allowed the unactivated automatic popup")
	}
	if err := child.pipe.call(t.Context(), root, "Runtime.enable", nil, nil); err != nil {
		t.Fatal(err)
	}
	view.Send(t.Context(), Command{Kind: "mouse", Type: "mousePressed", X: 80, Y: 35, Button: "left", Buttons: 1, ClickCount: 1})
	view.Send(t.Context(), Command{Kind: "mouse", Type: "mouseReleased", X: 80, Y: 35, Button: "left", ClickCount: 1})
	if state, _, _, _ := view.Snapshot(); state.Error != "" {
		t.Fatalf("native sign-in click reported an error: %s", state.Error)
	}
	waitValue(t, child, root, "document.title", "Signed in with fixture identity")
	if automatic.Load() != 0 || denied.Load() != 0 {
		t.Fatalf("unexpected traffic: automatic=%d blocked=%d", automatic.Load(), denied.Load())
	}
	_ = nativeNavigate(t, child, root, blocked.URL)
	public := nativeChild(t, pair, scope{})
	_ = nativeNavigate(t, public, public.root.Session, blocked.URL)
	if denied.Load() != 0 {
		t.Fatalf("Browser forwarded %d requests to an unapproved loopback origin", denied.Load())
	}

}

func newNativeSite(t *testing.T, blocked string, automatic *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, `<button style="width:150px;height:70px" onclick="window.open('/signin','fixture-signin')">Sign in</button>
<script>
open('/automatic');
addEventListener('message',e=>{if(e.origin===location.origin && e.data==='fixture-finished')document.title='Signed in with fixture identity'});
navigator.serviceWorker.register('/worker.js').then(()=>navigator.serviceWorker.ready).then(async()=>{
  await new Promise(ok=>{if(navigator.serviceWorker.controller)ok();else navigator.serviceWorker.addEventListener('controllerchange',ok,{once:true})});
  if(await (await fetch('/worker-result')).text()!=='service worker response') return;
  new WebSocket('ws://'+location.host+'/hmr').onmessage=()=>document.title='Worker and WebSocket ready';
});
fetch(%q,{mode:'no-cors'}).catch(()=>{});
</script>`, blocked+"/direct")
	})
	mux.HandleFunc("/worker.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = fmt.Fprintf(w, `self.onactivate=e=>{e.waitUntil(self.clients.claim())};
self.onfetch=e=>{if(e.request.url.endsWith('/worker-result'))e.respondWith(new Response('service worker response'));
e.waitUntil(fetch(%q,{mode:'no-cors'}).catch(()=>{}));};`, blocked+"/worker")
	})
	mux.HandleFunc("/signin", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, `<title>Fixture sign-in</title><iframe src=%q></iframe>
<script>
fetch(%q,{mode:'no-cors'}).catch(()=>{}).finally(()=> {
opener.postMessage('fixture-finished',location.origin);
window.close();
});
</script>`, blocked+"/frame", blocked+"/popup")
	})
	mux.HandleFunc("/automatic", func(w http.ResponseWriter, _ *http.Request) {
		automatic.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/hmr", func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("fixture reload"))
	})
	return httptest.NewServer(mux)
}

func nativeReload(t *testing.T, pair browserruntime.Pair) {
	reload := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "no-store")
		select {
		case <-reload:
			_, _ = fmt.Fprint(w, `<title>Development page v2</title>`)
		default:
			_, _ = fmt.Fprint(w, `<script>
const hmr = new WebSocket('ws://'+location.host+'/hmr');
hmr.onopen = () => { document.title = 'Development page v1 connected'; };
hmr.onmessage = event => { if (event.data === 'full-reload') location.reload(); };
</script>`)
		}
	})
	mux.HandleFunc("/hmr", func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		select {
		case <-reload:
			_ = conn.WriteMessage(websocket.TextMessage, []byte("full-reload"))
		case <-t.Context().Done():
		}
	})
	site := httptest.NewServer(mux)
	defer site.Close()
	child := nativeChild(t, pair, authorizeFixture(t, site.URL))
	root := child.root.Session
	mustNavigate(t, child, root, site.URL)
	waitValue(t, child, root, "document.title", "Development page v1 connected")
	close(reload)
	waitValue(t, child, root, "document.title", "Development page v2")
}

func nativeTLS(t *testing.T, pair browserruntime.Pair) {
	tlsSite := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("test certificate must be refused"))
	}))
	defer tlsSite.Close()
	child := nativeChild(t, pair, authorizeFixture(t, tlsSite.URL))
	got := nativeNavigate(t, child, child.root.Session, tlsSite.URL)
	if got != "net::ERR_CERT_AUTHORITY_INVALID" {
		t.Fatalf("wanted certificate rejection, got %q", got)
	}
}

func nativeNavigate(t *testing.T, child *chromium, session, address string) string {
	t.Helper()
	var result struct{ ErrorText string }
	if err := child.pipe.call(t.Context(), session, "Page.navigate", map[string]string{"url": address}, &result); err != nil {
		t.Fatal(err)
	}
	return result.ErrorText
}

func mustNavigate(t *testing.T, child *chromium, session, address string) {
	t.Helper()
	if msg := nativeNavigate(t, child, session, address); msg != "" {
		t.Fatalf("navigate: %s", msg)
	}
}

func waitValue(t *testing.T, child *chromium, session, expression, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	for {
		var result struct{ Result struct{ Value string } }
		err := child.pipe.call(ctx, session, "Runtime.evaluate", map[string]string{"expression": expression}, &result)
		if err == nil && result.Result.Value == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("wanted %q, got %q (%v)", want, result.Result.Value, err)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
