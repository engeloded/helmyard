package api

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/access/accesstest"
	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/remote"
)

const (
	tunnelOrigin = "https://yard.example.com"
	me           = "me@example.com"
)

// tunnelRig is a daemon with a tunnel, whose test server is what the tunnel reaches.
func tunnelRig(t *testing.T, more ...func(*Config)) (*rig, *accesstest.Team) {
	t.Helper()
	r := newRig(t)
	team := accesstest.New(t)
	cfg := r.server.cfg
	cfg.Remote = &remote.Record{Way: remote.Cloudflare, Origin: tunnelOrigin, Cloudflare: &remote.Tunnelled{Rule: team.Rule}}
	cfg.AccessTransport = team
	for _, change := range more {
		change(&cfg)
	}
	next, err := New(cfg)
	r.check(err)
	next.codes.now, next.now = r.now, r.now
	r.server = next
	r.http.Config.Handler = next.TunnelHandler()
	t.Cleanup(func() { next.Stop(); next.Wait() })
	return r, team
}

// through is a request as the tunnel hands it on, with a token that is good for an hour.
func (r *rig) through(team *accesstest.Team, more ...func(*http.Request)) func(*http.Request) {
	return func(q *http.Request) {
		noToken(q)
		q.Host = "yard.example.com"
		q.Header.Set(access.Header, team.Token(me, r.now(), r.now().Add(time.Hour)))
		for _, change := range more {
			change(q)
		}
	}
}

func (r *rig) loginThrough(team *accesstest.Team) *http.Cookie {
	r.t.Helper()
	res := r.send("POST", "/api/login", `{"code":"`+r.newCode()+`"}`, r.through(team, with("Origin", tunnelOrigin)))
	if res.StatusCode != 204 || len(res.Cookies()) != 1 || !res.Cookies()[0].Secure {
		r.t.Fatalf("%d %v", res.StatusCode, res.Cookies())
	}
	return res.Cookies()[0]
}

// newCode is one of the command line, which does not come through the tunnel.
func (r *rig) newCode() string {
	r.t.Helper()
	tunnel := r.http.Config.Handler
	r.http.Config.Handler = r.server.Handler()
	defer func() { r.http.Config.Handler = tunnel }()
	return r.code()
}

func cookied(cookie *http.Cookie) func(*http.Request) {
	return with("Cookie", cookie.Name+"="+cookie.Value)
}

func TestNothingComesThroughTheTunnelWithoutAccess(t *testing.T) {
	r, team := tunnelRig(t)
	r.add("a")
	cookie := r.loginThrough(team)
	drop := func(q *http.Request) { q.Header.Del(access.Header) }
	cases := map[string]func(*http.Request){
		"no token":           drop,
		"an expired one":     with(access.Header, team.Token(me, r.now().Add(-2*time.Hour), r.now().Add(-time.Hour))),
		"somebody else's":    with(access.Header, team.Token("you@example.com", r.now(), r.now().Add(time.Hour))),
		"another team's":     with(access.Header, accesstest.New(t).Token(me, r.now(), r.now().Add(time.Hour))),
		"the command line's": func(q *http.Request) { drop(q); q.Header.Set(tokenHeader, testToken) },
		"only as a cookie": func(q *http.Request) {
			drop(q)
			q.Header.Add("Cookie", "CF_Authorization="+team.Token(me, r.now(), r.now().Add(time.Hour)))
		},
	}
	// With a login, so that only Access stands in the way. The pages are closed too, and the login.
	for _, route := range append(r.every(), "GET /", "GET /login", "GET /assets/x.js", "GET /editor/", "OPTIONS /api/sessions", "GET /api/healthz") {
		method, path, _ := strings.Cut(route, " ")
		for name, change := range cases {
			status, body := r.call(method, path, "", r.through(team, cookied(cookie), with("Origin", tunnelOrigin), change))
			if status != 403 || method != "HEAD" && body != `{"error":"`+refusedTunnel+`"}` {
				t.Errorf("%s, %s: %d %s", route, name, status, body)
			}
		}
	}
}

