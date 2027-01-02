package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/access/accesstest"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/cloudflared/cloudflaredtest"
	"github.com/engeloded/sessionbay/internal/remote"
)

const cloudHost = "yard.example.com"

var putCloud = `{"way":"cloudflare","origin":"` + tunnelOrigin + `","team":"my-team","audience":"` + strings.Repeat("ab12", 16) + `","email":"me@example.com"}`

func with2(body, more string) string { return strings.TrimSuffix(body, "}") + "," + more + "}" }

// edge is Cloudflare as a stranger sees it: with a rule of Access before the address, or without one.
type edge struct {
	fake   *cloudflaredtest.Fake
	socket string

	mu    sync.Mutex
	mode  string // "" for the sign-in of the team, "open" for no rule, "team" for another team, "down"
	count int
}

func (e *edge) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	e.mu.Lock()
	e.count++
	mode := e.mode
	e.mu.Unlock()
	switch {
	case mode == "down" || e.fake.Read("dns-"+cloudHost) == "" || !e.fake.Active():
		w.WriteHeader(530)
	case mode == "open":
		(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) { p.Out.URL.Scheme, p.Out.URL.Host = "http", cloudHost },
			Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", e.socket)
			}}}).ServeHTTP(w, q)
	case mode == "team":
		http.Redirect(w, q, "https://their-team.cloudflareaccess.com/cdn-cgi/access/login/x", http.StatusFound)
	default:
		http.Redirect(w, q, "https://my-team.cloudflareaccess.com/cdn-cgi/access/login/x", http.StatusFound)
	}
}

func (e *edge) is(mode string) { e.mu.Lock(); e.mode = mode; e.mu.Unlock() }
func (e *edge) asked() int     { e.mu.Lock(); defer e.mu.Unlock(); return e.count }

// cloudRig can be set up, and Access guards the address.
func cloudRig(t *testing.T) (*rig, *cloudflaredtest.Fake, *edge) {
	r := newRig(t)
	fake := cloudflaredtest.New(t)
	r.server.cfg.Cloudflared, r.server.cfg.Tunnel = fake.Program(), fake.Service(remote.TunnelDir(r.dir))
	r.server.cfg.AccessTransport = accesstest.New(t)
	socket, err := remote.TunnelSocket(r.dir)
	r.check(err)
	e := &edge{fake: fake, socket: socket}
	r.reachedAt(e)
	settles, wait, every := nameSettles, accessWait, accessEvery
	connects := connectWait
	nameSettles, accessWait, accessEvery, connectWait = 0, 0, 5*time.Millisecond, 0
	t.Cleanup(func() { nameSettles, accessWait, accessEvery, connectWait = settles, wait, every, connects })
	return r, fake, e
}

