package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

// The certificate of a test server is for example.com, so the machine has that name.
const (
	tailOrigin = "https://example.com:7443"
	putTail    = `{"way":"tailscale","port":7443}`
	target     = "http://127.0.0.1:" + testPort
)

func tailscaleRig(t *testing.T) (*rig, *tailscaletest.Fake) {
	r := newRig(t)
	fake := tailscaletest.New(t)
	fake.Rename("example.com")
	r.server.cfg.Tailscale = fake.Program()
	r.proxied(nil)
	certificateWait = 0
	t.Cleanup(func() { certificateWait = 45 * time.Second })
	return r, fake
}

var place7443 = tailscale.Place{Name: "example.com", Port: 7443, To: testPort}

// saving is the body that saves a configuration over the one there is.
func (r *rig) saving(text string) string {
	r.t.Helper()
	var file struct{ Revision string }
	r.readInto("/api/config", &file)
	out, err := json.Marshal(map[string]string{"text": text, "revision": file.Revision})
	r.check(err)
	return string(out)
}

// movedTo has the daemon at another port, as after a restart by hand with a changed configuration.
func (r *rig) movedTo(port string) {
	r.t.Helper()
	text, err := os.ReadFile(r.configPath())
	r.check(err)
	r.check(os.WriteFile(r.configPath(), append(text, "listen: 127.0.0.1:"+port+"\n"...), 0o600))
	r.server.cfg.Port, r.server.cfg.Config.Listen = port, "127.0.0.1:"+port
}

// change is a call that waits until what the change takes away is gone. The answer comes before.
func (r *rig) change(method, path, body string, change ...func(*http.Request)) (int, string) {
	r.t.Helper()
	status, raw := r.call(method, path, body, change...)
	r.settled()
	return status, raw
}

func (r *rig) settled() {
	r.t.Helper()
	eventually(r.t, "the end of the change", func() bool { return !r.server.remoteBusy.Load() })
}

// restarted has the daemon run as after a restart.
func (r *rig) restarted() {
	r.t.Helper()
	r.server.cfg.Remote = r.server.recordNow()
	next, err := New(r.server.cfg)
	r.check(err)
	next.addressVia, next.codes.now, next.now = r.server.addressVia, r.now, r.now
	r.server = next
	r.http.Config.Handler = next.Handler()
}

func (r *rig) nothingLeft(what string, fake *tailscaletest.Fake, port string) {
	r.t.Helper()
	if fake.At(port) != "" {
		r.t.Errorf("%s: still served at %s", what, port)
	}
	if places, err := remote.ToUndo(r.dir); len(places) != 0 || err != nil {
		r.t.Errorf("%s: %v left on the list, %v", what, places, err)
	}
}

func TestTailscaleIsSetUpChangedAndRemoved(t *testing.T) {
	r, fake := tailscaleRig(t)
	var said TailscaleStatus
	r.readInto("/api/remote/tailscale", &said)
	if said.State != tailscale.Ready || len(said.Ports) != 2 || said.Ports[0] != (TailscalePort{7443, tailOrigin, tailscale.None}) || said.Ports[1].Origin != "https://example.com" {
		t.Fatalf("%+v", said)
	}
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 || fake.At("7443") != target {
		t.Fatalf("%d %s, served %q", status, raw, fake.At("7443"))
	}
	if got := r.remoteStatus(); got.Way != remote.Tailscale || got.Origin != tailOrigin || got.Unproven || len(got.Leftovers) != 0 {
		t.Fatalf("%+v", got)
	}
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); !got.InForce || got.Warning != "" || !slices.Contains(got.Origins, tailOrigin) {
		t.Fatalf("%+v", got)
	}
	// Another port: the old entry goes, once the new one is recorded.
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":443}`); status != 202 || fake.At("443") != target {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("another port", fake, "7443")
	r.restarted()
	// The same again changes nothing, and SessionBay still knows that it made the entry.
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":443}`); status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("removed", fake, "443")
}

