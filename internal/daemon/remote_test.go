package daemon

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/cloudflared/cloudflaredtest"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

// The address of the record is let in by the daemon that starts with it, and a broken record adds none
// and keeps no daemon from starting.
func TestTheRecordedAddressIsLetIn(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want int
	}{
		"recorded": {`{"version":1,"way":"other","origin":"https://yard.example"}`, 200},
		"none":     {"", 403},
		"broken":   {`{"version":1,"way":"other","origin":"https://yard.example"`, 403},
		"newer":    {`{"version":2,"way":"other","origin":"https://yard.example"}`, 403},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			if c.text != "" {
				r.check(appdir.Prepare(r.opts.DataDir))
				r.check(os.WriteFile(filepath.Join(r.opts.DataDir, remote.RecordFile), []byte(c.text), 0o600))
			}
			d, stop := r.serve()
			defer stop()
			req, err := http.NewRequest("GET", "http://"+d.Addr()+"/api/healthz", nil)
			r.check(err)
			req.Host = "yard.example"
			req.Header.Set("Origin", "https://yard.example")
			res, err := http.DefaultClient.Do(req)
			r.check(err)
			_ = res.Body.Close()
			if res.StatusCode != c.want {
				t.Errorf("%s", res.Status)
			}
		})
	}
}

// Alerts of a daemon that started with a record open its address, when nothing else names one.
func TestTheAlertsOpenTheRecordedAddress(t *testing.T) {
	got := make(chan string, 1)
	ntfy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
		var said struct{ Click string }
		_ = json.NewDecoder(q.Body).Decode(&said)
		got <- said.Click
	}))
	defer ntfy.Close()
	r := newRig(t)
	r.opts.Config.Alerts.Ntfy.Enabled = true
	r.opts.Config.Alerts.Ntfy.Server, r.opts.Config.Alerts.Ntfy.Topic = ntfy.URL, "t"
	r.check(appdir.Prepare(r.opts.DataDir))
	r.check(remote.Save(r.opts.DataDir, remote.Record{Way: remote.Other, Origin: "https://yard.example"}))
	d, stop := r.serve()
	defer stop()
	c, err := client.Open(r.opts.DataDir)
	r.check(err)
	raw, err := c.Do(t.Context(), "POST", "/api/login/code", nil)
	r.check(err)
	var made struct{ Code string }
	r.check(json.Unmarshal(raw, &made))
	req, err := http.NewRequest("POST", "http://"+d.Addr()+"/api/login", strings.NewReader(`{"code":"`+made.Code+`"}`))
	r.check(err)
	req.Host = "yard.example"
	req.Header.Set("Origin", "https://yard.example")
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	_ = res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.Status)
	}
	select {
	case click := <-got:
		if !strings.HasPrefix(click, "https://yard.example") {
			t.Errorf("%q", click)
		}
	case <-time.After(5 * time.Second):
		t.Error("no alert")
	}
}

// The daemon looks at the entry by itself: often until Tailscale answers, and then again and again.
func TestTheDaemonLooksAtTheEntry(t *testing.T) {
	every, soon := remoteEvery, remoteSoon
	remoteEvery, remoteSoon = 400*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { remoteEvery, remoteSoon = every, soon })
	r := newRig(t)
	fake := tailscaletest.New(t)
	fake.Write("serve", "{") // not up yet
	r.opts.Tailscale = fake.Program()
	r.check(appdir.Prepare(r.opts.DataDir))
	place := tailscale.Place{Name: tailscaletest.Name, Port: 7443, To: "7171"}
	r.check(remote.Save(r.opts.DataDir, remote.Record{Way: remote.Tailscale, Origin: place.Origin(), Tailscale: &remote.Served{Place: place}}))
	d, stop := r.serve()
	defer stop()
	// Without the pages in this build an open address gives another answer than with them, but never 403.
	becomes := func(when string, open bool) {
		t.Helper()
		got := 0
		for deadline := time.Now().Add(10 * time.Second); got == 0 || open == (got == http.StatusForbidden); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d", when, got)
			}
			req, err := http.NewRequest("GET", "http://"+d.Addr()+"/", nil)
			r.check(err)
			req.Host = place.Name + ":7443"
			res, err := http.DefaultClient.Do(req)
			r.check(err)
			_ = res.Body.Close()
			got = res.StatusCode
		}
	}
	becomes("no answer yet", false)
	fake.Write("at-7443", "http://"+d.Addr())
	fake.Forget("serve")
	becomes("private", true)
	fake.Write("public-7443", "")
	becomes("public", false)
	fake.Forget("public-7443")
	becomes("private again", true)
}

// The tunnel leads to a socket where Access is asked for first. The daemon's port does not know its address.
func TestTheTunnelHasASocketOfItsOwn(t *testing.T) {
	r := newRig(t)
	r.check(appdir.Prepare(r.opts.DataDir))
	r.check(remote.Save(r.opts.DataDir, remote.Record{Way: remote.Cloudflare, Origin: "https://yard.example.com", Cloudflare: &remote.Tunnelled{
		Rule:   access.Rule{Team: "my-team", Audience: strings.Repeat("ab12", 16), Email: "me@example.com"},
		Tunnel: cloudflared.Tunnel{ID: cloudflaredtest.ID, Name: "sessionbay-0123abcd", Host: "yard.example.com"}}}))
	path, err := remote.TunnelSocket(r.opts.DataDir)
	r.check(err)
	d, stop := r.serve()
	ask := func(address string, client *http.Client) (int, string) {
		req, err := http.NewRequest("GET", "http://"+address+"/api/healthz", nil)
		r.check(err)
		req.Host = "yard.example.com"
		res, err := client.Do(req)
		r.check(err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		r.check(err)
		return res.StatusCode, string(raw)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	defer transport.CloseIdleConnections()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Lstat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("there is no socket")
		}
	}
	if status, body := ask("tunnel", &http.Client{Transport: transport}); status != 403 || !strings.Contains(body, "not allowed here") {
		t.Errorf("the socket: %d %s", status, body)
	}
	if status, _ := ask(d.Addr(), http.DefaultClient); status != 403 {
		t.Errorf("the port: %d", status)
	}
	stop()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the socket is still there: %v", err)
	}
}
