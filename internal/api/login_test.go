package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/store"
)

func with(name, value string) func(*http.Request) {
	return func(q *http.Request) { q.Header.Set(name, value) }
}

func noToken(q *http.Request) { q.Header.Del(tokenHeader) }

func (r *rig) code() string {
	r.t.Helper()
	status, raw := r.call("POST", "/api/login/code", "")
	var got struct{ Code string }
	if err := json.Unmarshal([]byte(raw), &got); err != nil || status != 200 || got.Code == "" {
		r.t.Fatalf("%d %s", status, raw)
	}
	return got.Code
}

// try sends a code as a page of the given origin does.
func (r *rig) try(code, origin string, more ...func(*http.Request)) *http.Response {
	r.t.Helper()
	req, err := http.NewRequest("POST", r.http.URL+"/api/login", strings.NewReader(`{"code":"`+code+`"}`))
	r.check(err)
	req.Host = strings.TrimPrefix(r.page, "http://")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for _, change := range more {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	_ = res.Body.Close()
	return res
}

func (r *rig) login() *http.Cookie {
	r.t.Helper()
	res := r.try(r.code(), r.page)
	if res.StatusCode != 204 || len(res.Cookies()) != 1 {
		r.t.Fatalf("%d %d cookies", res.StatusCode, len(res.Cookies()))
	}
	return res.Cookies()[0]
}

// browser is a request with the cookie and without the token.
func browser(cookie *http.Cookie, more ...func(*http.Request)) func(*http.Request) {
	return func(q *http.Request) {
		noToken(q)
		q.Host = testHost + ":" + q.URL.Port()
		q.Header.Set("Cookie", cookie.Name+"="+cookie.Value)
		for _, change := range more {
			change(q)
		}
	}
}

func TestLoginCode(t *testing.T) {
	r := newRig(t)
	status, raw := r.call("POST", "/api/login/code", "")
	var made struct {
		Code      string
		ExpiresAt time.Time `json:"expires_at"`
		Links     []string
	}
	r.check(json.Unmarshal([]byte(raw), &made))
	if status != 200 || len(made.Code) != 12 || !made.ExpiresAt.Equal(r.now().Add(codeLifetime)) || len(made.Links) != 2 ||
		made.Links[0] != "http://"+testHost+":7171/login#code="+made.Code || made.Links[1] != "https://tunnel.example/login#code="+made.Code {
		t.Fatalf("%d %+v", status, made)
	}
	for _, origin := range []string{"", "http://127.0.0.1:1", "http://localhost:7171"} {
		if got := r.try(made.Code, origin).StatusCode; got != 403 {
			t.Errorf("from %q: %d", origin, got)
		}
	}
	// As a person may type it.
	res := r.try(" "+strings.ToLower(made.Code[:4])+"-"+made.Code[4:]+" ", r.page)
	if res.StatusCode != 204 || len(res.Cookies()) != 1 {
		t.Fatal(res.Status)
	}
	c := res.Cookies()[0]
	if c.Name != "sessionbay-7171" || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" ||
		c.Domain != "" || c.Secure || c.MaxAge < int(store.LoginLifetime/time.Second) {
		t.Errorf("%+v", c)
	}
	if got := r.try(made.Code, r.page).StatusCode; got != 401 {
		t.Errorf("used twice: %d", got)
	}
	res = r.try(r.code(), "https://tunnel.example")
	if res.StatusCode != 204 || !res.Cookies()[0].Secure {
		t.Errorf("over https: %s", res.Status)
	}
	old := r.code()
	r.later.Add(int64(codeLifetime))
	if got := r.try(old, r.page).StatusCode; got != 401 {
		t.Errorf("an old code: %d", got)
	}
}

func TestOnlyTheNewestCodesAreOpen(t *testing.T) {
	r := newRig(t)
	first := r.code()
	second := r.code()
	for range maxCodes - 1 {
		r.code()
	}
	if got := r.try(first, r.page).StatusCode; got != 401 {
		t.Errorf("the oldest: %d", got)
	}
	if got := r.try(second, r.page).StatusCode; got != 204 {
		t.Errorf("the next: %d", got)
	}
}

func TestGuessingIsStopped(t *testing.T) {
	r := newRig(t)
	code := r.code()
	wrong := func() *http.Response { return r.try("000000000000", r.page) }
	for range maxWrong {
		if got := wrong().StatusCode; got != 401 {
			t.Fatal(got)
		}
	}
	if res := wrong(); res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Errorf("after many wrong ones: %d", res.StatusCode)
	}
	// Whoever sends wrong codes must not keep out the one with the right code.
	if got := r.try(code, r.page).StatusCode; got != 204 {
		t.Errorf("the right code: %d", got)
	}
	if got := r.try(code, r.page).StatusCode; got != 429 {
		t.Errorf("the used code: %d", got)
	}
	r.later.Add(int64(time.Minute))
	if got := wrong().StatusCode; got != 401 {
		t.Errorf("a minute later: %d", got)
	}
}

