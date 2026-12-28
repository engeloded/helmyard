package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/remote"
	"github.com/engeloded/helmyard/internal/tailscale"
	"github.com/engeloded/helmyard/internal/tailscale/tailscaletest"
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
	if status, raw := r.call("PUT", "/api/remote", putTail); status != 202 || fake.At("7443") != target {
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
	if status, raw := r.call("PUT", "/api/remote", `{"way":"tailscale","port":443}`); status != 202 || fake.At("443") != target {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("another port", fake, "7443")
	r.restarted()
	// The same again changes nothing, and Helmyard still knows that it made the entry.
	if status, raw := r.call("PUT", "/api/remote", `{"way":"tailscale","port":443}`); status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.nothingLeft("removed", fake, "443")
}

func TestAnotherWayTakesTheEntryAway(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.call("PUT", "/api/remote", putTail)
	r.restarted()
	if status, raw := r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 202 {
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
		if status, raw := r.call("PUT", "/api/remote", body); status != 400 || len(fake.Changes()) != 0 {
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
	if status, raw := r.call("PUT", "/api/remote", `{"way":"tailscale","port":7443,"anyway":true}`); status != 202 || fake.At("7443") != target {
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
	if status, raw := r.call("PUT", "/api/remote", putTail); status != 202 || tries != 3 {
		t.Errorf("%d %s after %d", status, raw, tries)
	}
}

// What the user had before Helmyard is never taken away.
func TestAnEntryOfTheUserStays(t *testing.T) {
	r, fake := tailscaleRig(t)
	fake.Write("at-7443", target)
	if status, raw := r.call("PUT", "/api/remote", putTail); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 202 || len(fake.Changes()) != 0 || fake.At("7443") == "" {
		t.Errorf("%d %s, %q", status, raw, fake.Changes())
	}
	// One that became something else since is not ours any more either.
	r, fake = tailscaleRig(t)
	r.call("PUT", "/api/remote", putTail)
	r.restarted()
	fake.Write("at-7443", "http://127.0.0.1:3000")
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 202 || fake.At("7443") == "" {
		t.Errorf("%d %s", status, raw)
	}
}

// Stopped at any point, the next change or the user's own word takes away what is left.
func TestWhatIsLeft(t *testing.T) {
	r, fake := tailscaleRig(t)
	place := tailscale.Place{Name: "example.com", Port: 7443, To: testPort}
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place})) // stopped after it was served
	fake.Write("at-7443", target)
	if got := r.remoteStatus(); len(got.Leftovers) != 1 || got.Leftovers[0].Origin != tailOrigin || got.Leftovers[0].Command != "tailscale serve --https=7443 off" {
		t.Fatalf("%+v", got.Leftovers)
	}
	fake.Write("deny", "")
	r.refuses("DELETE", "/api/remote/leftovers", "", "tailscale_denied")
	if got := r.remoteStatus(); len(got.Leftovers) != 1 {
		t.Errorf("%+v", got.Leftovers)
	}
	fake.Forget("deny")
	if status, raw := r.call("DELETE", "/api/remote/leftovers", ""); status != 204 {
		t.Errorf("%d %s", status, raw)
	}
	r.nothingLeft("cleared", fake, "7443")

	// The way of another address clears it as well.
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place}))
	fake.Write("at-7443", target)
	r.call("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`)
	r.nothingLeft("another change", fake, "7443")

	// Stopped after the record was written: what the record names stays.
	r, fake = tailscaleRig(t)
	r.call("PUT", "/api/remote", putTail)
	r.check(remote.SaveUndo(r.dir, []tailscale.Place{place}))
	if got := r.remoteStatus(); len(got.Leftovers) != 0 {
		t.Errorf("%+v", got.Leftovers)
	}
	if status, _ := r.call("DELETE", "/api/remote/leftovers", ""); status != 204 || fake.At("7443") == "" {
		t.Errorf("%d, and the entry in use is gone", status)
	}

	// The removal could not do it: the address goes all the same, and the user is told what is left.
	r.restarted()
	fake.Write("deny", "")
	if status, raw := r.call("DELETE", "/api/remote", ""); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); got.Origin != "" || len(got.Leftovers) != 1 {
		t.Errorf("%+v", got)
	}
	if status, _ := r.call("DELETE", "/api/remote/leftovers?forget=true", ""); status != 204 || len(r.remoteStatus().Leftovers) != 0 {
		t.Errorf("%d", status)
	}
}

func TestASetupOfTailscaleEndsWithItsLogin(t *testing.T) {
	r, fake := tailscaleRig(t)
	own := browser(r.loginAs("one"), with("Origin", r.page))
	r.reachedAt(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { r.call("DELETE", "/api/logins", "") }))
	if status, raw := r.call("PUT", "/api/remote", `{"way":"tailscale","port":7443,"anyway":true}`, own); status != 401 || r.service.restarted != 0 {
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
	r.call("PUT", "/api/remote", putTail)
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
	// While nothing bad is known, an answer that does not come closes nothing: at a start of the machine
	// tailscale can come later.
	r.restarted()
	fake.Write("serve", "{")
	look(true, true)
}

func TestWarningsAboutTheEntry(t *testing.T) {
	r, fake := tailscaleRig(t)
	r.call("PUT", "/api/remote", putTail)
	r.restarted()
	for text, want := range map[string]string{"{}": "does not serve", `{"TCP":{"7443":{"HTTP":true}}}`: "something else"} {
		fake.Write("serve", text)
		r.check(r.server.WatchRemote(t.Context()))
		if got := r.remoteStatus(); !strings.Contains(got.Warning, want) {
			t.Errorf("%s: %q", text, got.Warning)
		}
	}
	r.server.cfg.Port = "7999"
	if got := r.server.remoteWarning(); !strings.Contains(got, "the port that Helmyard had before") {
		t.Errorf("%q", got)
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