func (r *rig) setUpCloud() {
	r.t.Helper()
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 202 {
		r.t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	listener, err := remote.ListenTunnel(r.dir)
	r.check(err)
	server := &http.Server{Handler: r.server.TunnelHandler(), ReadHeaderTimeout: time.Minute}
	go func() { _ = server.Serve(listener) }()
	r.t.Cleanup(func() { _ = server.Close() })
}

// declines is a request that is refused with this reason, whatever the record is.
func (r *rig) declines(method, path, body, reason string) {
	r.t.Helper()
	before := r.server.recordNow()
	if status, raw := r.change(method, path, body); status != 409 || !strings.Contains(raw, `"`+reason+`"`) || !sameRecord(before, r.server.recordNow()) {
		r.t.Errorf("%s %s: %d %s, not %s", method, path, status, raw, reason)
	}
}

func TestCloudflareIsSetUpAndUndone(t *testing.T) {
	r, fake, _ := cloudRig(t)
	if got := r.remoteStatus(); len(got.Ways) != 2 || got.Ways[0] != remote.Cloudflare {
		t.Errorf("%+v", got.Ways)
	}
	r.setUpCloud()
	got := r.remoteStatus()
	if got.Way != remote.Cloudflare || got.Origin != tunnelOrigin || !got.InForce || got.Unproven || got.Warning != "" || len(got.Leftovers) != 0 {
		t.Errorf("%+v", got)
	}
	if !fake.Active() || fake.Read("dns-"+cloudHost) != cloudflaredtest.ID || r.server.TunnelHandler() == nil {
		t.Errorf("not open: %q", fake.Calls())
	}
	// The tunnel is made first, and the name leads to it last, once the tunnel is connected.
	if calls := fake.Calls(); len(calls) != 4 || !strings.HasPrefix(calls[0], "create ") || !strings.HasPrefix(calls[1], "list ") || !strings.HasPrefix(calls[3], "route ") {
		t.Errorf("%q", calls)
	}
	var said CloudflareStatus
	r.readInto("/api/remote/cloudflare", &said)
	if said.State != cloudflareIsReady || said.Origin != tunnelOrigin || said.Rule == nil || said.Rule.Email != me {
		t.Errorf("%+v", said)
	}
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.noTunnel("removed", fake)
}

// noTunnel says that nothing is left but the record of the DNS, which cloudflared cannot delete.
func (r *rig) noTunnel(what string, fake *cloudflaredtest.Fake) {
	r.t.Helper()
	made, err := remote.MadeTunnel(r.dir)
	if fake.Active() || fake.Unit() != "" || fake.Read("tunnel") != "" || made != nil || err != nil || cloudflared.HasCredentials(remote.TunnelDir(r.dir)) {
		r.t.Errorf("%s: something is left: %v %v %q", what, made, err, fake.Calls())
	}
	if left := r.remoteStatus().Leftovers; len(left) != 0 {
		r.t.Errorf("%s: %+v", what, left)
	}
}

// Whatever stops a setup, no address stays open and no record is written. The next try goes on with the same
// tunnel.
func TestCloudflareThatIsNotTaken(t *testing.T) {
	for name, c := range map[string]struct {
		set    func(*rig, *cloudflaredtest.Fake, *edge)
		body   string
		reason string
		opened bool // the name led to the tunnel
	}{
		"no rule of Access":               {set: func(_ *rig, _ *cloudflaredtest.Fake, e *edge) { e.is("open") }, reason: "no_access_rule", opened: true},
		"no rule, whatever the user says": {set: func(_ *rig, _ *cloudflaredtest.Fake, e *edge) { e.is("open") }, body: with2(putCloud, `"anyway":true`), reason: "no_access_rule", opened: true},
		"the rule of another team":        {set: func(_ *rig, _ *cloudflaredtest.Fake, e *edge) { e.is("team") }, body: with2(putCloud, `"anyway":true`), reason: "something_else", opened: true},
		"not reached":                     {set: func(_ *rig, _ *cloudflaredtest.Fake, e *edge) { e.is("down") }, reason: "unreachable", opened: true},
		"not installed":                   {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Forget("cloudflared") }, reason: "cloudflare_not_ready"},
		"signed out":                      {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Forget("cert.pem") }, reason: "cloudflare_not_ready"},
		"no service":                      {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Break(true) }, reason: "cloudflare_not_ready"},
		"a team that is not there":        {body: strings.Replace(putCloud, "my-team", "no-team", 1), reason: "team_unknown"},
		"a name that leads elsewhere":     {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Write("dns-"+cloudHost, "elsewhere") }, reason: "name_taken"},
		"a name of another domain":        {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Write("zone", "example.org") }, reason: "other_domain"},
		"cloudflare refuses":              {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Write("deny", "") }, reason: "cloudflare_not_ready"},
		"no way out to Cloudflare":        {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Write("unconnected", "") }, reason: "no_connection"},
		"half a tunnel":                   {set: func(_ *rig, f *cloudflaredtest.Fake, _ *edge) { f.Write("break", "") }, reason: "cloudflare_not_ready"},
		"no restart":                      {set: func(r *rig, _ *cloudflaredtest.Fake, _ *edge) { r.service.broken = errors.New("no") }, opened: true},
	} {
		r, fake, e := cloudRig(t)
		if c.set != nil {
			c.set(r, fake, e)
		}
		body := c.body
		if body == "" {
			body = putCloud
		}
		status, raw := r.change("PUT", "/api/remote", body)
		if status < 400 || c.reason != "" && !strings.Contains(raw, `"`+c.reason+`"`) || strings.Contains(raw, cloudflaredtest.Planted) {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		if got := r.remoteStatus(); got.Way != "" || fake.Active() || fake.Unit() != "" {
			t.Errorf("%s: %+v, %q", name, got, fake.Unit())
		}
		if (fake.Read("dns-"+cloudHost) == cloudflaredtest.ID) != c.opened {
			t.Errorf("%s: %q", name, fake.Calls())
		}
		if _, err := os.Lstat(e.socket); err == nil {
			t.Errorf("%s: the socket is still open", name)
		}
		// All is put right, and it goes on.
		for _, one := range []string{"deny", "break", "zone", "unconnected"} {
			fake.Forget(one)
		}
		if fake.Read("dns-"+cloudHost) == "elsewhere" {
			fake.Forget("dns-" + cloudHost)
		}
		fake.Break(false)
		fake.Write("cert.pem", "made up")
		e.is("")
		r.service.broken = nil
		if name == "not installed" {
			continue
		}
		if status, raw := r.change("PUT", "/api/remote", putCloud); status != 202 || !fake.Active() {
			t.Errorf("%s: again: %d %s", name, status, raw)
			continue
		}
		creates := 0
		for _, call := range fake.Calls() {
			if strings.HasPrefix(call, "create ") {
				creates++
			}
		}
		if c.opened && creates != 1 {
			t.Errorf("%s: %d tunnels were made", name, creates)
		}
		r.restarted()
		if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
			t.Errorf("%s: undone: %d %s", name, status, raw)
		}
		r.noTunnel(name, fake)
	}
}