// Every other program of this machine can serve a page at localhost and at any name that is
// known, and a browser sends the login to all ports of its host. So the login lives only under
// the private name, which no answer gives away.
func TestBrowsersLogInOnlyAtThePrivateName(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	port := strings.TrimPrefix(r.http.URL, "http://127.0.0.1:")
	for _, name := range []string{"127.0.0.1", "localhost", "sessionbay.localhost", "[::1]"} {
		at := func(q *http.Request) { q.Host = name + ":" + port }
		if res := r.try(r.code(), "http://"+name+":"+port, at); res.StatusCode != 403 || len(res.Cookies()) > 0 {
			t.Errorf("login at %s: %d", name, res.StatusCode)
		}
		if status, _ := r.call("GET", "/api/agents", "", browser(cookie, at)); status != 401 {
			t.Errorf("cookie at %s: %d", name, status)
		}
		// Also when a proxy hides the name that the browser used.
		if status, _ := r.call("PATCH", "/api/sessions/a", `{"label":"x"}`, browser(cookie, at, with("Origin", "https://tunnel.example"))); status != 401 {
			t.Errorf("write at %s: %d", name, status)
		}
		if status, _ := r.call("GET", "/api/agents", "", at); status != 200 {
			t.Errorf("token at %s: %d", name, status)
		}
	}
	if status, _ := r.call("GET", "/api/agents", "", browser(cookie, func(q *http.Request) { q.Host = "tunnel.example" })); status != 200 {
		t.Errorf("at an allowed origin: %d", status)
	}
	other := func(q *http.Request) { q.Host = strings.Repeat("0", 32) + ".sessionbay.localhost:" + port }
	if status, _ := r.call("GET", "/", "", other); status != 403 {
		t.Errorf("a guessed name: %d", status)
	}
	for _, path := range []string{"/", "/login", "/api/healthz", "/api/agents", "/api/login"} {
		res, err := http.Get(r.http.URL + path)
		r.check(err)
		body, err := io.ReadAll(res.Body)
		r.check(err)
		_ = res.Body.Close()
		var head bytes.Buffer
		r.check(res.Header.Write(&head))
		if strings.Contains(head.String()+string(body), testHost) {
			t.Errorf("%s gives the name away", path)
		}
		if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy %q", path, got)
		}
	}
}

// A browser that logs in again leaves no login behind that nobody can end by hand.
func TestLoggingInAgainEndsTheOldLogin(t *testing.T) {
	r := newRig(t)
	old, other := r.login(), r.login()
	feed := r.dialBrowser(old, "/api/ws", feedProtocol)
	again := func(q *http.Request) { q.Header.Set("Cookie", old.Name+"="+old.Value) }
	if got := r.try("000000000000", r.page, again).StatusCode; got != 401 {
		t.Fatal(got)
	}
	if status, _ := r.call("GET", "/api/login", "", browser(old)); status != 204 {
		t.Errorf("a wrong code ended the login: %d", status)
	}
	res := r.try(r.code(), r.page, again)
	if res.StatusCode != 204 || len(res.Cookies()) != 1 {
		t.Fatal(res.Status)
	}
	ended(t, feed)
	for name, c := range map[string]struct {
		cookie *http.Cookie
		want   int
	}{"old": {old, 401}, "new": {res.Cookies()[0], 204}, "another browser's": {other, 204}} {
		if status, _ := r.call("GET", "/api/login", "", browser(c.cookie)); status != c.want {
			t.Errorf("%s: %d", name, status)
		}
	}
}

