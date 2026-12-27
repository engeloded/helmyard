package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/helmyard/internal/authkeys"
	"github.com/engeloded/helmyard/internal/peer"
	"github.com/engeloded/helmyard/internal/servers"
	"github.com/engeloded/helmyard/internal/store"
)

const otherID = "ffffffffffffffffffffffffffffffff"

// fakeServers has one server, "abcdef", that answers as the test wants.
type fakeServers struct {
	there *httptest.Server
	err   error
	added []store.Server
}

func (f *fakeServers) Status() []servers.Status {
	return []servers.Status{{Key: "abcdef", Name: "Box", State: servers.Online}}
}
func (f *fakeServers) Add(one store.Server) error { f.added = append(f.added, one); return f.err }
func (f *fakeServers) Remove(context.Context, string) (bool, error) {
	return true, f.err
}
func (f *fakeServers) Reconnect(string) error { return f.err }
func (f *fakeServers) Open(key string, live bool) (http.RoundTripper, error) {
	if key != "abcdef" {
		return nil, servers.ErrUnknown
	}
	if live && errors.Is(f.err, servers.ErrVersion) {
		return f, nil
	}
	return f, f.err
}

func (f *fakeServers) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Host = strings.TrimPrefix(f.there.URL, "http://")
	return http.DefaultTransport.RoundTrip(r)
}

func newHubRig(t *testing.T, there http.HandlerFunc) (*rig, *fakeServers) {
	t.Helper()
	f := &fakeServers{there: httptest.NewServer(there)}
	t.Cleanup(f.there.Close)
	r := newRig(t)
	r.server.cfg.Servers = f
	r.server.handler.(*guard).api = r.server.routes()
	return r, f
}

