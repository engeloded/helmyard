package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/remote"
)

const yard = "https://example.com" // the name in the certificate of a test server

// proxied puts an https proxy in front of the rig, to which every address that is checked leads.
func (r *rig) proxied(change func(*httputil.ProxyRequest)) {
	r.t.Helper()
	to, err := url.Parse(r.http.URL)
	r.check(err)
	r.reachedAt(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(to)
		p.Out.Host = p.In.Host
		if change != nil {
			change(p)
		}
	}})
}

func (r *rig) reachedAt(h http.Handler) {
	r.t.Helper()
	server := httptest.NewTLSServer(h)
	r.t.Cleanup(server.Close)
	r.server.addressVia = func(t *http.Transport) {
		t.TLSClientConfig = &tls.Config{RootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
		t.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
	}
}

func (r *rig) refuses(method, path, body, reason string, change ...func(*http.Request)) {
	r.t.Helper()
	before, _ := os.ReadFile(filepath.Join(r.dir, remote.RecordFile))
	status, raw := r.change(method, path, body, change...)
	if status != 409 || !strings.Contains(raw, `"reason":"`+reason+`"`) {
		r.t.Errorf("%s %s: %d %s, not %s", method, body, status, raw, reason)
	}
	if after, _ := os.ReadFile(filepath.Join(r.dir, remote.RecordFile)); string(after) != string(before) || r.service.restarted != 0 {
		r.t.Errorf("%s %s: refused, and the record is %s, restarts %d", method, body, after, r.service.restarted)
	}
}

func (r *rig) remoteStatus() (out RemoteStatus) {
	r.t.Helper()
	r.readInto("/api/remote", &out)
	return out
}

func TestAnAddressIsCheckedSavedAndRemoved(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	if got := r.remoteStatus(); got.Origin != "" || got.Problem != "" || !got.InForce || !got.Restart.Available ||
		!slices.Equal(got.Ways, []remote.Way{remote.Other}) || !slices.Equal(got.Origins, []string{"https://tunnel.example"}) {
		t.Fatalf("%+v", got)
	}
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":" https://Example.com:443/ "}`); status != 202 || !strings.Contains(raw, `"restarting":true`) {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Unproven || got.Origin != yard || got.Way != remote.Other || got.InForce || slices.Contains(got.Origins, yard) || r.service.restarted != 1 {
		t.Fatalf("%+v, restarts %d", got, r.service.restarted)
	}
	r.server.cfg.Remote = r.server.recordNow() // as the next start does
	r.server.releaseRestart()
	if got := r.remoteStatus(); !got.InForce || !slices.Equal(got.Origins, []string{"https://tunnel.example", yard}) {
		t.Fatalf("%+v", got)
	}
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 200 || !strings.Contains(raw, `"restarting":false`) || r.service.restarted != 1 {
		t.Errorf("the same again: %d %s", status, raw)
	}
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 202 || r.service.restarted != 2 {
		t.Errorf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Origin != "" || got.InForce {
		t.Errorf("%+v", got)
	}
}

func TestAnAddressThatIsRefused(t *testing.T) {
	r := newRig(t)
	put := func(anyway string) string { return `{"way":"other","origin":"` + yard + `","anyway":` + anyway + `}` }
	for _, body := range []string{
		`{}`, `{"way":"other"}`, `{"way":"other","origin":"http://example.com"}`, `{"way":"other","origin":"https://example.com/x"}`,
		`{"way":"other","origin":"https://localhost"}`, `{"way":"tailscale","origin":"https://example.com"}`, `{"origin":"https://example.com"}`,
	} {
		if status, raw := r.call("PUT", "/api/remote", body); status != 400 {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	r.proxied(func(p *httputil.ProxyRequest) { p.Out.Host = p.Out.URL.Host })
	r.refuses("PUT", "/api/remote", put("true"), "host_changed")
	r.reachedAt(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "a page with a word") }))
	r.refuses("PUT", "/api/remote", put("true"), "something_else")
	other := newRig(t)
	r.reachedAt(other.server.Handler())
	r.refuses("PUT", "/api/remote", put("true"), "something_else")

	r.reachedAt(http.RedirectHandler("https://sign-in.example", http.StatusFound))
	r.refuses("PUT", "/api/remote", put("false"), "sign_in")
	r.service.absent = errors.New("the daemon does not run as a service")
	if status, raw := r.call("PUT", "/api/remote", put("true")); status != 200 || !strings.Contains(raw, "sessionbay serve") || r.service.restarted != 0 {
		t.Errorf("saved anyway, by hand: %d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Origin != yard || got.InForce || got.Restart.How == "" || !got.Unproven {
		t.Errorf("%+v", got)
	}
}

func TestNothingIsSavedThatTheNextStartCannotTake(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	put := `{"way":"other","origin":"` + yard + `"}`
	before, err := os.ReadFile(r.configPath())
	r.check(err)
	r.check(os.WriteFile(r.configPath(), []byte("nope: 1\n"), 0o600))
	r.refuses("PUT", "/api/remote", put, "invalid_config")
	r.check(os.WriteFile(r.configPath(), before, 0o600))

	path := filepath.Join(r.dir, remote.RecordFile)
	r.check(os.WriteFile(path, []byte(`{"version":9}`), 0o600))
	r.refuses("PUT", "/api/remote", put, "newer_record")
	r.refuses("DELETE", "/api/remote?leave=true", "", "newer_record")
	if got := r.remoteStatus(); got.Problem == "" || got.Origin != "" || !got.Newer {
		t.Errorf("%+v", got)
	}
	r.check(os.WriteFile(path, []byte(`{`), 0o600))
	r.refuses("PUT", "/api/remote", put, "broken_record")
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 200 {
		t.Errorf("a broken one is removed: %d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Problem != "" {
		t.Errorf("%+v", got)
	}

	r.server.editorJob.mu.Lock()
	r.server.editorJob.running = true
	r.server.editorJob.mu.Unlock()
	r.refuses("PUT", "/api/remote", put, "editor_busy")
}

// A page must not take away the address that it is open at without a word.
func TestThePageKeepsItsOwnAddress(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	r.inForce("https://old.example")
	cookie := r.login()
	there := at(cookie, "https://old.example")
	put := `{"way":"other","origin":"` + yard + `"`
	r.refuses("DELETE", "/api/remote", "", "own_address", there)
	r.refuses("DELETE", "/api/remote?leave=1", "", "own_address", there)
	r.refuses("PUT", "/api/remote", put+"}", "own_address", there)
	// Neither may the settings, which do not know the record's address.
	config, _ := r.json("GET", "/api/config", nil, 200)
	if config.RemoteOrigin != "https://old.example" {
		t.Errorf("%q", config.RemoteOrigin)
	}
	save, err := json.Marshal(map[string]string{"text": config.Text + "shell: [sh]\n", "revision": config.Revision})
	r.check(err)
	if status, raw := r.call("PUT", "/api/config", string(save), there); status != 200 {
		t.Errorf("a page at the record's address saves the settings: %d %s", status, raw)
	}
	r.refuses("DELETE", "/api/remote", "", "own_address", there)
	if status, raw := r.call("DELETE", "/api/remote?leave=true", "", there); status != 202 || r.service.restarted != 1 {
		t.Errorf("%d %s", status, raw)
	}
	r.server.releaseRestart() // as the next start does
	r.check(remote.Save(r.dir, remote.Record{Way: remote.Other, Origin: "https://old.example"}))
	if status, raw := r.call("DELETE", "/api/remote", "", browser(cookie, with("Origin", r.page))); status != 202 {
		t.Errorf("from this machine: %d %s", status, raw)
	}
}

// Nothing of the daemon is open at an address that is only being checked, but the answer to the check.
func TestTheDoorOfACheck(t *testing.T) {
	r := newRig(t)
	ask := func(host, path string) (int, string) {
		return r.call("GET", path, "", noToken, func(q *http.Request) { q.Host = host })
	}
	var path string
	r.reachedAt(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		path = q.URL.Path
		for _, c := range [][2]string{
			{"example.com", "/api/healthz"}, {"example.com", "/"}, {"example.com", "/api/sessions"}, {"example.com", remote.CheckPath + "x"},
			{"example.com", path + "/"}, {"evil.example", path}, {"example.com:8443", path},
		} {
			if status, raw := ask(c[0], c[1]); status != 403 {
				t.Errorf("%s%s during the check: %d %s", c[0], c[1], status, raw)
			}
		}
		if status, raw := ask("127.0.0.1", path); status != 401 {
			t.Errorf("with a loopback's name: %d %s", status, raw)
		}
		if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"https://b.example"}`); status != 409 || !strings.Contains(raw, "check_runs") {
			t.Errorf("a second check: %d %s", status, raw)
		}
		status, raw := ask("example.com", path)
		if status != 200 || len(raw) != 64 {
			t.Errorf("the check itself: %d %q", status, raw)
		}
		_, _ = io.WriteString(w, raw)
	}))
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	if status, _ := ask("example.com", path); status != 403 {
		t.Errorf("after the check: %d", status)
	}
}

// The address stays after a logout, so nobody who was logged out may still set one.
func TestAChangeEndsWithItsLogin(t *testing.T) {
	const (
		plain = `{"way":"other","origin":"` + yard + `","leave":true}`
		put   = `{"way":"other","origin":"` + yard + `","anyway":true,"leave":true}`
	)
	for name, end := range map[string]func(r *rig, id string){
		"ended from the list": func(r *rig, id string) { r.call("DELETE", "/api/logins/"+id, "") },
		"all ended":           func(r *rig, _ string) { r.call("DELETE", "/api/logins", "") },
		"stopping":            func(r *rig, _ string) { go r.server.Stop() },
	} {
		r := newRig(t)
		own := browser(r.loginAs("one"), with("Origin", r.page))
		id := r.devices()[0].ID
		r.reachedAt(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
			end(r, id)
			select {
			case <-q.Context().Done(): // the check is given up at once
			case <-time.After(5 * time.Second):
				t.Errorf("%s: the check goes on", name)
			}
		}))
		if status, raw := r.call("PUT", "/api/remote", plain, own); status != 401 && status != 503 { // not that the check failed
			t.Errorf("%s: %d %s", name, status, raw)
		}
		if _, err := os.Stat(filepath.Join(r.dir, remote.RecordFile)); err == nil || r.service.restarted != 0 {
			t.Errorf("%s: written, restarts %d", name, r.service.restarted)
		}
	}
	// After the check, too: here the login ends while the service is asked.
	r := newRig(t)
	r.proxied(nil)
	own := browser(r.loginAs("one"), with("Origin", r.page))
	r.service.asked = func() { r.call("DELETE", "/api/logins", "") }
	if status, raw := r.call("PUT", "/api/remote", put, own); status != 401 || r.service.restarted != 0 {
		t.Errorf("%d %s", status, raw)
	}
	if _, err := os.Stat(filepath.Join(r.dir, remote.RecordFile)); err == nil {
		t.Error("written")
	}
}

// systemd can stop the daemon before the command that asked for it has ended.
func TestTheRestartIsNotCutOffByItself(t *testing.T) {
	for name, change := range map[string][3]string{"set": {"PUT", "/api/remote", `{"way":"other","origin":"` + yard + `"}`}, "removed": {"DELETE", "/api/remote", ""}} {
		r := newRig(t)
		r.proxied(nil)
		if name == "removed" {
			r.check(remote.Save(r.dir, remote.Record{Way: remote.Other, Origin: yard}))
			r.server.cfg.Remote = r.server.recordNow()
		}
		r.service.during = func(ctx context.Context) error {
			r.server.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
				return nil
			}
		}
		if status, raw := r.call(change[0], change[1], change[2]); status != 202 {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		if got := r.server.recordNow(); (got != nil) != (name == "set") {
			t.Errorf("%s: %+v is recorded", name, got)
		}
	}
}

// systemctl can hang, and logins and the configuration wait for the change.
func TestTheRestartHasALimit(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	r.service.during = func(ctx context.Context) error {
		until, limited := ctx.Deadline()
		if left := time.Until(until); !limited || left > serviceTimeout {
			t.Errorf("limited: %v, %s", limited, left)
		}
		return nil
	}
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
}

// Without a restart the old record comes back. When that fails too, nobody is told that nothing changed.
func TestAChangeThatCannotBePutBackIsSaid(t *testing.T) {
	r := newRig(t)
	r.check(remote.Save(r.dir, remote.Record{Way: remote.Other, Origin: yard}))
	r.server.cfg.Remote = r.server.recordNow()
	r.service.during = func(context.Context) error {
		r.check(os.Mkdir(filepath.Join(r.dir, remote.RecordFile), 0o700)) // in the way of the old one
		return errors.New("no restart")
	}
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 500 || !strings.Contains(raw, `"half_done"`) || !strings.Contains(raw, "after the next start") {
		t.Errorf("%d %s", status, raw)
	}
}

// A record that cannot be read is gone after its removal, whether the restart works or not.
func TestABrokenRecordIsNotSaidToBeBack(t *testing.T) {
	r := newRig(t)
	r.inForce("https://old.example")
	r.check(os.WriteFile(filepath.Join(r.dir, remote.RecordFile), []byte("{broken"), 0o600))
	r.service.broken = errors.New("no restart")
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 500 || !strings.Contains(raw, `"half_done"`) {
		t.Errorf("%d %s", status, raw)
	}
}

// Whoever logs a browser out knows after it what that browser had changed, and that no more will come.
func TestALogoutWaitsForAChangeThatIsBeingWritten(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	own := browser(r.loginAs("one"), with("Origin", r.page))
	out := make(chan struct{})
	r.service.during = func(context.Context) error {
		go func() { defer close(out); r.call("DELETE", "/api/logins", "") }()
		select {
		case <-out:
			t.Error("the logout did not wait")
		case <-time.After(100 * time.Millisecond):
		}
		return nil
	}
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`","leave":true}`, own); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	<-out
}

// Nobody pushes out the code of another.
func TestTheCodesOfOneMakerLeaveTheOthers(t *testing.T) {
	r := newRig(t)
	own := browser(r.loginAs("one"), with("Origin", r.page))
	first := r.code()
	var made []string
	for range maxCodes + 1 {
		_, raw := r.call("POST", "/api/login/code", `{"origin":"https://tunnel.example"}`, own)
		var got struct{ Code string }
		r.check(json.Unmarshal([]byte(raw), &got))
		made = append(made, got.Code)
	}
	for text, want := range map[string]int{first: 204, made[0]: 401, made[1]: 204, made[maxCodes]: 204} {
		if res := r.try(text, r.page); res.StatusCode != want {
			t.Errorf("%d, not %d", res.StatusCode, want)
		}
	}
}

func TestACodeFromABrowser(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	own := browser(cookie, with("Origin", r.page))
	for body, want := range map[string]int{
		``: 403, `{}`: 403, `{"origin":""}`: 403, `{"origin":"https://evil.example"}`: 400, `{"origin":"` + r.page + `"}`: 400,
		`{"origin":"https://tunnel.example/x"}`: 400, `{"origin":"http://tunnel.example"}`: 400,
	} {
		if status, raw := r.call("POST", "/api/login/code", body, own); status != want || strings.Contains(raw, "code=") {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if status, _ := r.call("POST", "/api/login/code", `{"origin":"https://tunnel.example"}`, browser(cookie, with("Origin", "https://evil.example"))); status != 403 && status != 401 {
		t.Errorf("another site: %d", status)
	}
	type made struct {
		Code    string
		Links   []string
		Squares []string
	}
	ask := func(change ...func(*http.Request)) (got made) {
		status, raw := r.call("POST", "/api/login/code", `{"origin":"https://Tunnel.example"}`, change...)
		if err := json.Unmarshal([]byte(raw), &got); err != nil || status != 200 {
			t.Fatalf("%d %s", status, raw)
		}
		return got
	}
	got := ask(own)
	if len(got.Links) != 1 || got.Links[0] != "https://tunnel.example/login#code="+got.Code || len(got.Squares) < 21 || len(got.Squares[0]) != len(got.Squares) {
		t.Fatalf("%+v", got)
	}
	if res := r.try(got.Code, r.page); res.StatusCode != 204 {
		t.Errorf("%d", res.StatusCode)
	}
	if got := ask(); len(got.Squares) == 0 {
		t.Errorf("the command line: %+v", got)
	}
}

// What a login made must not outlive it, or ending a stolen one would not help.
func TestACodeEndsWithTheLoginThatMadeIt(t *testing.T) {
	for name, end := range map[string]func(r *rig, id string, own func(*http.Request)){
		"ended from the list": func(r *rig, id string, _ func(*http.Request)) {
			if status, raw := r.call("DELETE", "/api/logins/"+id, ""); status != 204 {
				t.Errorf("%d %s", status, raw)
			}
		},
		"logged out": func(r *rig, _ string, own func(*http.Request)) {
			if status, raw := r.call("DELETE", "/api/login", "", own); status != 204 {
				t.Errorf("%d %s", status, raw)
			}
		},
		"all ended": func(r *rig, _ string, _ func(*http.Request)) { r.call("DELETE", "/api/logins", "") },
	} {
		r := newRig(t)
		cookie := r.loginAs("one")
		id := r.devices()[0].ID
		own := browser(cookie, with("Origin", r.page))
		status, raw := r.call("POST", "/api/login/code", `{"origin":"https://tunnel.example"}`, own)
		var got struct{ Code string }
		if err := json.Unmarshal([]byte(raw), &got); err != nil || status != 200 {
			t.Fatalf("%d %s", status, raw)
		}
		end(r, id, own)
		if res := r.try(got.Code, r.page); res.StatusCode != 401 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
		if left := r.devices(); len(left) != 0 {
			t.Errorf("%s: %+v", name, left)
		}
		if res := r.try(r.code(), r.page); res.StatusCode != 204 {
			t.Errorf("%s: a code of the command line: %d", name, res.StatusCode)
		}
	}
}

func TestAnotherSessionBayHasNothingToDoWithTheRemoteAccess(t *testing.T) {
	r := newRig(t)
	in, _ := r.connectPeer()
	for _, route := range []string{"GET /api/remote", "PUT /api/remote", "DELETE /api/remote", "GET /api/remote/tailscale", "DELETE /api/remote/leftovers", "POST /api/login/code"} {
		method, path, _ := strings.Cut(route, " ")
		if status, raw := r.call(method, path, `{"origin":"https://tunnel.example"}`, asPeer(in.Secret)); status != 403 {
			t.Errorf("%s: %d %s", route, status, raw)
		}
	}
}

// inForce has the daemon run with this record, as one that was started with it.
func (r *rig) inForce(origin string) {
	r.t.Helper()
	r.check(remote.Save(r.dir, remote.Record{Way: remote.Other, Origin: origin}))
	r.server.cfg.Remote = r.server.recordNow()
	guarded, err := New(r.server.cfg)
	r.check(err)
	guarded.addressVia, guarded.codes.now, guarded.now = r.server.addressVia, r.now, r.now
	r.server = guarded
	r.http.Config.Handler = guarded.Handler()
}

// at is a logged-in page that is open at this address.
func at(cookie *http.Cookie, origin string) func(*http.Request) {
	return browser(cookie, func(q *http.Request) { q.Host = strings.TrimPrefix(origin, "https://") }, with("Origin", origin))
}

func withoutOtherAddresses(config string) string {
	return strings.Replace(config, `allowed_origins: ["https://Tunnel.example"]`, "", 1)
}

func TestTheRecordedAddressGetsLinks(t *testing.T) {
	sent := make(chan string, 1)
	ntfy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
		raw, _ := io.ReadAll(q.Body)
		sent <- string(raw)
	}))
	defer ntfy.Close()
	text := "alerts:\n  ntfy:\n    enabled: true\n    server: " + ntfy.URL + "\n    topic: t\n"
	r := newRigWith(t, func(c string) string { return withoutOtherAddresses(c) + text })
	r.inForce(yard)
	if status, raw := r.call("POST", "/api/login/code", ""); status != 200 || !strings.Contains(raw, yard+"/login#code=") {
		t.Errorf("sessionbay login: %d %s", status, raw)
	}
	for name, body := range map[string]string{"in force": `{}`, "not saved yet": `{"text":` + quoted(text) + `}`} {
		if status, raw := r.call("POST", "/api/ntfy/test", body); status != 204 {
			t.Fatalf("%s: %d %s", name, status, raw)
		}
		if got := <-sent; !strings.Contains(got, `"click":"`+yard+`"`) {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// The settings are checked against the record that the next start reads, not the one in force.
func TestTheSettingsKnowThatTheAddressGoesAway(t *testing.T) {
	r := newRig(t)
	r.inForce("https://old.example")
	cookie := r.login()
	r.check(remote.Remove(r.dir))
	config, _ := r.json("GET", "/api/config", nil, 200)
	save, err := json.Marshal(map[string]string{"text": config.Text + "shell: [sh]\n", "revision": config.Revision})
	r.check(err)
	r.refuses("PUT", "/api/config", string(save), "origin_not_allowed", at(cookie, "https://old.example"))
}

func TestAChangeThatCannotRestartIsUndone(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	r.inForce("https://old.example")
	r.service.broken = errors.New("no restart")
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 500 || !strings.Contains(raw, `"no_restart"`) || r.service.restarted != 1 {
		t.Errorf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Origin != "https://old.example" || !got.InForce {
		t.Errorf("%+v", got)
	}
}

func TestARemovalWithAListenAddressThatIsTaken(t *testing.T) {
	r := newRig(t)
	r.inForce("https://old.example")
	r.server.cfg.CanListen = func(string) error { return errors.New("taken") }
	text, err := os.ReadFile(r.configPath())
	r.check(err)
	r.check(os.WriteFile(r.configPath(), append(text, "listen: 127.0.0.1:7999\n"...), 0o600))
	r.refuses("DELETE", "/api/remote", "", "listen_not_free")
}

// A change that needs no restart does not wait for the editor.
func TestTheRecordInForceIsSavedWhileTheEditorIsInstalled(t *testing.T) {
	r := newRig(t)
	r.proxied(nil)
	r.inForce(yard)
	r.server.editorJob.mu.Lock()
	r.server.editorJob.running = true
	r.server.editorJob.mu.Unlock()
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 200 {
		t.Errorf("%d %s", status, raw)
	}
}

// An address that allowed_origins lists too stays, so its page loses nothing.
func TestAnAddressInBothPlacesIsRemovedFromItsOwnPage(t *testing.T) {
	r := newRig(t)
	r.inForce("https://tunnel.example")
	cookie := r.login()
	if status, raw := r.call("DELETE", "/api/remote", "", at(cookie, "https://tunnel.example")); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
}

func TestTheConnectedServersAreCounted(t *testing.T) {
	r, _ := newHubRig(t, func(http.ResponseWriter, *http.Request) {})
	if got := r.remoteStatus(); got.ConnectedServers != 1 {
		t.Errorf("%+v", got)
	}
}