func TestCookieRules(t *testing.T) {
	r := newRig(t)
	r.add("a")
	cookie := r.login()
	own := with("Origin", r.page)
	socket := func(q *http.Request) {
		for name, value := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13",
			"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==", "Sec-WebSocket-Protocol": "sessionbay"} {
			q.Header.Set(name, value)
		}
	}
	wrong := &http.Cookie{Name: cookie.Name, Value: strings.Repeat("A", 43)}
	other := &http.Cookie{Name: "sessionbay-7172", Value: cookie.Value}
	for name, c := range map[string]struct {
		route  string
		change func(*http.Request)
		want   int
	}{
		"read":                         {"GET /api/agents", browser(cookie), 200},
		"read, same origin":            {"GET /api/agents", browser(cookie, with("Sec-Fetch-Site", "same-origin")), 200},
		"read, typed address":          {"GET /api/agents", browser(cookie, with("Sec-Fetch-Site", "none")), 200},
		"read, same site":              {"GET /api/agents", browser(cookie, with("Sec-Fetch-Site", "same-site")), 401},
		"read, other site":             {"GET /api/agents", browser(cookie, with("Sec-Fetch-Site", "cross-site")), 401},
		"wrong cookie":                 {"GET /api/agents", browser(wrong), 401},
		"another daemon's cookie":      {"GET /api/agents", browser(other), 401},
		"write":                        {"PATCH /api/sessions/a", browser(cookie, own), 200},
		"write, allowed origin":        {"PATCH /api/sessions/a", browser(cookie, with("Origin", "https://tunnel.example")), 200},
		"write without origin":         {"PATCH /api/sessions/a", browser(cookie), 401},
		"write from another port":      {"PATCH /api/sessions/a", browser(cookie, with("Origin", "http://127.0.0.1:1")), 401},
		"write from another name":      {"PATCH /api/sessions/a", browser(cookie, with("Origin", strings.Replace(r.http.URL, "127.0.0.1", "localhost", 1))), 401},
		"write from another scheme":    {"PATCH /api/sessions/a", browser(cookie, with("Origin", strings.Replace(r.page, "http", "https", 1))), 401},
		"write from another site":      {"PATCH /api/sessions/a", browser(cookie, with("Origin", "https://evil.example")), 403},
		"WebSocket without origin":     {"GET /api/ws", browser(cookie, socket), 401},
		"WebSocket from another port":  {"GET /api/ws", browser(cookie, socket, with("Origin", "http://127.0.0.1:1")), 401},
		"terminal from another port":   {"GET " + attachQuery, browser(cookie, socket, with("Origin", "http://localhost:5173")), 401},
		"a code with a cookie":         {"POST /api/login/code", browser(cookie, own), 403},
		"end all with a cookie":        {"DELETE /api/logins", browser(cookie, own), 403},
		"logged in":                    {"GET /api/login", browser(cookie), 204},
		"a token is no login":          {"GET /api/login", func(*http.Request) {}, 401},
		"not logged in":                {"GET /api/login", noToken, 401},
		"unknown path with a login":    {"GET /api/unknown", browser(cookie), 404},
		"a page needs none":            {"GET /login", noToken, 200},
		"a page's head needs none":     {"HEAD /", noToken, 200},
		"a page for a foreign host":    {"GET /", func(q *http.Request) { q.Host = "evil.example" }, 403},
		"a write to a page needs one":  {"POST /", noToken, 401},
		"several of the same name":     {"GET /api/agents", browser(wrong, func(q *http.Request) { q.Header.Add("Cookie", cookie.Name+"="+cookie.Value) }), 200},
		"an escaped path to the API":   {"GET /%61pi/agents", noToken, 401},
		"an escaped slash to the API":  {"GET /api%2Fagents", noToken, 401},
		"a crooked path is not opened": {"GET //api/agents", noToken, 401},
	} {
		method, path, _ := strings.Cut(c.route, " ")
		body := ""
		if method == "PATCH" {
			body = `{"label":"x"}`
		}
		status, raw := r.call(method, path, body, c.change)
		if status != c.want || strings.Contains(raw, cookie.Value) {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	if status, raw := r.call("GET", "/api/healthz", "", browser(cookie)); status != 200 || !strings.Contains(raw, "default_cwd") {
		t.Errorf("healthz: %d %s", status, raw)
	}
	if status, raw := r.call("GET", "/api/unknown", ""); status != 404 || !strings.HasPrefix(raw, "{") {
		t.Errorf("unknown: %d %s", status, raw)
	}
	r.later.Add(int64(store.LoginLifetime))
	if status, _ := r.call("GET", "/api/agents", "", browser(cookie)); status != 401 {
		t.Errorf("after its lifetime: %d", status)
	}
}

// dialBrowser opens a WebSocket as a page of the app does.
func (r *rig) dialBrowser(cookie *http.Cookie, path, protocol string) *websocket.Conn {
	r.t.Helper()
	dialer := websocket.Dialer{Subprotocols: []string{protocol}}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(r.http.URL, "http")+path,
		http.Header{"Host": {strings.TrimPrefix(r.page, "http://")}, "Origin": {r.page}, "Cookie": {cookie.Name + "=" + cookie.Value}})
	r.check(err)
	r.t.Cleanup(func() { _ = conn.Close() })
	r.check(conn.SetReadDeadline(time.Now().Add(10 * time.Second)))
	return conn
}