func TestAnotherWayTakesTheEntryAway(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	if status, raw := r.change("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("another way", fake, "7443")
}

func TestTailscaleIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		before func(r *rig, f *tailscaletest.Fake)
		body   string
		reason string
	}{
		"signed out":             {func(_ *rig, f *tailscaletest.Fake) { f.Write("status", `{"BackendState":"NeedsLogin"}`) }, putTail, "tailscale_not_ready"},
		"unclear":                {func(_ *rig, f *tailscaletest.Fake) { f.Write("status", `{}`) }, putTail, "tailscale_not_ready"},
		"not allowed":            {func(_ *rig, f *tailscaletest.Fake) { f.Write("deny", "") }, putTail, "tailscale_denied"},
		"does nothing":           {func(_ *rig, f *tailscaletest.Fake) { f.Write("idle", "") }, putTail, "tailscale_not_ready"},
		"a service of the user":  {func(_ *rig, f *tailscaletest.Fake) { f.Write("at-7443", "http://127.0.0.1:3000") }, putTail, "port_taken"},
		"Funnel":                 {func(_ *rig, f *tailscaletest.Fake) { f.Write("serve", `{"AllowFunnel":{"example.com:7443":true}}`) }, putTail, "funnel"},
		"a broken configuration": {func(r *rig, _ *tailscaletest.Fake) { r.check(os.WriteFile(r.configPath(), []byte("nope: 1\n"), 0o600)) }, putTail, "invalid_config"},
		"a broken record":        {func(r *rig, _ *tailscaletest.Fake) { writeFile(r.t, filepath.Join(r.dir, remote.RecordFile), "{") }, putTail, "broken_record"},
		"a broken list":          {func(r *rig, _ *tailscaletest.Fake) { writeFile(r.t, filepath.Join(r.dir, remote.UndoFile), "{") }, putTail, "leftover"},
		"something else answers": {func(r *rig, _ *tailscaletest.Fake) {
			r.reachedAt(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "a page") }))
		}, `{"way":"tailscale","port":7443,"anyway":true}`, "something_else"},
		"the host is changed": {func(r *rig, _ *tailscaletest.Fake) { r.proxied(func(p *httputil.ProxyRequest) { p.Out.Host = "x" }) }, putTail, "host_changed"},
		"not reached":         {func(r *rig, _ *tailscaletest.Fake) { r.unreachable() }, putTail, "unreachable"},
	} {
		r, fake := tailscaleRig(t)
		c.before(r, fake)
		had := fake.At("7443")
		r.refuses("PUT", "/api/remote", c.body, c.reason)
		if name == "a broken list" {
			continue
		}
		if fake.At("7443") != had {
			t.Errorf("%s: %q is served", name, fake.At("7443"))
		}
		if places, err := remote.ToUndo(r.dir); len(places) != 0 || err != nil {
			t.Errorf("%s: %v %v", name, places, err)
		}
	}
	r, fake := tailscaleRig(t)
	for _, body := range []string{`{"way":"tailscale"}`, `{"way":"tailscale","port":70000}`, `{"way":"tailscale","port":-1}`, `{"way":"tailscale","port":7443,"origin":"https://a.example"}`} {
		if status, raw := r.change("PUT", "/api/remote", body); status != 400 || len(fake.Changes()) != 0 {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	r.server.cfg.Tailscale = nil // not offered: no program is looked for
	for _, route := range []string{"PUT /api/remote", "GET /api/remote/tailscale"} {
		method, path, _ := strings.Cut(route, " ")
		if status, raw := r.call(method, path, map[string]string{"PUT": putTail}[method]); status != 400 {
			t.Errorf("%s: %d %s", route, status, raw)
		}
	}
	if got := r.remoteStatus(); slices.Contains(got.Ways, remote.Tailscale) {
		t.Errorf("%v", got.Ways)
	}
}

func (r *rig) unreachable() {
	r.server.addressVia = func(t *http.Transport) { t.DialContext = nil; t.Proxy = nil; t.DialTLSContext = refuseDial }
}

// Not reached from here, and the user says yes.
func TestTailscaleThatIsNotProven(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.unreachable()
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":7443,"anyway":true}`); status != 202 || fake.At("7443") != target {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); !got.Unproven {
		t.Errorf("%+v", got)
	}
}

// The certificate is made at the first use, so the first try can fail.
func TestTailscaleWaitsForTheCertificate(t *testing.T) {
	r, _ := tailscaleRig(t)
	certificateWait, certificateEvery = 10*time.Second, 10*time.Millisecond
	t.Cleanup(func() { certificateEvery = 2 * time.Second })
	good, tries := r.server.addressVia, 0
	r.server.addressVia = func(tr *http.Transport) {
		if tries++; tries < 3 {
			tr.DialTLSContext = refuseDial
			return
		}
		good(tr)
	}
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 || tries != 3 {
		t.Errorf("%d %s after %d", status, raw, tries)
	}
}

// What the user had before SessionBay is never taken away.
func TestAnEntryOfTheUserStays(t *testing.T) {
	r, fake := tailscaleRig(t)
	fake.Write("at-7443", target)
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 || len(fake.Changes()) != 0 || fake.At("7443") == "" {
		t.Errorf("%d %s, %q", status, raw, fake.Changes())
	}
	// One that became something else since is not ours any more either.
	r, fake = tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Write("at-7443", "http://127.0.0.1:3000")
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 || fake.At("7443") == "" {
		t.Errorf("%d %s", status, raw)
	}
}

// Stopped at any point, the next change or the user's own word takes away what is left.
func TestWhatIsLeft(t *testing.T) {
	r, fake := tailscaleRig(t)
	place := tailscale.Place{Name: "example.com", Port: 7443, To: testPort}
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place})) // stopped after it was served
	fake.Write("at-7443", target)
	if got := r.remoteStatus(); len(got.Leftovers) != 1 || got.Leftovers[0].Origin != tailOrigin || got.Leftovers[0].Command != place.OffCommand() {
		t.Fatalf("%+v", got.Leftovers)
	}
	fake.Write("deny", "")
	r.refuses("DELETE", "/api/remote/leftovers", "", "tailscale_denied")
	if got := r.remoteStatus(); len(got.Leftovers) != 1 {
		t.Errorf("%+v", got.Leftovers)
	}
	fake.Forget("deny")
	if status, raw := r.change("DELETE", "/api/remote/leftovers", ""); status != 204 {
		t.Errorf("%d %s", status, raw)
	}
	r.nothingLeft("cleared", fake, "7443")

	// The way of another address clears it as well.
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place}))
	fake.Write("at-7443", target)
	r.change("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`)
	r.nothingLeft("another change", fake, "7443")

	// Stopped after the record was written: what the record names stays.
	r, fake = tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place}))
	if got := r.remoteStatus(); len(got.Leftovers) != 0 {
		t.Errorf("%+v", got.Leftovers)
	}
	if status, _ := r.change("DELETE", "/api/remote/leftovers", ""); status != 204 || fake.At("7443") == "" {
		t.Errorf("%d, and the entry in use is gone", status)
	}

	// The removal could not do it: the address goes all the same, and the user is told what is left.
	r.restarted()
	fake.Write("deny", "")
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Origin != "" || len(got.Leftovers) != 1 {
		t.Errorf("%+v", got)
	}
	if status, _ := r.change("DELETE", "/api/remote/leftovers?forget=true", ""); status != 204 || len(r.remoteStatus().Leftovers) != 0 {
		t.Errorf("%d", status)
	}
}