func TestWhatElseIsRefusedInTheTunnel(t *testing.T) {
	r, team := tunnelRig(t)
	r.add("a")
	cookie := r.loginThrough(team)
	if status, body := r.call("GET", "/api/sessions", "", r.through(team, cookied(cookie))); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	host := func(name string) func(*http.Request) { return func(q *http.Request) { q.Host = name } }
	for name, c := range map[string]struct {
		change func(*http.Request)
		want   int
	}{
		"this machine":        {host("127.0.0.1:" + testPort), 403},
		"localhost":           {host("localhost"), 403},
		"its known name":      {host("sessionbay.localhost"), 403},
		"the private name":    {host(testHost), 403},
		"another address":     {host("tunnel.example"), 403}, // of allowed_origins
		"a port":              {host("yard.example.com:8443"), 403},
		"a name below":        {host("x.yard.example.com"), 403},
		"another page":        {with("Origin", "https://evil.example"), 403},
		"a page of here":      {with("Origin", "http://localhost:3000"), 403},
		"the page without s":  {with("Origin", "http://yard.example.com"), 403},
		"no page":             {with("Origin", "null"), 403},
		"two pages":           {func(q *http.Request) { q.Header["Origin"] = []string{tunnelOrigin, "https://evil.example"} }, 403},
		"no login":            {func(q *http.Request) { q.Header.Del("Cookie") }, 401},
		"another site's":      {with("Sec-Fetch-Site", "cross-site"), 401},
		"the command line":    {func(q *http.Request) { q.Header.Del("Cookie"); q.Header.Set(tokenHeader, testToken) }, 401},
		"an empty one":        {func(q *http.Request) { q.Header.Del("Cookie"); q.Header.Set(tokenHeader, "") }, 401},
		"another SessionBay":  {with(peer.SecretHeader, "x"), 401},
		"a change, no origin": {func(q *http.Request) { q.Method = "POST" }, 401},
	} {
		if status, body := r.call("GET", "/api/sessions", "", r.through(team, cookied(cookie), c.change)); status != c.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// A real connection of another SessionBay, a real hook of an agent and what only the command line may.
	tunnel := r.http.Config.Handler
	r.http.Config.Handler = r.server.Handler()
	registration, _ := r.connectPeer()
	r.http.Config.Handler = tunnel
	if status, _ := r.call("GET", "/api/sessions", "", r.through(team, with(peer.SecretHeader, registration.Secret))); status != 401 {
		t.Errorf("another SessionBay: %d", status)
	}
	if status, _ := r.call("POST", chat.DraftPath("a"), "{}", r.through(team, with(chat.DraftHeader, testDraftKey.Secret("a")))); status != 401 {
		t.Errorf("a hook: %d", status)
	}
	if status, _ := r.call("GET", "/api/diagnostics", "", r.through(team, cookied(cookie), with(tokenHeader, testToken))); status != 403 {
		t.Errorf("diagnostics: %d", status)
	}
}

// The port has no lock of Access, so the address of the tunnel is not let in there, whatever allowed_origins says.
func TestTheTunnelsAddressIsClosedAtThePort(t *testing.T) {
	r, team := tunnelRig(t, func(c *Config) {
		own := *c.Config
		own.AllowedOrigins = []string{"https://Tunnel.example", "https://Yard.example.com", "http://yard.example.com"}
		c.Config = &own
	})
	cookie := r.loginThrough(team)
	r.http.Config.Handler = r.server.Handler()
	for _, origin := range []string{tunnelOrigin, "http://yard.example.com"} {
		for _, path := range []string{"/", "/api/sessions", "/api/login"} {
			if status, _ := r.call("GET", path, "", r.through(team, cookied(cookie), with("Origin", origin))); status != 403 {
				t.Errorf("%s at the port: %d", path, status)
			}
		}
	}
	if status, _ := r.call("GET", "/api/login", "", at(r.login(), "https://tunnel.example")); status != 204 {
		t.Errorf("another address: %d", status)
	}
	// A link for it is made all the same.
	if _, raw := r.call("POST", "/api/login/code", ""); !strings.Contains(raw, tunnelOrigin+"/login#code=") {
		t.Error(raw)
	}
}

func TestNoTunnelNoDoor(t *testing.T) {
	r := newRig(t)
	if r.server.TunnelHandler() != nil {
		t.Error("there is a door without a tunnel")
	}
}

// What was opened with a token ends with it, and a new token opens it again.
func TestAConnectionEndsWithItsToken(t *testing.T) {
	r, team := tunnelRig(t)
	cookie := r.loginThrough(team)
	open := func(until time.Time) *websocket.Conn {
		return r.dialAs(r.through(team, cookied(cookie), with("Origin", tunnelOrigin), func(q *http.Request) {
			q.Header.Set("Host", q.Host)
			q.Header.Set(access.Header, team.Token(me, r.now().Add(-time.Hour), until))
		}), "/api/ws")
	}
	short, long := open(r.now().Add(-28*time.Second)), open(r.now().Add(time.Hour)) // 30 s of leeway
	r.read(short)
	r.read(long)
	began := time.Now()
	ended(t, short)
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("it ended after %s", took)
	}
	r.check(long.SetReadDeadline(time.Now().Add(300 * time.Millisecond)))
	if _, _, err := long.ReadMessage(); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Errorf("the other one: %v", err)
	}
}