func ended(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	for {
		_, _, err := conn.ReadMessage()
		if err == nil {
			continue // sent before
		}
		if timeout, ok := err.(interface{ Timeout() bool }); ok && timeout.Timeout() {
			t.Error("a WebSocket stayed open")
		}
		return
	}
}

func TestLogoutClosesWebSockets(t *testing.T) {
	r := newRig(t)
	one, two := r.login(), r.login()
	feed, terminal := r.dialBrowser(one, "/api/ws", feedProtocol), r.dialBrowser(two, attachQuery, terminalProtocol)
	script := r.dial("/api/ws", feedProtocol) // came with the token
	eventually(t, "three clients", func() bool { return r.server.gate.held() == 3 })

	req, err := http.NewRequest("DELETE", r.http.URL+"/api/login", nil)
	r.check(err)
	browser(one, with("Origin", r.page))(req)
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	_ = res.Body.Close()
	if c := res.Cookies(); res.StatusCode != 204 || len(c) != 1 || c[0].Name != one.Name || c[0].MaxAge >= 0 || c[0].Value != "" {
		t.Fatalf("%s %+v", res.Status, c)
	}
	ended(t, feed)
	eventually(t, "the other browser's and the token's", func() bool { return r.server.gate.held() == 2 })
	if status, _ := r.call("GET", "/api/login", "", browser(one)); status != 401 {
		t.Errorf("still logged in: %d", status)
	}
	if status, _ := r.call("GET", "/api/login", "", browser(two)); status != 204 {
		t.Errorf("the other browser: %d", status)
	}

	code := r.code()
	if status, raw := r.call("DELETE", "/api/logins", ""); status != 200 || raw != `{"ended":1}` {
		t.Errorf("%d %s", status, raw)
	}
	ended(t, terminal)
	if status, _ := r.call("GET", "/api/login", "", browser(two)); status != 401 {
		t.Errorf("still logged in: %d", status)
	}
	if got := r.try(code, r.page).StatusCode; got != 401 {
		t.Errorf("a code from before: %d", got)
	}
	// The browser sees the end before the daemon has let go of its side.
	eventually(t, "the token's alone", func() bool { return r.server.gate.held() == 1 })
	r.read(script)
}

// A WebSocket that was let in just before the logout must not stay.
func TestAWebSocketThatOvertookTheLogoutIsClosed(t *testing.T) {
	r := newRig(t)
	req, err := http.NewRequest("GET", "/api/ws", nil)
	r.check(err)
	closed := &closer{}
	r.server.hold(withLogin(req, "ended before"), closed)()
	if !closed.done {
		t.Error("stayed open")
	}
	closed = &closer{}
	r.server.hold(req, closed)()
	if closed.done {
		t.Error("one without a login was closed")
	}
}

type closer struct{ done bool }

func (c *closer) Close() error { c.done = true; return nil }

func TestStripCookie(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct{ in, want []string }{
		{[]string{"sessionbay-7171=secret"}, nil},
		{[]string{"a=1; sessionbay-7171=secret; b=\"x y\""}, []string{"a=1; b=\"x y\""}},
		{[]string{"sessionbay-7171=secret;a=1", " sessionbay-7171 =secret; sessionbay-7171=other", "c=3"}, []string{"a=1", "c=3"}},
		{[]string{"sessionbay-7172=x; xsessionbay-7171=y; a=sessionbay-7171=z"}, []string{"sessionbay-7172=x; xsessionbay-7171=y; a=sessionbay-7171=z"}},
		{nil, nil},
	} {
		req := &http.Request{Header: http.Header{"Accept": {"x"}}}
		if c.in != nil {
			req.Header["Cookie"] = c.in
		}
		r.server.StripCookie(req)
		if got := req.Header["Cookie"]; strings.Join(got, "|") != strings.Join(c.want, "|") || req.Header.Get("Accept") != "x" {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}

func TestLoginLeavesNoTrace(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	r := newRig(t)
	code := r.code()
	cookie := r.try(code, r.page).Cookies()[0]
	r.call("GET", "/api/agents", "", browser(cookie))
	for _, name := range []string{"ledger.db", "ledger.db-wal"} {
		raw, err := os.ReadFile(r.dir + "/" + name)
		r.check(err)
		for _, secret := range []string{code, cookie.Value, testHost} {
			if bytes.Contains(raw, []byte(secret)) || strings.Contains(logged.String(), secret) {
				t.Errorf("a secret is in %s or in the log", name)
			}
		}
	}
	// The header that keeps answers out of the caches is the API's only.
	for path, want := range map[string]string{"/api/agents": "no-store", "/": ""} {
		res, err := http.Get(r.http.URL + path)
		r.check(err)
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if got := res.Header.Get("Cache-Control"); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
}
