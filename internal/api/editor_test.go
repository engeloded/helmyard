package api

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/editor"
)

// fakeEditor listens as the editor's service does, and keeps what it was sent.
type fakeEditor struct {
	body atomic.Pointer[string] // what came last, cut off or not
	mu   sync.Mutex
	seen []string // each request as it came
	stop func()
	open chan struct{} // of each WebSocket that ended
}

func (r *rig) installEditor(socket string) {
	r.t.Helper()
	path := filepath.Join(editor.Dir(r.dir), "installed.json")
	r.check(os.MkdirAll(filepath.Dir(path), 0o700))
	writeFile(r.t, path, fmt.Sprintf(`{"version":"1.2.3","socket":%q}`, socket))
}

func (r *rig) fakeEditor() *fakeEditor {
	r.t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	r.check(err)
	r.t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "editor.sock")
	l, err := net.Listen("unix", socket)
	r.check(err)
	f := &fakeEditor{open: make(chan struct{}, 9)}
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var raw bytes.Buffer
		_ = q.Header.Write(&raw)
		f.mu.Lock()
		f.seen = append(f.seen, q.Method+" "+q.URL.String()+" "+q.Host+"\n"+raw.String())
		f.mu.Unlock()
		if websocket.IsWebSocketUpgrade(q) {
			conn, err := up.Upgrade(w, q, nil)
			if err != nil {
				return
			}
			defer func() { _ = conn.Close(); f.open <- struct{}{} }()
			for {
				kind, message, err := conn.ReadMessage()
				if err != nil {
					return
				}
				_ = conn.WriteMessage(kind, append([]byte("echo "), message...))
			}
		}
		w.Header().Set("Referrer-Policy", "unsafe-url")
		w.Header().Set("X-Content-Type-Options", "other")
		w.Header().Set("Content-Security-Policy", "the editor's")
		w.Header().Add("Set-Cookie", "sessionbay-7171=stolen; Path=/")
		w.Header().Add("Set-Cookie", "vscode-x=1; Path=/")
		if strings.HasSuffix(q.URL.Path, "/slow") {
			w.(http.Flusher).Flush()
			<-q.Context().Done()
			f.open <- struct{}{}
			return
		}
		body, _ := io.ReadAll(q.Body)
		text := string(body)
		f.body.Store(&text)
		_, _ = io.WriteString(w, "editor "+text)
	})}
	go func() { _ = server.Serve(l) }()
	f.stop = func() { _ = server.Close() }
	r.t.Cleanup(f.stop)
	r.installEditor(socket)
	return f
}

func (f *fakeEditor) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.seen...)
}

func upgrades(q *http.Request) {
	for name, value := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
		q.Header.Set(name, value)
	}
}