// Whoever gets the request next could come in with the token as the user.
func TestTheTokenGoesNoFurther(t *testing.T) {
	r, team := tunnelRig(t)
	cookie := r.loginThrough(team)
	var got http.Header
	r.server.tunnel.(*door).next = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { got = q.Header; _, _ = io.WriteString(w, "x") })
	token := team.Token(me, r.now(), r.now().Add(time.Hour))
	r.call("GET", "/editor/", "", r.through(team, with("Cookie", "a=b; CF_Authorization="+token+"; "+cookie.Name+"="+cookie.Value)))
	for name, values := range got {
		if strings.Contains(strings.Join(values, " "), token) {
			t.Errorf("%s holds the token", name)
		}
	}
	if got.Get("Cookie") != "a=b; "+cookie.Name+"="+cookie.Value {
		t.Errorf("%q", got.Get("Cookie"))
	}
}

// Access lets nothing through without a token of its own. One that has none says that no rule is there.
func TestAMissingRuleIsTold(t *testing.T) {
	var told []notifier.Event
	r, team := tunnelRig(t, func(c *Config) { c.Tell = func(ev notifier.Event) { told = append(told, ev) } })
	bare := r.through(team, func(q *http.Request) { q.Header.Del(access.Header) })
	r.call("GET", "/", "", r.through(team))
	r.call("GET", "/", "", r.through(team, with(access.Header, "bad")))
	if len(told) != 0 || r.server.remoteWarning() != "" {
		t.Fatalf("%v %q", told, r.server.remoteWarning())
	}
	for range 3 {
		r.call("GET", "/", "", bare)
	}
	if len(told) != 1 || !strings.Contains(r.server.remoteWarning(), "without Cloudflare Access") {
		t.Fatalf("%v %q", told, r.server.remoteWarning())
	}
	r.later.Add(int64(bareFor))
	if r.server.remoteWarning() != "" {
		t.Error("warned for ever")
	}
	if r.call("GET", "/", "", bare); len(told) != 2 {
		t.Errorf("told %d times", len(told))
	}
}

// What a slow request asks for is not done once its token has ended.
func TestABodyDoesNotOutliveItsToken(t *testing.T) {
	r, team := tunnelRig(t)
	r.add("a")
	cookie := r.loginThrough(team)
	for name, c := range map[string]struct {
		left time.Duration
		done bool
	}{"ended": {time.Second, false}, "good": {time.Hour, true}} {
		body, w := io.Pipe()
		q, err := http.NewRequestWithContext(t.Context(), "PATCH", r.http.URL+"/api/sessions/a", body)
		r.check(err)
		r.through(team, cookied(cookie), with("Origin", tunnelOrigin))(q)
		q.Header.Set(access.Header, team.Token(me, r.now().Add(-time.Hour), r.now().Add(c.left-30*time.Second))) // and the leeway
		go func() {
			_, _ = io.WriteString(w, `{"label":`)
			time.Sleep(1500 * time.Millisecond)
			_, _ = io.WriteString(w, `"`+name+`"}`)
			_ = w.Close()
		}()
		if res, err := http.DefaultClient.Do(q); err == nil {
			_ = res.Body.Close()
		}
		row, err := r.server.cfg.Store.GetSession("a")
		r.check(err)
		if (row.Label == name) != c.done {
			t.Errorf("%s: the label is %q", name, row.Label)
		}
	}
}

// The machine slept: the clock of the wall has gone on, and the other stood still.
func TestALifeEndsByTheClockOfTheWall(t *testing.T) {
	now := time.Now()
	life := tokenLife{until: now.Add(time.Hour).Round(0), end: now.Add(time.Hour), now: func() time.Time { return now.Add(2 * time.Hour).Round(0) }}
	if life.left() > 0 {
		t.Error("it goes on")
	}
}

// The clock of the machine stops while it sleeps, and only the one of the wall ends what ended meanwhile.
func TestTheDoorGoesByTheClockOfTheWall(t *testing.T) {
	r, _ := tunnelRig(t)
	r.server.now = time.Now // that of the rig has no other clock in it
	if now := r.server.TunnelHandler().(*door).now(); now != now.Round(0) {
		t.Errorf("%s", now)
	}
}
