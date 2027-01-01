//go:build browsernative

package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

func nativePanes(t *testing.T, data string) {
	m := New(data)
	t.Cleanup(m.Close)
	var expandedHits, deniedHits atomic.Int32
	restricted := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/expanded":
			expandedHits.Add(1)
		case "/blocked":
			deniedHits.Add(1)
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = fmt.Fprint(w, "<title>Restricted</title>")
	}))
	defer restricted.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `<title>%s</title><style>body{margin:0} a,input{display:block;height:36px;width:180px}</style>
			<a href="/popup" target="fixture-popup">Open popup</a><input>
			</body>`, r.URL.Path)
	}))
	defer site.Close()

	const login = "fixture-login"
	aID, bID := randomSecret(), randomSecret()
	attach := func(id string) *View {
		t.Helper()
		v, err := m.Attach(t.Context(), login, id, Denied{})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a, b := attach(aID), attach(bID)
	if _, err := m.Attach(t.Context(), "other-login", aID, Denied{}); err == nil {
		t.Fatal("another login attached to the first pane")
	}
	open := func(v *View, address string, add bool) {
		t.Helper()
		v.Send(t.Context(), Command{Kind: "navigate", URL: address})
		_, _, prompt, _ := v.Snapshot()
		if prompt == nil || add && !prompt.CanAdd {
			t.Fatalf("expected an independent approval for %s", address)
		}
		v.Send(t.Context(), Command{Kind: "navigate", URL: address, Approve: true, Add: add})
	}
	open(a, site.URL+"/one", false)
	open(b, site.URL+"/two", false)
	waitPane(t, a, "/one", false)
	waitPane(t, b, "/two", false)
	if a.p.child != b.p.child || a.p.root == b.p.root {
		t.Fatal("compatible panes must have distinct pages in the same Chromium process")
	}

	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		a.Send(t.Context(), Command{Kind: "mouse", Type: kind, X: 25, Y: 50, Button: "left", ClickCount: 1})
	}
	a.Send(t.Context(), Command{Kind: "text", Text: "first pane"})
	inspectPane(t, m, a, "document.querySelector('input').value", "first pane")
	inspectPane(t, m, b, "document.querySelector('input').value", "")
	root := a.p.root
	_ = a.Close()
	a = attach(aID)
	if a.p.root != root {
		t.Fatal("reconnect replaced the Chromium page")
	}
	inspectPane(t, m, a, "document.querySelector('input').value", "first pane")

	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		a.Send(t.Context(), Command{Kind: "mouse", Type: kind, X: 25, Y: 10, Button: "left", ClickCount: 1})
	}
	waitPane(t, a, "/popup", true)
	waitPane(t, b, "/two", false)
	inspectPane(t, m, a, "document.title", "/popup")
	a.Send(t.Context(), Command{Kind: "return"})
	waitPane(t, a, "/one", false)

	old := b.p.child
	open(a, restricted.URL, true)
	waitPane(t, a, "/one", false)
	if a.p.child == old || b.p.child != old {
		t.Fatal("scope switching did not isolate the process")
	}
	inspectPane(t, m, a, "fetch("+fmt.Sprintf("%q", restricted.URL+"/expanded")+").then(r=>String(r.ok),()=> 'denied')", "true")
	inspectPane(t, m, b, "fetch("+fmt.Sprintf("%q", restricted.URL+"/blocked")+").then(r=>String(r.ok),()=> 'denied')", "denied")
	if expandedHits.Load() != 1 || deniedHits.Load() != 0 {
		t.Fatalf("unexpected restricted requests: expanded=%d denied=%d", expandedHits.Load(), deniedHits.Load())
	}
	if err := m.ClosePane(login, aID); err != nil {
		t.Fatal(err)
	}
	inspectPane(t, m, b, "document.title", "/two")
	waitPane(t, b, "/two", false)
	select {
	case <-a.Done():
	default:
		t.Fatal("explicit pane close left its stream open")
	}
}

func waitPane(t *testing.T, view *View, title string, popup bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		state, _, _, _ := view.Snapshot()
		if state.Control && state.Title == title && state.Secondary == popup {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("pane did not render %s (popup=%v): %+v", title, popup, state)
		case <-view.Updates():
		}
	}
}

func inspectPane(t *testing.T, m *Manager, v *View, expression, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	i, err := m.Inspect(ctx, v.ID, v.Login)
	if err != nil {
		t.Fatal(err)
	}
	defer m.ReleaseInspector(i)
	if _, err := i.Send(ctx, []byte(`{"id":1,"method":"Runtime.enable"}`)); err != nil {
		t.Fatal(err)
	}
	for ready := false; !ready; {
		select {
		case event := <-i.Events():
			ready = strings.Contains(string(event), `"method":"Runtime.executionContextCreated"`)
		case <-ctx.Done():
			t.Fatal("DevTools did not bind the page's execution context")
		}
	}
	message := fmt.Sprintf(`{"id":2,"method":"Runtime.evaluate","params":{"expression":%q,"returnByValue":true,"awaitPromise":true}}`, expression)
	reply, err := m.InspectorInput(ctx, v.ID, v.Login, i, []byte(message))
	if err != nil || !strings.Contains(string(reply), fmt.Sprintf(`"value":%q`, want)) {
		t.Fatalf("inspect %s: %s (%v), want %q", expression, reply, err, want)
	}
}

func stageNativePair(t *testing.T, data string, pair browserruntime.Pair) {
	t.Helper()
	root := filepath.Join(data, "browser", "runtime")
	name := "release-" + pair.Version + "-fixture"
	release := filepath.Join(root, name)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Dir(pair.Executable)
	target := release
	if runtime.GOOS == "darwin" {
		source = filepath.Clean(filepath.Join(source, "../.."))
		if err := os.Mkdir(release, 0700); err != nil {
			t.Fatal(err)
		}
		target = filepath.Join(release, "Chromium.app")
	}
	if out, err := exec.CommandContext(t.Context(), "cp", "-R", source, target).CombinedOutput(); err != nil {
		t.Fatalf("stage native runtime: %v: %s", err, out)
	}
	bundle, err := os.ReadFile(filepath.Join(pair.Dir, "devtools.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(release, "devtools.tar.gz"), bundle, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(name, filepath.Join(root, "active")); err != nil {
		t.Fatal(err)
	}
}