func TestASetupOfTailscaleEndsWithItsLogin(t *testing.T) {
	r, fake := tailscaleRig(t)
	own := browser(r.loginAs("one"), with("Origin", r.page))
	r.reachedAt(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { r.call("DELETE", "/api/logins", "") }))
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":7443,"anyway":true}`, own); status != 401 || r.service.restarted != 0 {
		t.Errorf("%d %s", status, raw)
	}
	if record := r.server.recordNow(); record != nil {
		t.Errorf("%+v", record)
	}
	r.nothingLeft("logged out", fake, "7443")
}

// An address that Funnel makes public is closed, to those who are in as well, and opens when that is over.
func TestAPublicAddressIsClosed(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	var told []notifier.Event
	r.server.cfg.Tell = func(ev notifier.Event) { told = append(told, ev) }
	r.restarted()
	there := func(q *http.Request) { q.Host = "example.com:7443" }
	open := func() bool {
		status, _ := r.call("GET", "/", "", noToken, there)
		if elsewhere, _ := r.call("GET", "/", "", noToken); elsewhere != 200 {
			t.Errorf("this machine: %d", elsewhere)
		}
		return status == 200
	}
	if open() {
		t.Error("open before the first look")
	}
	look := func(want bool, wantErr bool) {
		t.Helper()
		if err := r.server.WatchRemote(t.Context()); (err != nil) != wantErr || open() != want {
			t.Errorf("%v, open %v", err, open())
		}
	}
	look(true, false)
	conn := r.dialBrowser(r.login(), "/api/ws", feedProtocol)
	fake.Write("serve", `{"AllowFunnel":{"example.com:7443":true}}`)
	told = nil
	look(false, false)
	ended(t, conn)
	if got := r.remoteStatus(); got.Warning == "" || slices.Contains(got.Origins, tailOrigin) || len(told) != 1 || !strings.Contains(told[0].Title, "public") {
		t.Errorf("%+v, told %+v", got, told)
	}
	if status, _ := r.call("GET", "/", "", noToken, with("Origin", tailOrigin)); status != 403 {
		t.Errorf("a page of the closed address asks another one: %d", status)
	}
	look(false, false) // told once
	fake.Write("serve", "{")
	look(false, true) // not known to be private
	if status, raw := r.call("POST", "/api/remote/look", ""); status != 409 || open() {
		t.Errorf("a look without an answer: %d %s", status, raw)
	}
	fake.Forget("serve")
	if status, raw := r.call("POST", "/api/remote/look", ""); status != 204 || !open() { // the user has put it right
		t.Errorf("a look that is asked for: %d %s", status, raw)
	}
	if len(told) != 1 {
		t.Errorf("%+v", told)
	}
	// An answer that does not come closes nothing that is known to be private.
	fake.Write("serve", "{")
	look(true, true)
	// After a start nothing is known: it can have been public before.
	r.restarted()
	look(false, true)
	if got := r.remoteStatus(); !strings.Contains(got.Warning, "does not answer") || slices.Contains(got.Origins, tailOrigin) || !r.server.RemoteIsUnknown() {
		t.Errorf("%+v", got)
	}
	fake.Forget("serve")
	look(true, false)
	if r.server.RemoteIsUnknown() {
		t.Error("still unknown")
	}
}

// Whoever comes by Funnel can name any host. Tailscale says which requests those are.
func TestNothingComesByFunnel(t *testing.T) {
	r, _ := tailscaleRig(t)
	r.server.cfg.Config.AllowedOrigins = []string{yard}
	r.restarted()
	funnel := func(q *http.Request) { q.Header.Set("Tailscale-Funnel-Request", "?1") }
	get := func(change ...func(*http.Request)) int {
		status, _ := r.call("GET", "/", "", append(change, noToken)...)
		return status
	}
	host := func(name string) func(*http.Request) { return func(q *http.Request) { q.Host = name } }
	other := strings.TrimPrefix(yard, "https://")
	if got := get(funnel, host(other)); got != 200 {
		t.Errorf("a Funnel that the user made for an address of their own: %d", got)
	}
	r.change("PUT", "/api/remote", putTail)
	for _, when := range []string{"set up", "restarted", "removed, and left"} {
		switch when {
		case "restarted":
			r.restarted()
			r.check(r.server.WatchRemote(t.Context()))
		case "removed, and left":
			r.check(remote.SaveUndo(r.dir, []tailscale.Place{{Name: "example.com", Port: 7443, To: testPort}}))
			r.check(remote.Remove(r.dir))
			r.restarted()
		}
		for _, name := range []string{other, "example.com:7443", "127.0.0.1", "localhost"} {
			if got := get(funnel, host(name)); got != 403 {
				t.Errorf("%s, by Funnel as %s: %d", when, name, got)
			}
		}
		if got := get(host(other)); got != 200 {
			t.Errorf("%s, another way: %d", when, got)
		}
	}
}

