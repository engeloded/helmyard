package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

const (
	ownOrigin  = "https://tunnel.example" // one of testConfig's allowed_origins
	netOrigin  = "https://example.com:7443"
	plainPlace = "0.0.0.0:7171"
)

var (
	overLoopback = &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 7171}
	overNetwork  = &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 7171}
)

// arriving is a request as it comes in at local, with the Host and Origin that it names.
func arriving(h http.Handler, method, path, body, host string, local net.Addr, change ...func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
	for _, c := range change {
		c(req)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// loggedInAt is the cookie of a browser that logged in at that address.
func (r *rig) loggedInAt(host, origin string, local net.Addr) func(*http.Request) {
	r.t.Helper()
	res := arriving(r.server.Handler(), "POST", "/api/login", `{"code":"`+r.code()+`"}`, host, local, with("Origin", origin))
	if res.Code != 204 || len(res.Result().Cookies()) != 1 {
		r.t.Fatalf("login at %s: %d %s", host, res.Code, res.Body)
	}
	return cookied(res.Result().Cookies()[0])
}

// openListenOf is what a page is told there, and whether the field is left out of the answer altogether.
func (r *rig) openListenOf(res *httptest.ResponseRecorder) (string, bool) {
	r.t.Helper()
	var out map[string]any
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil {
		r.t.Fatalf("%d %s", res.Code, res.Body)
	}
	got, has := out["open_listen"].(string)
	return got, !has
}

// runsWith has the daemon run with that record, which is saved as well.
func (r *rig) runsWith(record remote.Record) {
	r.t.Helper()
	r.check(remote.Save(r.dir, record))
	record.Version = 1
	r.server.cfg.Remote = &record
}

func TestOpenListenIsOfferedAtTheAddress(t *testing.T) {
	other := remote.Record{Way: remote.Other, Origin: ownOrigin}
	for name, c := range map[string]struct {
		listen string
		record remote.Record
		host   string
		local  net.Addr
	}{
		"an own proxy on this computer":        {plainPlace, other, "tunnel.example", overLoopback},
		"the host in other letters":            {plainPlace, other, "Tunnel.Example", overLoopback},
		"every address of both kinds":          {"[::]:7171", other, "tunnel.example", overLoopback},
		"one address with a proxy on loopback": {"192.0.2.7:7171", other, "tunnel.example", overLoopback},
		"a proxy over the loopback of v6":      {plainPlace, other, "tunnel.example", &net.TCPAddr{IP: net.IPv6loopback, Port: 7171}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRigWith(t, func(config string) string {
				return strings.Replace(config, `["https://Tunnel.example"]`, `["https://Tunnel.example", "`+netOrigin+`"]`, 1)
			})
			r.server.cfg.Listen = c.listen
			r.runsWith(c.record)
			cookie := r.loggedInAt(c.host, c.record.Origin, c.local)
			if got, _ := r.openListenOf(arriving(r.server.Handler(), "GET", "/api/remote", "", c.host, c.local, cookie)); got != c.listen {
				t.Errorf("%q, not %q", got, c.listen)
			}
		})
	}
}

func TestOpenListenThroughCloudflare(t *testing.T) {
	r, team := tunnelRig(t, func(c *Config) { c.Listen = plainPlace })
	// The record that the daemon runs with, made whole as a setup writes it.
	r.server.cfg.Remote.Cloudflare.Tunnel = cloudflared.Tunnel{ID: "11111111-2222-3333-4444-555555555555", Name: "sessionbay-0a1b2c3d", Host: "yard.example.com"}
	r.check(remote.Save(r.dir, *r.server.cfg.Remote))
	cookie := r.loginThrough(team)
	ask := func() (string, bool) {
		socket := &net.UnixAddr{Name: "tunnel.sock", Net: "unix"}
		req := r.through(team, cookied(cookie))
		return r.openListenOf(arriving(r.server.TunnelHandler(), "GET", "/api/remote", "", "yard.example.com", socket, req))
	}
	if got, _ := ask(); got != plainPlace {
		t.Errorf("%q", got)
	}
	r.server.tunnelWatch.bareAt = r.now()
	if got, none := ask(); !none {
		t.Errorf("with a warning: %q", got)
	}
	r.server.tunnelWatch.bareAt = time.Time{}
	r.server.cfg.Listen = "127.0.0.1:7171"
	if got, none := ask(); !none {
		t.Errorf("on a loopback: %q", got)
	}
}

func TestOpenListenIsLeftOut(t *testing.T) {
	record := remote.Record{Way: remote.Other, Origin: ownOrigin}
	for name, c := range map[string]struct {
		change       func(r *rig)
		host, origin string
		local        net.Addr
	}{
		"something else says where to listen": {change: func(r *rig) { r.server.cfg.ListenBy = "--addr" }},
		"listens on 127.0.0.1":                {change: func(r *rig) { r.server.cfg.Listen = "127.0.0.1:7171" }},
		"listens on another loopback":         {change: func(r *rig) { r.server.cfg.Listen = "127.0.0.2:7171" }},
		"listens on ::1":                      {change: func(r *rig) { r.server.cfg.Listen = "[::1]:7171" }},
		"no address set up": {change: func(r *rig) {
			r.check(remote.Remove(r.dir))
			r.server.cfg.Remote = nil
		}},
		"saved and not in force": {change: func(r *rig) { r.server.cfg.Remote = nil }},
		// The next start reads no record, and the address would be gone with the plain one.
		"removed but still in force":   {change: func(r *rig) { r.check(remote.Remove(r.dir)) }},
		"another one saved since":      {change: func(r *rig) { r.check(remote.Save(r.dir, remote.Record{Way: remote.Other, Origin: netOrigin})) }},
		"by the name of this computer": {host: testHost + ":7171", origin: "http://" + testHost + ":7171"},
		"by the network address":       {host: "192.0.2.7:7171", origin: "http://192.0.2.7:7171", local: overNetwork},
		"the host with another port":   {change: func(r *rig) { r.runsWith(remote.Record{Way: remote.Other, Origin: netOrigin}) }},
		"a proxy on another computer":  {local: overNetwork},
		// Debian gives the machine's own name such an address. 0.0.0.0 answers there, 127.0.0.1 does not.
		"a proxy at another loopback": {local: &net.TCPAddr{IP: net.ParseIP("127.0.1.1"), Port: 7171}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRigWith(t, func(config string) string {
				return strings.Replace(config, `["https://Tunnel.example"]`, `["https://Tunnel.example", "`+netOrigin+`", "https://example.com"]`, 1)
			})
			r.server.cfg.Listen = plainPlace
			r.runsWith(record)
			host, origin, local := c.host, c.origin, c.local
			if host == "" {
				host, origin = "tunnel.example", ownOrigin
				if name == "the host with another port" {
					host, origin = "example.com", "https://example.com"
				}
			}
			if local == nil {
				local = overLoopback
			}
			cookie := r.loggedInAt(host, origin, local)
			if c.change != nil {
				c.change(r)
			}
			if got, none := r.openListenOf(arriving(r.server.Handler(), "GET", "/api/remote", "", host, local, cookie)); !none {
				t.Errorf("offered: %q", got)
			}
		})
	}
}