func TestARequestIsPassedOn(t *testing.T) {
	r, f := newHubRig(t, func(w http.ResponseWriter, q *http.Request) {
		for name, values := range q.Header {
			if strings.Contains(strings.Join(values, ""), "secret") {
				t.Errorf("%s was passed on", name)
			}
		}
		if len(q.Cookies()) > 0 || q.Header.Get("Origin") != "" || q.Header.Get(tokenHeader) != "" {
			t.Errorf("a credential was passed on: %v", q.Header)
		}
		body, _ := io.ReadAll(q.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, q.Method+" "+q.URL.RequestURI()+" "+string(body))
	})
	cookie := r.login()
	status, body := r.call("POST", "/api/servers/abcdef/api/sessions/a%2Fb/chat/messages?x=1", `{"text":"hi"}`, browser(cookie, with("Origin", r.page)))
	if status != 409 || body != `POST /api/sessions/a%2Fb/chat/messages?x=1 {"text":"hi"}` {
		t.Errorf("%d %s", status, body)
	}
	for _, path := range []string{"/api/servers/abcdef/api/config", "/api/servers/abcdef/api/login/code", "/api/servers/abcdef/", "/api/servers/abcdef/api/notifications/ws",
		"/api/servers/abcdef/api/servers", "/api/servers/abcdef/api/peer/connect", "/api/servers/nobody/api/sessions"} {
		if status, body := r.call("GET", path, ""); status != 404 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status, _ := r.call("GET", "/api/servers/abcdef/api/sessions", "", noToken); status != 401 {
		t.Errorf("without a login: %d", status)
	}
	for err, want := range map[error]int{servers.ErrOffline: 503, servers.ErrVersion: 409} {
		f.err = err
		if status, body := r.call("GET", "/api/servers/abcdef/api/sessions", ""); status != want {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
	f.err = servers.ErrVersion
	if status, body := r.call("GET", "/api/servers/abcdef/api/sessions/derived", ""); status != 409 || !strings.HasPrefix(body, "GET /api/sessions/derived") {
		t.Errorf("the live list of another version: %d %s", status, body)
	}
	f.err = nil
	f.there.Close()
	if status, body := r.call("GET", "/api/servers/abcdef/api/sessions", ""); status != 502 || !strings.Contains(body, "server_lost") {
		t.Errorf("%d %s", status, body)
	}
	if status, body := r.call("POST", "/api/servers/abcdef/api/sessions", "{}"); status != 502 || !strings.Contains(body, "server_unclear") {
		t.Errorf("%d %s", status, body)
	}
}

// What a server says arrives at the address whose login gives a shell.
func TestAHostileAnswerIsOnlyData(t *testing.T) {
	var answer http.HandlerFunc
	r, _ := newHubRig(t, func(w http.ResponseWriter, q *http.Request) { answer(w, q) })
	get := func() *http.Response {
		t.Helper()
		request, err := http.NewRequest("GET", r.http.URL+"/api/servers/abcdef/api/sessions", nil)
		r.check(err)
		request.Header.Set(tokenHeader, testToken)
		response, err := http.DefaultTransport.RoundTrip(request)
		r.check(err)
		t.Cleanup(func() { _ = response.Body.Close() })
		return response
	}
	for name, one := range map[string]http.HandlerFunc{
		"a page": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<script>")
		},
		"a picture": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, "<svg>")
		},
		"no type": func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Type"] = nil
			_, _ = io.WriteString(w, "<script>")
		},
		"a script": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, "x")
		},
		"a redirect": func(w http.ResponseWriter, q *http.Request) {
			http.Redirect(w, q, "https://evil.example", http.StatusFound)
		},
		"not logged in": func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusUnauthorized, apiError{Error: "x"})
		},
	} {
		answer = one
		response := get()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != 502 || !strings.Contains(string(body), "server_answer") || response.Header.Get("Location") != "" {
			t.Errorf("%s: %d %s", name, response.StatusCode, body)
		}
	}
	answer = func(w http.ResponseWriter, _ *http.Request) {
		for name, value := range map[string]string{"Set-Cookie": "helmyard=evil", "Access-Control-Allow-Origin": "*", "Clear-Site-Data": `"*"`,
			"Service-Worker-Allowed": "/", "Refresh": "0; url=https://evil.example", "Referrer-Policy": "unsafe-url", "Link": "<x>; rel=preload"} {
			w.Header().Set(name, value)
		}
		writeJSON(w, http.StatusOK, map[string]string{"a": "b"})
	}
	response := get()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"a":"b"}` {
		t.Errorf("%d %s", response.StatusCode, body)
	}
	want := map[string]string{"Content-Type": "application/json", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff",
		"Cache-Control": "no-store", "Content-Security-Policy": "default-src 'none'; sandbox"}
	for name, values := range response.Header {
		if name != "Date" && name != "Content-Length" && (len(values) != 1 || want[name] != values[0]) {
			t.Errorf("%s: %q", name, values)
		}
	}
}

func TestAForwardedSocketEndsWithTheLogin(t *testing.T) {
	r, _ := newHubRig(t, func(w http.ResponseWriter, q *http.Request) {
		conn, err := (&websocket.Upgrader{Subprotocols: []string{"terminal"}}).Upgrade(w, q, http.Header{"Set-Cookie": {"a=b"}})
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			kind, message, err := conn.ReadMessage()
			if err != nil || conn.WriteMessage(kind, message) != nil {
				return
			}
		}
	})
	cookie := r.login()
	open := func() *websocket.Conn {
		t.Helper()
		header := http.Header{"Origin": {r.page}, "Cookie": {cookie.Name + "=" + cookie.Value}, "Host": {strings.TrimPrefix(r.page, "http://")}}
		conn, response, err := (&websocket.Dialer{Subprotocols: []string{"terminal"}}).Dial(strings.Replace(r.http.URL, "http", "ws", 1)+"/api/servers/abcdef/api/sessions/a/terminal", header)
		r.check(err)
		if response.Header.Get("Set-Cookie") != "" || conn.Subprotocol() != "terminal" {
			t.Errorf("%v", response.Header)
		}
		r.check(conn.WriteMessage(websocket.BinaryMessage, []byte("hello")))
		if _, got, err := conn.ReadMessage(); err != nil || string(got) != "hello" {
			t.Fatalf("%q %v", got, err)
		}
		return conn
	}
	ended := func(conn *websocket.Conn) {
		t.Helper()
		r.check(conn.SetReadDeadline(time.Now().Add(10 * time.Second)))
		if _, _, err := conn.ReadMessage(); err == nil || strings.Contains(err.Error(), "timeout") {
			t.Errorf("still open: %v", err)
		}
		_ = conn.Close()
	}
	first := open()
	if status, _ := r.call("DELETE", "/api/logins", ""); status != 200 {
		t.Fatal(status)
	}
	ended(first)
	cookie = r.login()
	second := open()
	r.server.Stop()
	r.server.Wait()
	ended(second)
}

func TestAddingAServerIsForTheCommandLine(t *testing.T) {
	r, f := newHubRig(t, nil)
	good := `{"key":"abcdef","server_id":"` + otherID + `","name":"Box","address":"box","credential":"own_key"}`
	if status, body := r.call("POST", "/api/servers", good, browser(r.login(), with("Origin", r.page))); status != 403 {
		t.Errorf("a browser: %d %s", status, body)
	}
	for _, change := range [][2]string{{"abcdef", "../../x"}, {otherID, "x"}, {`"box"`, `"-oProxyCommand=x"`}, {"own_key", "token"}, {"Box", ""}, {"Box", `a\u001b[31m`}, {`"key"`, `"nope"`}} {
		if status, body := r.call("POST", "/api/servers", strings.Replace(good, change[0], change[1], 1)); status != 400 {
			t.Errorf("%v: %d %s", change, status, body)
		}
	}
	if len(f.added) > 0 {
		t.Fatalf("%+v", f.added)
	}
	if status, body := r.call("POST", "/api/servers", good); status != 204 || len(f.added) != 1 || f.added[0].Transport != store.TransportSSH {
		t.Errorf("%d %s", status, body)
	}
	if _, body := r.call("GET", "/api/servers", "", browser(r.login())); !strings.Contains(body, `"name":"Box"`) || !strings.Contains(body, `"self":{"level":1`) {
		t.Errorf("%s", body)
	}
	for err, want := range map[error]string{store.ErrServerKnown: "server_known", servers.ErrSelf: "server_self"} {
		f.err = err
		if status, body := r.call("POST", "/api/servers", good); status != 409 || !strings.Contains(body, want) {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// A connected Helmyard can give up its own right to connect, and no other's.
func TestAPeerLeaves(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Home = t.TempDir()
	file := authkeys.Path(r.server.cfg.Home)
	pair, err := servers.NewPair()
	r.check(err)
	for _, id := range []string{"0123456789abcdef", "fedcba9876543210"} {
		line, err := authkeys.Line("/bin/helmyard", authkeys.Entry{ID: id, Name: "x"}, pair.Public)
		r.check(err)
		r.check(authkeys.Add(file, line))
	}
	if status, _ := r.call("DELETE", peer.LeavePath, ""); status != 403 {
		t.Errorf("the command line: %d", status)
	}
	registration, _ := r.connectPeerAs("0123456789abcdef")
	if _, body := r.call("GET", "/api/peers", ""); body != `{"connected":["0123456789abcdef"]}` {
		t.Errorf("%s", body)
	}
	if status, body := r.call("DELETE", peer.LeavePath, "", asPeer(registration.Secret)); status != 204 {
		t.Errorf("%d %s", status, body)
	}
	if left, err := authkeys.List(file); err != nil || len(left) != 1 || left[0].ID != "fedcba9876543210" {
		t.Errorf("%v %v", left, err)
	}
	if _, body := r.call("DELETE", "/api/peers/0123456789abcdef", ""); body != `{"ended":1}` {
		t.Errorf("%s", body)
	}
	if status, _ := r.call("GET", "/api/agents", "", asPeer(registration.Secret)); status != 401 {
		t.Errorf("after its end: %d", status)
	}
}