// What was let in just before the closing does not stay.
func TestNothingStaysOpenAtAClosedAddress(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	fake.Write("public-7443", "")
	r.check(r.server.WatchRemote(t.Context()))
	q := httptest.NewRequest("POST", "/api/sessions", nil)
	q.Host = "example.com:7443"
	ctx, cancel := context.WithCancel(t.Context())
	defer r.server.hold(q, &canceler{cancel})()
	if ctx.Err() == nil {
		t.Error("a connection stays")
	}
	w := httptest.NewRecorder()
	if _, ok := r.server.begin(w, q); ok || w.Code != 403 {
		t.Errorf("a change goes on: %d", w.Code)
	}
}

// What SessionBay made for the port that it had before leads to whoever has that port now.
func TestAnotherPortOfTheDaemon(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.movedTo("7999")
	r.restarted()
	r.proxied(nil)
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); fake.At("7443") != "" || !strings.Contains(got.Warning, "another port now") {
		t.Errorf("%q, %+v", fake.At("7443"), got)
	}
	// It was taken away once. What is there from then on is the user's, also after a restart.
	fake.Write("at-7443", target)
	r.check(r.server.WatchRemote(t.Context()))
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	if fake.At("7443") != target {
		t.Error("an entry that the user made later was taken away")
	}

	// Where the look could not do it, the setup does.
	r, fake = tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.movedTo("7999")
	r.restarted()
	r.proxied(nil)
	fake.Write("deny", "")
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus().Warning; !strings.Contains(got, place7443.OffCommand()) || !strings.Contains(got, "port 7171") {
		t.Errorf("%q", got)
	}
	// Nobody is told to take away what the user has put there since.
	fake.Write("at-7443", "http://127.0.0.1:3000")
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus().Warning; strings.Contains(got, place7443.OffCommand()) || !strings.Contains(got, "your own entry") {
		t.Errorf("%q", got)
	}
	fake.Write("at-7443", target)
	fake.Forget("deny")
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 || fake.At("7443") != "http://127.0.0.1:7999" {
		t.Errorf("%d %s, %q", status, raw, fake.At("7443"))
	}
	// One of the user's own stays.
	r, fake = tailscaleRig(t)
	fake.Write("at-7443", target)
	r.change("PUT", "/api/remote", putTail)
	r.movedTo("7999")
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); fake.At("7443") != target || !strings.Contains(got.Warning, "your own entry") {
		t.Errorf("%q, %+v", fake.At("7443"), got)
	}
}

// A setup that was stopped after it was served goes on with an entry that is still SessionBay's.
func TestASetupThatWasStoppedGoesOn(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{{Name: "example.com", Port: 7443, To: testPort}}))
	fake.Write("at-7443", target)
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("removed", fake, "7443")
}

// With Funnel on, the entry goes with the address. What the user changed and still leads here is not forgotten.
func TestAPublicOrChangedEntryIsNotForgotten(t *testing.T) {
	for _, change := range []struct{ method, body string }{{"DELETE", ""}, {"PUT", `{"way":"tailscale","port":443}`}} {
		r, fake := tailscaleRig(t)
		r.change("PUT", "/api/remote", putTail)
		r.restarted()
		fake.Write("public-7443", "")
		if status, raw := r.change(change.method, "/api/remote", change.body); status != 202 {
			t.Fatalf("%d %s", status, raw)
		}
		r.nothingLeft(change.method+" while public", fake, "7443")
	}
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Write("serve", `{"TCP":{"7443":{"HTTPS":true}},"Web":{"example.com:7443":{"Handlers":{"/":{"Proxy":"`+target+`"},"/x":{"Text":"mine"}}}}}`)
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); len(got.Leftovers) != 1 {
		t.Errorf("%+v", got)
	}
	r.server.cfg.Remote = nil
	r.service.restarted = 0
	r.refuses("DELETE", "/api/remote/leftovers", "", "leftover")
}

// The user says yes to an address that was not proven, while the first try is still being undone.
func TestTheAnswerToAQuestionWaitsForTheTakingAway(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.unreachable()
	fake.Write("slow", "1")
	if status, raw := r.call("PUT", "/api/remote", putTail); status != 409 || !strings.Contains(raw, "unreachable") {
		t.Fatalf("%d %s", status, raw)
	}
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":7443,"anyway":true}`); status != 202 || fake.At("7443") != target {
		t.Errorf("%d %s, %q", status, raw, fake.At("7443"))
	}
}