func TestEditorIsOnlyForLoggedInBrowsers(t *testing.T) {
	r := newRig(t)
	f := r.fakeEditor()
	cookie := r.login()
	own := with("Origin", r.page)
	port := strings.TrimPrefix(r.http.URL, "http://127.0.0.1:")
	at := func(host string) func(*http.Request) { return func(q *http.Request) { q.Host = host } }
	for name, c := range map[string]struct {
		route  string
		change func(*http.Request)
		want   int
	}{
		"page":                    {"GET /vscode/", browser(cookie), 200},
		"without the slash":       {"GET /vscode", browser(cookie), 200},
		"head":                    {"HEAD /vscode/", browser(cookie), 200},
		"in a frame of the app":   {"GET /vscode/?folder=/tmp", browser(cookie, with("Sec-Fetch-Site", "same-origin")), 200},
		"at an allowed origin":    {"GET /vscode/", browser(cookie, at("tunnel.example")), 200},
		"write":                   {"POST /vscode/a", browser(cookie, own), 200},
		"write, allowed origin":   {"POST /vscode/a", browser(cookie, at("tunnel.example"), with("Origin", "https://tunnel.example")), 200},
		"other method":            {"PUT /vscode/a", browser(cookie, own), 200},
		"escaped":                 {"GET /%76scode%2Fa", browser(cookie), 200},
		"no login":                {"GET /vscode/", noToken, 401},
		"no login, a file":        {"GET /vscode/static/a.js", noToken, 401},
		"no login, escaped":       {"GET /%76scode/", noToken, 401},
		"no login, escaped slash": {"GET /vscode%2Fa", noToken, 401},
		"no login, write":         {"POST /vscode/", func(q *http.Request) { noToken(q); own(q) }, 401},
		"no login, options":       {"OPTIONS /vscode/", noToken, 401},
		"token only":              {"GET /vscode/", func(*http.Request) {}, 401},
		"token at the page's":     {"GET /vscode/", at(testHost + ":" + port), 401},
		"token, WebSocket":        {"GET /vscode/", func(q *http.Request) { upgrades(q); own(q) }, 401},
		"localhost":               {"GET /vscode/", browser(cookie, at("localhost:"+port)), 401},
		"127.0.0.1":               {"GET /vscode/", browser(cookie, at("127.0.0.1:"+port)), 401},
		"foreign host":            {"GET /vscode/", browser(cookie, at("evil.example")), 403},
		"claimed host":            {"GET /vscode/", browser(cookie, at("evil.example"), with("X-Forwarded-Host", testHost)), 403},
		"from another site":       {"GET /vscode/", browser(cookie, with("Sec-Fetch-Site", "cross-site")), 401},
		"from another port":       {"GET /vscode/", browser(cookie, with("Sec-Fetch-Site", "same-site")), 401},
		"write without origin":    {"POST /vscode/a", browser(cookie), 401},
		"write, other port":       {"POST /vscode/a", browser(cookie, with("Origin", "http://"+testHost+":1")), 401},
		"write, foreign page":     {"POST /vscode/a", browser(cookie, with("Origin", "https://evil.example")), 403},
		"opaque origin":           {"GET /vscode/", browser(cookie, with("Origin", "null")), 403},
		"WebSocket, no origin":    {"GET /vscode/", browser(cookie, upgrades), 401},
		"WebSocket, other port":   {"GET /vscode/", browser(cookie, upgrades, with("Origin", "http://"+testHost+":1")), 401},
		"unclean":                 {"GET //vscode", browser(cookie), 404},
		"unclean, slash":          {"GET //vscode/", browser(cookie), 404},
		"unclean, dots":           {"GET /x/../vscode/", browser(cookie), 404},
		"unclean, escaped dots":   {"GET /x/%2e%2e/vscode/", browser(cookie), 404},
		"unclean, escaped slash":  {"GET /x%2F..%2Fvscode%2Fa", browser(cookie), 404},
		"unclean inside":          {"GET /vscode//a", browser(cookie), 404},
		"unclean, no login":       {"GET //vscode/", noToken, 404},
		"out of the editor":       {"GET /vscode/../api/agents", noToken, 401},
	} {
		before := len(f.requests())
		method, path, _ := strings.Cut(c.route, " ")
		status, raw := r.call(method, path, "", c.change)
		if status != c.want {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		if got := len(f.requests()) - before; (got == 1) != (c.want == 200) {
			t.Errorf("%s: the editor got %d requests", name, got)
		}
		if status == 401 && method == "GET" && strings.Contains(path, "vscode") && !strings.Contains(path, "api") &&
			!strings.Contains(raw, `href="/login" target="_top"`) {
			t.Errorf("%s: %s", name, raw)
		}
	}
	// A page beside the editor is still a page.
	for _, path := range []string{"/vscodes", "/x/vscode", "/editor"} {
		if status, raw := r.call("GET", path, "", noToken); status != 200 || raw != "a page" {
			t.Errorf("%s: %d %s", path, status, raw)
		}
	}
}

func TestEditorNeverSeesTheLogin(t *testing.T) {
	r := newRig(t)
	f := r.fakeEditor()
	cookie := r.login()
	secrets := func(q *http.Request) {
		q.Header.Set(tokenHeader, testToken)
		q.Header.Set("Cookie", "a=1; "+cookie.Name+"="+cookie.Value+"; b=2")
		for _, name := range []string{"X-Original-Host", "X-Forwarded-Host", "X-Forwarded-Port", "X-Forwarded-Prefix", "X-Forwarded-For",
			"X-Forwarded-Proto", "Forwarded"} {
			q.Header.Set(name, "evil")
		}
	}
	req, err := http.NewRequest("POST", r.http.URL+"/vscode/a%2Fb?folder=/tmp", strings.NewReader("body"))
	r.check(err)
	browser(cookie, with("Origin", r.page), secrets)(req)
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	body, err := io.ReadAll(res.Body)
	r.check(err)
	_ = res.Body.Close()
	if res.StatusCode != 200 || string(body) != "editor body" {
		t.Fatalf("%s %s", res.Status, body)
	}
	host := strings.TrimPrefix(r.page, "http://")
	if got := f.requests()[0]; !strings.HasPrefix(got, "POST /vscode/a%2Fb?folder=/tmp "+host+"\n") || !strings.Contains(got, "Cookie: a=1; b=2\r\n") {
		t.Errorf("the editor got %s", got)
	}
	h := res.Header
	if fmt.Sprint(h["Referrer-Policy"], h["X-Content-Type-Options"], h["Set-Cookie"], h["Content-Security-Policy"]) !=
		"[no-referrer] [nosniff] [vscode-x=1; Path=/] [the editor's]" {
		t.Errorf("%v", h)
	}

	header := http.Header{"Host": {host}, "Origin": {r.page}, "Cookie": {cookie.Name + "=" + cookie.Value}, tokenHeader: {testToken}}
	dialer := websocket.Dialer{Subprotocols: []string{"x", tokenProtocol + testToken}}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(r.http.URL, "http")+"/vscode/ws", header)
	r.check(err)
	defer conn.Close()
	r.check(conn.WriteMessage(websocket.TextMessage, []byte("hi")))
	if _, message, err := conn.ReadMessage(); err != nil || string(message) != "echo hi" {
		t.Fatalf("%q %v", message, err)
	}
	for _, got := range f.requests() {
		for _, secret := range []string{cookie.Value, cookie.Name, testToken, "evil"} {
			if strings.Contains(got, secret) {
				t.Errorf("the editor got %q in %s", secret, got)
			}
		}
	}
}

