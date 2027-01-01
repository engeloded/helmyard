package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

// over is a request as it comes in over the network, at 192.0.2.7:7171.
func (r *rig) over(method, path, body string, change ...func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://192.0.2.7:7171"+path, strings.NewReader(body))
	local := &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 7171}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(local)))
	req.Header.Set("Origin", "http://192.0.2.7:7171")
	for _, c := range change {
		c(req)
	}
	w := httptest.NewRecorder()
	r.server.Handler().ServeHTTP(w, req)
	return w
}

func TestABrowserOnTheNetwork(t *testing.T) {
	r := newRig(t)
	host := func(h string) func(*http.Request) { return func(q *http.Request) { q.Host = h } }
	origin := func(o string) func(*http.Request) { return func(q *http.Request) { q.Header.Set("Origin", o) } }
	// The login is asked for as everywhere.
	if got := r.over("GET", "/api/config", "").Code; got != 401 {
		t.Fatal(got)
	}
	login := func(change ...func(*http.Request)) *httptest.ResponseRecorder {
		return r.over("POST", "/api/login", `{"code":"`+r.code()+`"}`, change...)
	}
	for name, change := range map[string]func(*http.Request){
		"a name made to point here": host("evil.example:7171"), "another address": host("192.0.2.8:7171"), "another port": host("192.0.2.7:7172"),
		"another page": origin("http://192.0.2.7:8080"), "a site": origin("https://evil.example"), "https": origin("https://192.0.2.7:7171"),
		"a loopback's name": host("127.0.0.1:7171"),
	} {
		if got := login(change).Code; got != 403 {
			t.Errorf("%s: %d", name, got)
		}
	}
	res := login()
	if res.Code != 204 || len(res.Result().Cookies()) != 1 {
		t.Fatal(res.Code, res.Body)
	}
	cookie := res.Result().Cookies()[0]
	with := func(q *http.Request) { q.Header.Set("Cookie", cookie.Name+"="+cookie.Value) }
	if got := r.over("GET", "/api/config", "", with).Code; got != 200 {
		t.Error(got)
	}
	for name, change := range map[string]func(*http.Request){"another page": origin("http://192.0.2.7:8080"), "no page": origin("")} {
		if got := r.over("POST", "/api/setup/done", "", with, change).Code; got != 403 && got != 401 {
			t.Errorf("%s: %d", name, got)
		}
	}

	// From this page, the address cannot be taken away from under it.
	text := readConfig(t, r)
	put := func(listen string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"text": text.Text + "listen: " + listen + "\n", "revision": text.Revision})
		return r.over("PUT", "/api/config", string(body), with)
	}
	if got := put("127.0.0.2:7171"); got.Code != 409 || !strings.Contains(got.Body.String(), "listen_not_reached") {
		t.Error(got.Code, got.Body)
	}
	// A proxy that came by 127.0.1.1 would find nothing there with the daemon on 127.0.0.1 only.
	debian := func(q *http.Request) {
		local := &net.TCPAddr{IP: net.ParseIP("127.0.1.1"), Port: 7171}
		*q = *q.WithContext(context.WithValue(q.Context(), http.LocalAddrContextKey, net.Addr(local)))
		q.Host = testHost + ":7171"
		q.Header.Set("Origin", "http://"+testHost+":7171")
	}
	on127 := r.over("POST", "/api/login", `{"code":"`+r.code()+`"}`, debian)
	if on127.Code != 204 {
		t.Fatal(on127.Code, on127.Body)
	}
	there := cookied(on127.Result().Cookies()[0])
	before := r.server.cfg.Config.Listen
	r.server.cfg.Config.Listen = "0.0.0.0:7171" // as a daemon that was started with it
	body, _ := json.Marshal(map[string]string{"text": text.Text + "listen: 127.0.0.1:7171\n", "revision": text.Revision})
	if got := r.over("PUT", "/api/config", string(body), debian, there); got.Code != 409 || !strings.Contains(got.Body.String(), "listen_not_reached") {
		t.Error("save:", got.Code, got.Body)
	}
	// Apply is asked of the file as it is, which can have been written elsewhere.
	r.check(os.WriteFile(r.configPath(), []byte(text.Text+"listen: 127.0.0.1:7171\n"), 0o600))
	if got := r.over("POST", "/api/config/apply", "", debian, there); got.Code != 409 || !strings.Contains(got.Body.String(), "listen_not_reached") || r.service.restarted != 0 {
		t.Error("apply:", got.Code, got.Body)
	}
	r.check(os.WriteFile(r.configPath(), []byte(text.Text), 0o600))
	r.server.cfg.Config.Listen = before
	r.server.cfg.CanListen = func(addr string) error { return errors.New("taken: " + addr) }
	if got := put("0.0.0.0:7172"); got.Code != 409 || !strings.Contains(got.Body.String(), "listen_not_free") || !strings.Contains(got.Body.String(), "taken: 0.0.0.0:7172") {
		t.Error(got.Code, got.Body)
	}
	r.server.cfg.CanListen = nil
	if got := put("0.0.0.0:7172"); got.Code != 200 {
		t.Error(got.Code, got.Body)
	}
}