// The page can be open at the entry that goes, and the taking away can be slow: the answer is whole before.
func TestTheAnswerComesBeforeTheTakingAway(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Write("slow", "2")
	began := time.Now()
	status, raw := r.call("DELETE", "/api/remote", "")
	if took := time.Since(began); status != 202 || !strings.Contains(raw, "restarting") || took > 1500*time.Millisecond {
		t.Errorf("%d %s after %s", status, raw, took)
	}
	if got := r.remoteStatus(); !got.Changing || len(got.Leftovers) != 0 {
		t.Errorf("%+v", got)
	}
	eventually(t, "the entry goes", func() bool { return !r.remoteStatus().Changing })
	r.nothingLeft("slowly", fake, "7443")
}

func TestWarningsAboutTheEntry(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	for text, want := range map[string]string{"{}": "does not serve", `{"TCP":{"7443":{"HTTP":true}}}`: "something else"} {
		fake.Write("serve", text)
		r.check(r.server.WatchRemote(t.Context()))
		if got := r.remoteStatus(); !strings.Contains(got.Warning, want) {
			t.Errorf("%s: %q", text, got.Warning)
		}
	}
}

func TestTheStepsOfTheUser(t *testing.T) {
	for state, want := range map[tailscale.State][2]string{
		tailscale.Missing: {"tailscale.com/download", "tailscale.com/download"}, tailscale.SignedOut: {"sudo tailscale up", "in its app"},
		tailscale.Stopped: {"sudo tailscale up", "in its app"}, tailscale.NoHTTPS: {"admin/dns", "admin/dns"},
	} {
		for i, goos := range []string{"linux", "darwin"} {
			raw, _ := json.Marshal(nextStep(state, goos))
			if !strings.Contains(string(raw), want[i]) || i == 1 && strings.Contains(string(raw), "sudo") {
				t.Errorf("%s %s: %s", state, goos, raw)
			}
		}
	}
	if next := nextStep(tailscale.Ready, "linux"); next.Do != "" {
		t.Errorf("%+v", next)
	}
}

func refuseDial(context.Context, string, string) (net.Conn, error) { return nil, errors.New("refused") }

func atTail(q *http.Request) { q.Host = "example.com:7443" }

// isClosed says whether the address gets nobody in: no page, no login of before and no new code.
func (r *rig) isClosed(cookie *http.Cookie) bool {
	r.t.Helper()
	// Whoever got the cookie knows its value, and can send it under any name.
	stolen := with("Cookie", r.server.cookieName()+"="+cookie.Value)
	page, _ := r.call("GET", "/", "", noToken, atTail)
	list, _ := r.call("GET", "/api/sessions", "", noToken, atTail, stolen)
	code, _ := r.call("POST", "/api/login/code", `{"origin":"`+tailOrigin+`"}`)
	if (page == 403) != (list == 403) || (page == 403) != (code != 200) {
		r.t.Errorf("half closed: %d %d %d", page, list, code)
	}
	return page == 403
}

// Whoever is at the other end of an address that no longer leads here gets the login cookie of each device.
func TestAnAddressThatLeadsElsewhereIsClosed(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*rig, *tailscaletest.Fake)
		own    bool
		says   string
	}{
		"the user's own entry leads to the old port": {func(r *rig, _ *tailscaletest.Fake) { r.movedTo("7999") }, true, "your own entry"},
		"ours could not be taken away":               {func(r *rig, f *tailscaletest.Fake) { r.movedTo("7999"); f.Write("deny", "") }, false, "could not take away"},
		"only a path leads here": {func(_ *rig, f *tailscaletest.Fake) {
			f.Write("serve", `{"TCP":{"7443":{"HTTPS":true}},"Web":{"example.com:7443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"},"/x":{"Proxy":"`+target+`"}}}}}`)
		}, false, "something else"},
		"something else is served": {func(_ *rig, f *tailscaletest.Fake) { f.Write("at-7443", "http://127.0.0.1:9") }, false, "something else"},
		"the machine has another name": {func(_ *rig, f *tailscaletest.Fake) {
			f.Write("status", `{"BackendState":"Running","Self":{"DNSName":"new.example.com."},"CertDomains":["new.example.com"]}`)
		}, false, "new.example.com"},
	} {
		r, fake := tailscaleRig(t)
		if c.own {
			fake.Write("at-7443", target)
		}
		r.change("PUT", "/api/remote", putTail)
		r.restarted()
		r.check(r.server.WatchRemote(t.Context()))
		cookie := r.login()
		if r.isClosed(cookie) {
			t.Fatalf("%s: closed before", name)
		}
		c.change(r, fake)
		r.restarted()
		r.check(r.server.WatchRemote(t.Context()))
		got := r.remoteStatus()
		if !r.isClosed(cookie) || !strings.Contains(got.Warning, c.says) || slices.Contains(got.Origins, tailOrigin) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// One that the user extended by hand still leads here.
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Write("serve", `{"TCP":{"7443":{"HTTPS":true}},"Web":{"example.com:7443":{"Handlers":{"/":{"Proxy":"`+target+`"},"/x":{"Path":"/srv"}}}}}`)
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); r.isClosed(r.login()) || got.Warning != "" {
		t.Errorf("%+v", got)
	}
}