func TestCloudflareThatIsNotProven(t *testing.T) {
	r, fake, e := cloudRig(t)
	e.is("down")
	if status, raw := r.change("PUT", "/api/remote", with2(putCloud, `"anyway":true`)); status != 202 || !fake.Active() {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.remoteStatus(); !got.Unproven || got.Way != remote.Cloudflare {
		t.Errorf("%+v", got)
	}
}

// A new name takes a while.
func TestCloudflareWaitsForTheName(t *testing.T) {
	r, _, e := cloudRig(t)
	accessWait = 10 * time.Second
	e.is("down")
	go func() {
		for e.asked() < 3 {
			time.Sleep(time.Millisecond)
		}
		e.is("")
	}()
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestWhatNoTunnelCanHave(t *testing.T) {
	r, fake, _ := cloudRig(t)
	for _, body := range []string{
		strings.Replace(putCloud, tunnelOrigin, "http://yard.example.com", 1), strings.Replace(putCloud, tunnelOrigin, tunnelOrigin+":8443", 1),
		strings.Replace(putCloud, tunnelOrigin, "https://192.0.2.7", 1), strings.Replace(putCloud, tunnelOrigin, "", 1),
		strings.Replace(putCloud, "my-team", "my team", 1), strings.Replace(putCloud, "ab12", "xy", 1), strings.Replace(putCloud, "me@example.com", "*@example.com", 1),
	} {
		if status, raw := r.call("PUT", "/api/remote", body); status != 400 {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if len(fake.Calls()) != 0 {
		t.Errorf("%q", fake.Calls())
	}
}

// One tunnel at a time, and only on top of what the daemon runs with.
func TestASecondTunnelIsRefused(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.setUpCloud()
	r.declines("PUT", "/api/remote", strings.Replace(putCloud, "yard.", "other.", 1), "tunnel_exists")
	if !fake.Active() {
		t.Error("the tunnel was ended")
	}
	r.check(remote.Remove(r.dir)) // removed, and not restarted: the socket is still held
	r.declines("PUT", "/api/remote", putCloud, "restart_first")
}

// The rule can change while the address is open.
func TestTheRuleOfAnOpenTunnel(t *testing.T) {
	r, fake, e := cloudRig(t)
	r.setUpCloud()
	other := strings.Replace(putCloud, "me@example.com", "you@example.com", 1)
	e.is("open")
	r.declines("PUT", "/api/remote", other, "no_access_rule")
	if got := r.server.recordNow(); got.Cloudflare.Rule.Email != me || !fake.Active() {
		t.Errorf("%+v", got.Cloudflare)
	}
	e.is("")
	restarts := r.service.restarted
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 200 || r.service.restarted != restarts {
		t.Errorf("the same again: %d %s", status, raw)
	}
	if status, raw := r.change("PUT", "/api/remote", other); status != 202 || r.server.recordNow().Cloudflare.Rule.Email != "you@example.com" {
		t.Errorf("%d %s", status, raw)
	}
	for _, call := range fake.Calls()[1:] {
		if strings.HasPrefix(call, "create ") || strings.HasPrefix(call, "delete ") {
			t.Errorf("%q", call)
		}
	}
	if !fake.Active() {
		t.Error("it was stopped")
	}
}

// A page at the address itself could lock itself out with a rule that it does not pass.
func TestTheRuleIsNotChangedFromTheAddressUnasked(t *testing.T) {
	r, _, _ := cloudRig(t)
	r.setUpCloud()
	team := r.server.cfg.AccessTransport.(*accesstest.Team)
	r.http.Config.Handler = r.server.TunnelHandler()
	cookie := r.loginThrough(team)
	page := r.through(team, with("Origin", tunnelOrigin), cookied(cookie))
	other := strings.Replace(putCloud, "me@example.com", "you@example.com", 1)
	if status, raw := r.call("PUT", "/api/remote", other, page); status != 409 || !strings.Contains(raw, "own_address") {
		t.Errorf("%d %s", status, raw)
	}
	if status, raw := r.call("PUT", "/api/remote", with2(other, `"leave":true`), page); status != 202 {
		t.Errorf("%d %s", status, raw)
	}
}

// Another way takes the place of the tunnel, and the other way round.
func TestCloudflareGivesWay(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.setUpCloud()
	r.proxied(nil)
	if status, raw := r.change("PUT", "/api/remote", `{"way":"other","origin":"`+yard+`"}`); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.noTunnel("another address", fake)
}

// What Cloudflare did not let go of is named, tried again and forgotten.
func TestATunnelThatIsLeft(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.setUpCloud()
	fake.Write("deny", "")
	if status, raw := r.change("DELETE", "/api/remote", ""); status != 202 {
		t.Fatalf("%d %s", status, raw)
	}
	r.restarted()
	left := r.remoteStatus().Leftovers
	if len(left) != 1 || left[0].Way != remote.Cloudflare || left[0].Origin != tunnelOrigin || left[0].Command != "cloudflared tunnel delete -f "+cloudflaredtest.ID || fake.Active() {
		t.Fatalf("%+v", left)
	}
	r.declines("DELETE", "/api/remote/leftovers", "", "cloudflare_not_ready")
	fake.Forget("deny")
	if status, raw := r.change("DELETE", "/api/remote/leftovers", ""); status != 204 {
		t.Errorf("%d %s", status, raw)
	}
	r.noTunnel("tried again", fake)

	fake.Forget("dns-" + cloudHost) // as the user was told
	r.setUpCloud()
	fake.Write("deny", "")
	r.change("DELETE", "/api/remote", "")
	if status, raw := r.change("DELETE", "/api/remote/leftovers?forget=true", ""); status != 204 {
		t.Errorf("%d %s", status, raw)
	}
	fake.Forget("tunnel") // the user did it
	r.noTunnel("forgotten", fake)
}

// The file that names the tunnel is all that is known of it.
func TestATunnelThatCannotBeRead(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.check(remote.PrepareTunnel(r.dir))
	r.check(os.WriteFile(filepath.Join(remote.TunnelDir(r.dir), "tunnel.json"), []byte("{"), 0o600))
	r.declines("PUT", "/api/remote", putCloud, "leftover")
	r.declines("DELETE", "/api/remote/leftovers", "", "leftover")
	if status, raw := r.change("DELETE", "/api/remote/leftovers?forget=true", ""); status != 204 || len(fake.Calls()) != 0 {
		t.Errorf("%d %s %q", status, raw, fake.Calls())
	}
	r.setUpCloud()
}

func TestTheTunnelIsLookedAt(t *testing.T) {
	r, fake, e := cloudRig(t)
	r.setUpCloud()
	asked := e.asked()
	look := func(want string) {
		t.Helper()
		r.check(r.server.WatchRemote(t.Context()))
		if got := r.remoteStatus().Warning; want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q, not %q", got, want)
		}
	}
	look("")
	look("")
	if e.asked() != asked+1 {
		t.Errorf("asked %d times", e.asked()-asked)
	}
	e.is("open")
	look("") // not yet
	r.later.Add(int64(outsideEvery))
	look("does not guard")
	e.is("")
	r.later.Add(int64(outsideEvery))
	look("in the last 24 hours") // the user may not have seen it
	if status, raw := r.call("POST", "/api/remote/look", ""); status != 204 || r.remoteStatus().Warning != "" {
		t.Errorf("%d %s %q", status, raw, r.remoteStatus().Warning)
	}
	e.is("down")
	r.call("POST", "/api/remote/look", "")
	look("could not be reached")
	e.is("")
	look("") // a moment without a network does not count for long
	fake.Write("unconnected", "")
	look("") // not yet
	r.later.Add(int64(outsideEvery))
	look("no connection to Cloudflare")
	other := strings.Replace(putCloud, "me@example.com", "you@example.com", 1)
	r.declines("PUT", "/api/remote", other, "no_connection")
	fake.Write("unknown", "") // an answer of a later version is no reason to warn
	look("")
	fake.Forget("unknown")
	fake.Forget("unconnected")
	look("")
	tunnel := fake.Read("tunnel")
	fake.Forget("tunnel")
	r.later.Add(int64(outsideEvery))
	look("does not have the tunnel")
	r.declines("PUT", "/api/remote", other, "tunnel_gone")
	fake.Forget("cert.pem") // who signs out has a tunnel all the same
	r.later.Add(int64(outsideEvery))
	look("")
	if status, raw := r.change("PUT", "/api/remote", other); status != 202 { // nor does another rule need it
		t.Errorf("%d %s", status, raw)
	}
	r.restarted()
	fake.Write("cert.pem", "made up")
	fake.Write("tunnel", tunnel)
	r.check(fake.Service(remote.TunnelDir(r.dir)).Remove(t.Context()))
	look("does not run")
}

func (r *rig) named(what string, want ...string) {
	r.t.Helper()
	if got := r.remoteStatus().Names; !slices.Equal(got, want) {
		r.t.Errorf("%s: %q, not %q", what, got, want)
	}
}

// The user is told to delete each name that SessionBay had the DNS lead to a tunnel, and no other.
func TestTheNamesThatStay(t *testing.T) {
	other := `{"way":"other","origin":"` + yard + `"}`
	second := strings.Replace(putCloud, "yard.", "second.", 1)
	for name, c := range map[string]struct {
		do   func(*rig, *cloudflaredtest.Fake, *edge)
		want []string
	}{
		"in use":  {do: func(r *rig, _ *cloudflaredtest.Fake, _ *edge) { r.setUpCloud() }},
		"removed": {do: func(r *rig, _ *cloudflaredtest.Fake, _ *edge) { r.setUpCloud(); r.change("DELETE", "/api/remote", "") }, want: []string{cloudHost}},
		"another way": {do: func(r *rig, _ *cloudflaredtest.Fake, _ *edge) {
			r.setUpCloud()
			r.proxied(nil)
			r.change("PUT", "/api/remote", other)
		}, want: []string{cloudHost}},
		"somebody else's": {do: func(r *rig, f *cloudflaredtest.Fake, _ *edge) {
			f.Write("dns-"+cloudHost, "elsewhere")
			r.declines("PUT", "/api/remote", putCloud, "name_taken")
			r.change("DELETE", "/api/remote/leftovers", "")
		}},
		"somebody else's, after a try that had no answer": {do: func(r *rig, f *cloudflaredtest.Fake, e *edge) {
			e.is("down")
			r.declines("PUT", "/api/remote", putCloud, "unreachable") // the name is noted, and stands for a try whose end is not known
			f.Write("dns-"+cloudHost, "elsewhere")
			r.declines("PUT", "/api/remote", putCloud, "name_taken")
			r.change("DELETE", "/api/remote/leftovers", "")
		}},
		"made in another domain": {do: func(r *rig, f *cloudflaredtest.Fake, _ *edge) {
			f.Write("zone", "example.org")
			r.declines("PUT", "/api/remote", putCloud, "other_domain")
		}, want: []string{cloudHost + ".example.org"}},
		"a try that is left": {do: func(r *rig, _ *cloudflaredtest.Fake, e *edge) {
			e.is("down")
			r.declines("PUT", "/api/remote", putCloud, "unreachable")
		}},
		"another name the second time": {do: func(r *rig, _ *cloudflaredtest.Fake, e *edge) {
			e.is("down")
			r.declines("PUT", "/api/remote", putCloud, "unreachable")
			e.is("")
			if status, raw := r.change("PUT", "/api/remote", second); status != 202 {
				t.Errorf("%d %s", status, raw)
			}
		}, want: []string{cloudHost}},
	} {
		r, fake, e := cloudRig(t)
		c.do(r, fake, e)
		r.named(name, c.want...)
		if status, raw := r.change("DELETE", "/api/remote/names", ""); status != 204 {
			t.Errorf("%s: %d %s", name, status, raw)
		}
		r.named(name + ", deleted")
	}
	// What is in use is not forgotten with the others.
	r, _, _ := cloudRig(t)
	r.setUpCloud()
	r.change("DELETE", "/api/remote/names", "")
	r.change("DELETE", "/api/remote", "")
	r.named("in use when the others were deleted", cloudHost)
}

// The user can delete a tunnel that is left with the command that SessionBay shows.
func TestATunnelThatIsGoneIsNotUsedAgain(t *testing.T) {
	r, fake, e := cloudRig(t)
	e.is("down")
	r.declines("PUT", "/api/remote", putCloud, "unreachable")
	fake.Forget("tunnel")
	e.is("")
	// The record in the DNS is still that of the first one, which the user hears.
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 409 || !strings.Contains(raw, "earlier tunnel of SessionBay") {
		t.Errorf("%d %s %q", status, raw, fake.Calls())
	}
	fake.Forget("dns-" + cloudHost)
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 202 || fake.Read("dns-"+cloudHost) != r.server.recordNow().Cloudflare.Tunnel.ID {
		t.Errorf("%d %s %q", status, raw, fake.Calls())
	}
}

// Access answers a stranger although the tunnel reaches nobody.
func TestATunnelWithoutAConnectionIsNotProven(t *testing.T) {
	r, fake, _ := cloudRig(t)
	fake.Write("unconnected", "")
	r.declines("PUT", "/api/remote", putCloud, "no_connection")
	if fake.Read("dns-"+cloudHost) != "" {
		t.Error("the name leads there already")
	}
	if status, raw := r.change("PUT", "/api/remote", with2(putCloud, `"anyway":true`)); status != 202 || !r.remoteStatus().Unproven {
		t.Errorf("%d %s", status, raw)
	}
}

// A record whose restart did not happen needs only that.
func TestTheSameTunnelAgainRestarts(t *testing.T) {
	r, fake, _ := cloudRig(t)
	for range 2 {
		restarts := r.service.restarted
		if status, raw := r.change("PUT", "/api/remote", putCloud); status != 202 || r.service.restarted == restarts {
			t.Errorf("%d %s", status, raw)
		}
		r.server.releaseRestart() // it did not come, and its minute is over
	}
	r.declines("PUT", "/api/remote", strings.Replace(putCloud, "me@example.com", "you@example.com", 1), "restart_first")
	creates := 0
	for _, call := range fake.Calls() {
		if strings.HasPrefix(call, "create ") {
			creates++
		}
	}
	if creates != 1 || !fake.Active() {
		t.Errorf("%q", fake.Calls())
	}
}

func TestTheTunnelOfAnotherFolderIsSaidBefore(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.check(fake.Service(t.TempDir()).Start(t.Context(), "/opt/cloudflared"))
	if status, raw := r.change("PUT", "/api/remote", putCloud); status != 409 || !strings.Contains(raw, "another data folder") || len(fake.Calls()) != 0 {
		t.Errorf("%d %s %q", status, raw, fake.Calls())
	}
}

// The file says nothing that the record does not, so forgetting it ends nothing.
func TestForgettingABrokenFileKeepsTheTunnelInUse(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.setUpCloud()
	r.check(os.WriteFile(filepath.Join(remote.TunnelDir(r.dir), "tunnel.json"), []byte("{"), 0o600))
	if status, raw := r.change("DELETE", "/api/remote/leftovers?forget=true", ""); status != 204 {
		t.Errorf("%d %s", status, raw)
	}
	made, err := remote.MadeTunnel(r.dir)
	if err != nil || made == nil || made.ID != cloudflaredtest.ID || !fake.Active() || !cloudflared.HasCredentials(remote.TunnelDir(r.dir)) {
		t.Errorf("%+v %v", made, err)
	}
}

type openToAll struct{}

func (openToAll) Check(*http.Request) (time.Time, error) { return time.Now().Add(time.Hour), nil }

// The setup has to notice a door that lets everybody in.
func TestADoorThatIsOpenIsNoticed(t *testing.T) {
	r, _ := tunnelRig(t)
	r.check(os.RemoveAll(filepath.Join(r.dir, remote.TunnelFolder)))
	if shut, err := r.server.tryDoor(t.Context(), cloudflareSetup{host: cloudHost, origin: tunnelOrigin}, openToAll{}); err == nil {
		shut()
		t.Error("it passes as shut")
	}
}

// The program has only just started when it is asked for its connection, also for a user who saves anyway.
func TestCloudflareWaitsForTheConnection(t *testing.T) {
	for _, more := range []string{`"anyway":false`, `"anyway":true`} {
		r, fake, _ := cloudRig(t)
		connectWait = 10 * time.Second
		fake.Write("unconnected", "")
		answered, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for strings.Count(fake.Read("calls"), " info ") < 2 {
				select {
				case <-answered: // without waiting
					return
				case <-time.After(time.Millisecond):
				}
			}
			fake.Forget("unconnected")
		}()
		if status, raw := r.change("PUT", "/api/remote", with2(putCloud, more)); status != 202 || r.remoteStatus().Unproven {
			t.Errorf("%s: %d %s", more, status, raw)
		}
		close(answered)
		<-done
	}
}

// The list knows which tunnel a name leads to now, or a later refusal would name the wrong origin of a record.
func TestTheNameIsNotedForItsLastTunnel(t *testing.T) {
	r, fake, _ := cloudRig(t)
	r.setUpCloud()
	first := r.server.recordNow().Cloudflare.Tunnel.ID
	r.change("DELETE", "/api/remote", "")
	r.restarted()
	fake.Forget("dns-" + cloudHost)
	r.setUpCloud()
	now := r.server.recordNow().Cloudflare.Tunnel.ID
	names, err := remote.Names(r.dir)
	if err != nil || now == first || !slices.Equal(names, []remote.Name{{Host: cloudHost, Tunnel: now}}) {
		t.Errorf("%+v %v, first %s", names, err, first)
	}
}