// An address of Tailscale is closed after a restart until Tailscale itself has said the entry and the name of the
// machine. So it is the only address only while the last look heard both from it.
func TestOpenListenWithTailscale(t *testing.T) {
	r := newRigWith(t, func(config string) string {
		return strings.Replace(config, `["https://Tunnel.example"]`, `["https://Tunnel.example", "`+netOrigin+`"]`, 1)
	})
	fake := tailscaletest.New(t)
	fake.Rename("example.com")
	fake.Write("at-7443", target)
	fake.Write("name-7443", "example.com")
	r.server.cfg.Listen = plainPlace
	r.runsWith(remote.Record{Way: remote.Tailscale, Origin: netOrigin, Tailscale: &remote.Served{Place: place7443}})
	cookie := r.loggedInAt("example.com:7443", netOrigin, overLoopback)
	offered := func() string {
		res := arriving(r.server.Handler(), "GET", "/api/remote", "", "example.com:7443", overLoopback, cookie)
		if res.Code == 403 { // the address is shut, so nothing is offered there
			return ""
		}
		got, _ := r.openListenOf(res)
		return got
	}
	if got := offered(); got != "" {
		t.Errorf("without a look: %q", got)
	}
	r.server.cfg.Tailscale = fake.Program()
	if got := offered(); got != plainPlace {
		t.Fatalf("after the first look: %q", got)
	}
	up, err := os.ReadFile(filepath.Join(fake.Dir(), "status"))
	r.check(err)
	for name, c := range map[string]struct {
		file, text string
		answers    bool // the look is taken for one that went well, by the name from before
	}{
		"status fails":          {"status", "no answer", true},
		"status gives no name":  {"status", `{"BackendState":"Running","Self":{"DNSName":""}}`, true},
		"serve status fails":    {"serve", "no answer", false},
		"the entry is not ours": {"at-7443", "http://127.0.0.1:1", true},
	} {
		fake.Write(c.file, c.text)
		if err := r.server.WatchRemote(context.Background()); (err == nil) != c.answers {
			t.Errorf("%s: %v", name, err)
		}
		// The watch goes on as before: an address is not shut for a name that it remembers.
		if shut := r.server.isShutNow(); shut != (c.file == "at-7443") {
			t.Errorf("%s: shut %v", name, shut)
		}
		if got := offered(); got != "" {
			t.Errorf("%s: offered %q", name, got)
		}
		fake.Write("status", string(up))
		_ = os.Remove(filepath.Join(fake.Dir(), "serve"))
		fake.Write("at-7443", target)
		r.check(r.server.WatchRemote(context.Background()))
		if got := offered(); got != plainPlace {
			t.Errorf("%s, and well again: %q", name, got)
		}
	}
}