// Funnel can forward plain TCP, and older versions do not mark what comes by it.
func TestFunnelAtAnotherPortClosesTheAddress(t *testing.T) {
	const open = `{"TCP":{"7443":{"HTTPS":true},"8443":{"TCPForward":"127.0.0.1:7171","TerminateTLS":"example.com"}},` +
		`"Web":{"example.com:7443":{"Handlers":{"/":{"Proxy":"` + target + `"}}}},"AllowFunnel":{"example.com:8443":true}}`
	r, fake := tailscaleRig(t)
	fake.Write("serve", open)
	r.refuses("PUT", "/api/remote", putTail, "funnel")
	fake.Forget("serve")
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	cookie := r.login()
	var told []string
	r.server.cfg.Tell = func(e notifier.Event) { told = append(told, e.Message) }
	fake.Write("serve", open)
	r.check(r.server.WatchRemote(t.Context()))
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); !r.isClosed(cookie) || !strings.Contains(got.Warning, "8443") || len(told) != 1 || !strings.Contains(told[0], "8443") {
		t.Errorf("%+v %q", got, told)
	}
	fake.Write("serve", strings.Replace(open, "127.0.0.1:7171", "127.0.0.1:9", 1)) // of another program
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus(); r.isClosed(cookie) || got.Warning != "" {
		t.Errorf("%+v", got)
	}
}

// Tailscale that stops answering does not close the address, and the user is told.
func TestLooksThatFailAreSaid(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	fake.Write("serve", "{")
	for i := range failedLooks {
		if got := r.remoteStatus().Warning; got != "" {
			t.Errorf("after %d: %q", i, got)
		}
		if err := r.server.WatchRemote(t.Context()); err == nil {
			t.Error("no error")
		}
	}
	if got := r.remoteStatus().Warning; !strings.Contains(got, "has not said") {
		t.Errorf("%q", got)
	}
	fake.Forget("serve")
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus().Warning; got != "" {
		t.Errorf("%q", got)
	}
}

// The same address again, when only what tailscale serves was gone: the daemon goes on, and opens it.
func TestTheSameAddressAgain(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	r.proxied(nil)
	fake.Forget("at-7443")
	r.check(r.server.WatchRemote(t.Context()))
	cookie := r.login()
	if !r.isClosed(cookie) {
		t.Error("open, and nothing is served")
	}
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 200 || r.isClosed(cookie) {
		t.Errorf("%d %s", status, raw)
	}
}

// While Tailscale leads devices to this port the daemon does not leave it, whoever made the entry and whatever the
// record says, and nothing is set up at a port that the next start leaves.
func TestThePortStaysWhileTailscaleLeadsToIt(t *testing.T) {
	for name, c := range map[string]struct {
		before func(*rig, *tailscaletest.Fake)
		stays  bool
	}{
		"nothing":                {func(*rig, *tailscaletest.Fake) {}, false},
		"set up":                 {func(r *rig, _ *tailscaletest.Fake) { r.change("PUT", "/api/remote", putTail) }, true},
		"an entry of the user's": {func(_ *rig, f *tailscaletest.Fake) { f.Write("at-8443", target) }, true},
		"another program's":      {func(_ *rig, f *tailscaletest.Fake) { f.Write("at-8443", "http://127.0.0.1:3000") }, false},
		"left over": {func(r *rig, f *tailscaletest.Fake) {
			r.change("PUT", "/api/remote", putTail)
			r.restarted()
			f.Write("deny", "")
			r.change("DELETE", "/api/remote", "")
		}, true},
		"a record that cannot be read": {func(r *rig, _ *tailscaletest.Fake) {
			r.change("PUT", "/api/remote", putTail)
			r.check(os.WriteFile(filepath.Join(r.dir, remote.RecordFile), []byte("{"), 0o600))
		}, true},
		"set up, and another name now": {func(r *rig, f *tailscaletest.Fake) {
			r.change("PUT", "/api/remote", putTail)
			f.Rename("new.example.com")
		}, true},
		"set up, and another account now": {func(r *rig, f *tailscaletest.Fake) {
			r.change("PUT", "/api/remote", putTail)
			f.Rename("new.example.com")
			f.Write("serve", "null")
		}, true},
		"an entry of the user's, and no status": {func(_ *rig, f *tailscaletest.Fake) {
			f.Write("at-8443", target)
			f.Write("status", "{")
		}, true},
		"ours, and no answer": {func(r *rig, f *tailscaletest.Fake) {
			r.change("PUT", "/api/remote", putTail)
			f.Write("serve", "{")
		}, true},
		"nothing of ours, and no answer": {func(_ *rig, f *tailscaletest.Fake) { f.Write("serve", "{") }, false},
	} {
		r, fake := tailscaleRig(t)
		c.before(r, fake)
		r.restarted()
		text, err := os.ReadFile(r.configPath())
		r.check(err)
		moved := string(text) + "listen: 127.0.0.1:7999\n"
		kept := func(step, method, path, body string) {
			status, raw := r.call(method, path, body)
			if !c.stays && status != 200 && status != 202 {
				t.Errorf("%s, %s: %d %s", name, step, status, raw)
			}
			if refused := status == 409 && (strings.Contains(raw, "other_port") || strings.Contains(raw, "broken_record")); refused != c.stays {
				t.Errorf("%s, %s: %d %s", name, step, status, raw)
			}
		}
		kept("save", "PUT", "/api/config", r.saving(moved))
		if c.stays {
			r.check(os.WriteFile(r.configPath(), []byte(moved), 0o600))
			kept("remove", "DELETE", "/api/remote?leave=true", "")
			kept("other", "PUT", "/api/remote", `{"way":"other","origin":"`+yard+`","anyway":true,"leave":true}`)
		}
		r.check(os.WriteFile(r.configPath(), []byte(moved), 0o600))
		kept("apply", "POST", "/api/config/apply", "")
	}
	// With the port as it was, the address goes, and then the port can change.
	r, fake := tailscaleRig(t)
	text, err := os.ReadFile(r.configPath())
	r.check(err)
	moved := append(slices.Clone(text), "listen: 127.0.0.1:7999\n"...)
	r.check(os.WriteFile(r.configPath(), moved, 0o600))
	r.refuses("PUT", "/api/remote", putTail, "other_port")
	if fake.At("7443") != "" {
		t.Error("something is served")
	}
	r.check(os.WriteFile(r.configPath(), text, 0o600))
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 || fake.At("7443") != "" {
		t.Fatalf("%d %s, %q", status, raw, fake.At("7443"))
	}
	r.server.releaseRestart() // as the next start does
	r.check(os.WriteFile(r.configPath(), moved, 0o600))
	if status, raw := r.call("POST", "/api/config/apply", ""); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
}