func TestLogoutCutsTheEditorOff(t *testing.T) {
	r := newRig(t)
	f := r.fakeEditor()
	cookie := r.login()
	gone := func(what string) {
		t.Helper()
		select {
		case <-f.open:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the editor's side stayed open", what)
		}
	}
	socket := r.dialBrowser(cookie, "/vscode/ws", "x")
	req, err := http.NewRequest("GET", r.http.URL+"/vscode/slow", nil)
	r.check(err)
	browser(cookie)(req)
	slow, err := http.DefaultClient.Do(req)
	r.check(err)
	defer slow.Body.Close()
	if status, _ := r.call("DELETE", "/api/login", "", browser(cookie, with("Origin", r.page))); status != 204 {
		t.Fatal(status)
	}
	ended(t, socket)
	if _, err := io.ReadAll(slow.Body); err == nil {
		t.Error("a cut answer looks complete")
	}
	gone("one")
	gone("two")
	if status, _ := r.call("GET", "/vscode/", "", browser(cookie)); status != 401 {
		t.Errorf("after the logout: %d", status)
	}

	socket = r.dialBrowser(r.login(), "/vscode/ws", "x")
	eventually(t, "one client", func() bool { return r.server.gate.held() == 1 })
	r.server.Stop()
	ended(t, socket)
	gone("the daemon's stop")
	r.server.Wait()
}

func TestEditorThatIsNotThere(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	health := func(want string) {
		t.Helper()
		if _, raw := r.call("GET", "/api/healthz", ""); !strings.Contains(raw, `"editor":`+want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	health(`{"installed":false,"running":false}`)
	if status, raw := r.call("GET", "/vscode/", "", browser(cookie)); status != 404 || !strings.Contains(raw, "editor install") {
		t.Errorf("%d %s", status, raw)
	}
	if status, _ := r.call("GET", "/vscode/", "", noToken); status != 401 {
		t.Errorf("without a login: %d", status)
	}

	// Installed while the daemon runs.
	f := r.fakeEditor()
	health(`{"installed":true,"running":true}`)
	if status, _ := r.call("GET", "/vscode/", "", browser(cookie)); status != 200 {
		t.Error(status)
	}
	f.stop()
	health(`{"installed":true,"running":false}`)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	status, raw := r.call("GET", "/vscode/secret-folder", "", browser(cookie))
	if status != 502 || !strings.Contains(raw, editorHint) {
		t.Errorf("%d %s", status, raw)
	}
	if got := logged.String(); !strings.Contains(got, "editor: GET: ") || strings.Contains(got, "secret-folder") || strings.Contains(got, testHost) {
		t.Errorf("the log says %q", got)
	}
}