// A tunnel or a proxy goes on to the port it was made for, so a page that came through one would
// lead nowhere after a move. It comes in over a loopback, as the machine's own browser does.
func TestATunnelKeepsItsPort(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	text := readConfig(t, r)
	for name, c := range map[string]struct {
		origin, listen string
		want           int
	}{
		"tunnel, port":       {"https://tunnel.example", "127.0.0.1:7172", 409},
		"tunnel, both":       {"https://tunnel.example", "0.0.0.0:7172", 409},
		"tunnel, address":    {"https://tunnel.example", "0.0.0.0:7171", 200},
		"own page, port":     {"http://" + testHost + ":7171", "127.0.0.1:7172", 200},
		"forwarded port":     {"http://" + testHost + ":9000", "127.0.0.1:7172", 409},
		"forwarded, address": {"http://" + testHost + ":9000", "0.0.0.0:7171", 200},
	} {
		body, _ := json.Marshal(map[string]string{"text": text.Text + "listen: " + c.listen + "\n", "revision": text.Revision})
		u, err := url.Parse(c.origin)
		r.check(err)
		page := func(q *http.Request) { q.Host = u.Host; q.Header.Set("Origin", c.origin) }
		status, raw := r.call("PUT", "/api/config", string(body), browser(cookie, page))
		if status != c.want || status == 409 && (!strings.Contains(raw, "listen_not_reached") || !strings.Contains(raw, c.origin)) {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		r.check(os.WriteFile(r.configPath(), []byte(text.Text), 0o600))
	}
	// The command line is on the machine itself.
	body, _ := json.Marshal(map[string]string{"text": text.Text + "listen: 127.0.0.1:7172\n", "revision": text.Revision})
	if status, raw := r.call("PUT", "/api/config", string(body)); status != 200 {
		t.Error(status, raw)
	}
}

func readConfig(t *testing.T, r *rig) configBody {
	t.Helper()
	out, _ := r.json("GET", "/api/config", nil, 200)
	return out
}

func TestTheLinksOfANetworkAddress(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Listen = "192.0.2.7:7171"
	if got := r.server.loginOrigins(); len(got) != 3 || got[1] != "http://192.0.2.7:7171" {
		t.Error(got)
	}
	r.server.cfg.Listen = "127.0.0.1:7171"
	if got := r.server.loginOrigins(); len(got) != 2 {
		t.Error(got)
	}
}

// A link with an address that this machine does not have leads nowhere.
func TestAnAddressThatIsNotThereYet(t *testing.T) {
	r := newRig(t)
	const vpn = "192.0.2.7:7171"
	waits := vpn
	r.server.cfg.Listen, r.server.cfg.WaitsFor = vpn, func() string { return waits }
	for _, is := range []bool{true, false} {
		if !is {
			waits = ""
		}
		_, code := r.call("POST", "/api/login/code", "")
		if strings.Contains(code, "http://"+vpn) == is || strings.Contains(code, `"waits_for":"`+vpn+`"`) != is {
			t.Error(is, code)
		}
		_, setup := r.call("GET", "/api/setup", "")
		if !strings.Contains(setup, `"address":"`+vpn+`"`) || !strings.Contains(setup, `"waits_for":"`+waits+`"`) {
			t.Error(is, setup)
		}
		if _, raw := r.call("GET", "/api/diagnostics", ""); strings.Contains(raw, `"waits_for":"`+vpn+`"`) != is {
			t.Error(is, raw)
		}
	}
}

func TestTheFirstRun(t *testing.T) {
	r := newRig(t)
	pending := func() bool {
		_, raw := r.call("GET", "/api/healthz", "")
		return strings.Contains(raw, `"setup":true`)
	}
	if pending() {
		t.Error("an install with a configuration")
	}
	fresh := func() {
		r.check(os.RemoveAll(filepath.Join(r.dir, "setup.json")))
		r.server.settled.Store(false)
	}
	r.check(os.Remove(r.configPath()))
	fresh()
	if !pending() {
		t.Error("a new install")
	}
	r.server.cfg.Programs = func(name string) (string, error) {
		if name == "codex" {
			return "/bin/codex", nil
		}
		return "", errors.New("no")
	}
	_, raw := r.call("GET", "/api/setup", "")
	if !strings.Contains(raw, `{"harness":"claude","program":""},{"harness":"codex","program":"/bin/codex"}`) || !strings.Contains(raw, `"pending":true`) {
		t.Error(raw)
	}
	if status, raw := r.call("POST", "/api/setup/done", ""); status != 204 || pending() {
		t.Error(status, raw)
	}
	r.server.settled.Store(false)
	if pending() {
		t.Error("it is remembered")
	}
	// "sessionbay network" writes the address before anyone was in the browser, and leaves a mark. Without
	// that a file with only the address is of somebody who is through, perhaps since an older version.
	for _, isMarked := range []bool{false, true} {
		if isMarked {
			r.check(appdir.WriteSetupOpen(r.dir, time.Now()))
		}
		for text, isNew := range map[string]bool{"listen: 10.8.0.20:7171\n": true, "listen: 10.8.0.20:7171\npermissions: ask\n": false, "nope: 1\n": false} {
			r.check(os.WriteFile(r.configPath(), []byte(text), 0o600))
			fresh()
			if got := pending(); got != (isMarked && isNew) {
				t.Errorf("with %q, marked %v, it is pending: %v", text, isMarked, got)
			}
		}
	}
	r.check(os.WriteFile(r.configPath(), []byte("listen: 10.8.0.20:7171\n"), 0o600))
	if status, raw := r.call("POST", "/api/setup/done", ""); status != 204 {
		t.Error(status, raw)
	}
	if r.server.settled.Store(false); pending() {
		t.Error("it is done, whatever the mark says")
	}
	r.check(os.Remove(r.configPath()))
	fresh()
	r.add("a")
	if pending() {
		t.Error("an install with a session")
	}
}

type fakeHooks struct {
	asked   []string
	missing []store.Harness
	err     error
}

func (f *fakeHooks) Status(context.Context) []hooks.Status {
	return []hooks.Status{{Harness: "codex", Path: "/h", State: hooks.StateUnapproved, Plan: []string{"approve x"}}}
}
func (f *fakeHooks) Missing() []store.Harness { return f.missing }
func (f *fakeHooks) Install(_ context.Context, plan []string) error {
	f.asked = append(f.asked, "install "+strings.Join(plan, "+"))
	return f.err
}
func (f *fakeHooks) Approve(_ context.Context, plan []string) error {
	f.asked = append(f.asked, "approve "+strings.Join(plan, "+"))
	return f.err
}

func TestHooksAreChangedOnlyAsShown(t *testing.T) {
	r := newRig(t)
	fake := &fakeHooks{}
	r.server.cfg.HookSetup = fake
	const item = `{"items":[{"harness":"codex","path":"/h","state":"unapproved","plan":["approve x"]}]}`
	r.golden("GET", "/api/hooks", "", 200, item)
	r.golden("POST", "/api/hooks/install", `{"plan":["a","b"]}`, 200, item)
	r.golden("POST", "/api/hooks/approve", `{"plan":["c"]}`, 200, item)
	if status, _ := r.call("POST", "/api/hooks/install", `{}`); status != 400 {
		t.Error(status)
	}
	fake.err = hooks.ErrPlan
	if status, raw := r.call("POST", "/api/hooks/approve", `{"plan":["c"]}`); status != 409 || !strings.Contains(raw, "hooks_changed") {
		t.Error(status, raw)
	}
	if !slices.Equal(fake.asked, []string{"install a+b", "approve c", "approve c"}) {
		t.Error(fake.asked)
	}
}