// What is known of the name still counts when tailscale does not say it, and without any the address stays closed.
func TestTheNameThatTailscaleDoesNotSay(t *testing.T) {
	const renamed = `{"BackendState":"Running","Self":{"DNSName":"new.example.com."},"CertDomains":["new.example.com"]}`
	for _, answer := range []string{"{", `{"BackendState":"Stopped"}`} {
		r, fake := tailscaleRig(t)
		r.change("PUT", "/api/remote", putTail)
		r.restarted()
		fake.Write("status", answer)
		if err := r.server.WatchRemote(t.Context()); err == nil || !r.isClosed(r.login()) || r.remoteStatus().Warning == "" {
			t.Errorf("%s: never heard of the name, and open: %v", answer, err)
		}
		fake.Rename("example.com")
		r.check(r.server.WatchRemote(t.Context()))
		fake.Write("status", answer)
		r.check(r.server.WatchRemote(t.Context()))
		if r.isClosed(r.login()) {
			t.Errorf("%s: closed, though the name was right", answer)
		}
		fake.Write("status", renamed)
		r.check(r.server.WatchRemote(t.Context()))
		fake.Write("status", answer)
		r.check(r.server.WatchRemote(t.Context()))
		if got := r.remoteStatus(); !r.isClosed(r.login()) || !strings.Contains(got.Warning, "new.example.com") {
			t.Errorf("%s: open again after another name: %+v", answer, got)
		}
	}
}

// An entry of a former name cannot be taken away, so another port is needed, and it is no leftover to care for.
func TestAfterANewName(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Rename("new.example.com")
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus().Warning; !strings.Contains(got, "at another port") {
		t.Errorf("%q", got)
	}
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 409 || !strings.Contains(raw, "port_taken") {
		t.Errorf("%d %s", status, raw)
	}
	r.proxied(nil)
	if status, raw := r.change("PUT", "/api/remote", `{"way":"tailscale","port":443,"anyway":true}`); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	if got := r.remoteStatus(); len(got.Leftovers) != 0 || got.Origin != "https://new.example.com" || got.Warning != "" {
		t.Errorf("%+v", got)
	}
}

// A change waits for a look that takes an old entry away.
func TestAChangeWaitsForALook(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.movedTo("7999")
	r.restarted()
	fake.Write("slow", "1")
	before := len(fake.Changes())
	ended := make(chan struct{})
	go func() { _ = r.server.WatchRemote(t.Context()); close(ended) }()
	eventually(t, "the look", func() bool { return len(fake.Changes()) > before })
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
	<-ended
}

// A Funnel that the user made for another address is theirs, unless something of SessionBay's is in Tailscale.
func TestFunnelIsTheUsersOwnBusinessWithoutUs(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.server.cfg.Config.AllowedOrigins = []string{yard}
	r.restarted()
	works := func(when string) {
		t.Helper()
		status, _ := r.call("GET", "/", "", noToken, func(q *http.Request) {
			q.Header.Set(funnelHeader, "?1")
			q.Host = strings.TrimPrefix(yard, "https://")
		})
		if status != 200 {
			t.Errorf("%s: %d", when, status)
		}
	}
	works("before")
	fake.Write("at-7443", "http://127.0.0.1:3000")
	r.refuses("PUT", "/api/remote", putTail, "port_taken")
	works("after a setup that was refused")
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{{Name: "example.com", Port: 443, To: testPort}}))
	r.restarted()
	r.change("DELETE", "/api/remote/leftovers", "")
	works("after nothing is left")
}

// Only the first look is waited for: tailscale can hang later.
func TestTheStatusDoesNotWaitForEachLook(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	if got := r.remoteStatus(); got.Warning != "" || !slices.Contains(got.Origins, tailOrigin) {
		t.Errorf("the status did not wait for the first look: %+v", got)
	}
	r.restarted()
	if status, raw := r.call("POST", "/api/login/code", `{"origin":"`+tailOrigin+`"}`); status != 200 {
		t.Errorf("the code did not wait for the first look: %d %s", status, raw)
	}
	fake.Write("hang", "")
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { _ = r.server.WatchRemote(ctx); close(ended) }()
	eventually(t, "the look", func() bool {
		if r.server.remoteWatch.looking.TryLock() {
			r.server.remoteWatch.looking.Unlock()
			return false
		}
		return true
	})
	began := time.Now()
	r.remoteStatus()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
	cancel()
	<-ended
}

// A look that finds an entry of the former port leaves it alone while a change runs, which may be making a new one.
func TestTheLookGivesWayToAChange(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.movedTo("7999")
	r.restarted()
	r.server.remoteMu.Lock()
	r.check(r.server.WatchRemote(t.Context()))
	r.server.remoteMu.Unlock()
	if fake.At("7443") == "" {
		t.Error("it was taken away")
	}
	r.check(r.server.WatchRemote(t.Context()))
	if fake.At("7443") != "" {
		t.Error("it is still there")
	}
}

// The user serves the port in the moment before SessionBay does. Then the entry is theirs and stays.
func TestTheUserWasFaster(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.service.asked = func() { fake.Write("at-7443", target) } // after the look at the port
	if status, raw := r.change("PUT", "/api/remote", putTail); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.service.asked = nil
	r.restarted()
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 || fake.At("7443") != target {
		t.Errorf("%d %s, %q", status, raw, fake.At("7443"))
	}
}

// A change waits for one that has its answer and for a look, and not for one that is still under way.
func TestWhatAChangeWaitsFor(t *testing.T) {
	r, fake := tailscaleRig(t)
	fake.Write("deny", "")
	r.change("PUT", "/api/remote", putTail)
	fake.Forget("deny")
	r.change("PUT", "/api/remote", putTail)
	r.server.remoteMu.Lock()
	began := time.Now()
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 409 || !strings.Contains(raw, "check_runs") {
		t.Errorf("%d %s", status, raw)
	}
	if took := time.Since(began); took > clearingWait/2 {
		t.Errorf("refused after %s: a change before left its mark", took)
	}
	r.server.remoteLooks.Store(true)
	time.AfterFunc(300*time.Millisecond, func() {
		r.server.remoteLooks.Store(false)
		r.server.remoteMu.Unlock()
	})
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 200 { // it was not in force yet
		t.Errorf("%d %s", status, raw)
	}
}

// A record that cannot be read may be one of Tailscale.
func TestNothingComesByFunnelWithABrokenRecord(t *testing.T) {
	r, _ := tailscaleRig(t)
	r.server.cfg.Config.AllowedOrigins = []string{yard}
	r.check(os.WriteFile(filepath.Join(r.dir, "remote.json"), []byte(`{"version":99}`), 0o600))
	r.restarted()
	status, _ := r.call("GET", "/", "", noToken, func(q *http.Request) {
		q.Header.Set(funnelHeader, "?1")
		q.Host = strings.TrimPrefix(yard, "https://")
	})
	if status != 403 {
		t.Errorf("%d", status)
	}
}

// After a move by hand an entry that is only out of sight is still ours.
func TestAnEntryOutOfSightIsStillOurs(t *testing.T) {
	for _, account := range []bool{false, true} {
		r, fake := tailscaleRig(t)
		r.change("PUT", "/api/remote", putTail)
		fake.Rename("new.example.com")
		if account { // whose entries are not shown at all
			fake.Write("serve", "null")
		}
		r.movedTo("7999")
		r.restarted()
		r.check(r.server.WatchRemote(t.Context()))
		fake.Rename("example.com")
		if account {
			fake.Forget("serve")
		}
		r.restarted()
		r.check(r.server.WatchRemote(t.Context()))
		if fake.At("7443") != "" {
			t.Errorf("another account: %v: it leads to %s", account, fake.At("7443"))
		}
	}
}

// Who removes the address hears before that the entry of another name or account stays, and when it works again.
func TestWhatARemovalCannotReach(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.change("PUT", "/api/remote", putTail)
	r.restarted()
	r.check(r.server.WatchRemote(t.Context()))
	if got := r.remoteStatus().OutOfReach; got != nil {
		t.Errorf("%+v", got)
	}
	fake.Rename("new.example.com")
	fake.Write("serve", `{"AllowFunnel":{"example.com:7443":true}}`)
	r.check(r.server.WatchRemote(t.Context()))
	got := r.remoteStatus()
	if got.OutOfReach == nil || got.OutOfReach.Origin != tailOrigin || got.OutOfReach.Command != place7443.OffCommand() {
		t.Errorf("%+v", got.OutOfReach)
	}
	// Funnel cannot be turned off for the old name.
	if !strings.Contains(got.Warning, "at another port") {
		t.Errorf("%q", got.Warning)
	}
}

// A record that cannot be read says nothing of Tailscale, and the refusal does not pretend that it does.
func TestAnotherPortWithARecordThatCannotBeRead(t *testing.T) {
	for text, says := range map[string]string{"{": "remove the address", `{"version":99}`: "that version"} {
		r, _ := tailscaleRig(t)
		r.check(os.WriteFile(filepath.Join(r.dir, remote.RecordFile), []byte(text), 0o600))
		status, raw := r.change("PUT", "/api/config", r.saving("listen: 127.0.0.1:7999\n"))
		if status != 409 || !strings.Contains(raw, "other_port") || !strings.Contains(raw, "may lead") || !strings.Contains(raw, says) {
			t.Errorf("%s: %d %s", text, status, raw)
		}
	}
}
