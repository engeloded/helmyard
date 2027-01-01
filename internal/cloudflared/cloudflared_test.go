package cloudflared_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	. "github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/cloudflared/cloudflaredtest"
)

const host = "yard.example.com"

var fresh = Tunnel{Name: "sessionbay-0123abcd", Host: host}

func made() Tunnel { t := fresh; t.ID = cloudflaredtest.ID; return t }

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestATunnelIsMadeRoutedAndDeleted(t *testing.T) {
	t.Setenv("TUNNEL_TOKEN", "of another tunnel")
	t.Setenv("TUNNEL_CONFIG", "of the user")
	fake, folder := cloudflaredtest.New(t), t.TempDir()
	p := fake.Program()
	id, err := p.Create(t.Context(), folder, fresh)
	if err != nil || id != cloudflaredtest.ID || !HasCredentials(folder) {
		t.Fatalf("%q %v", id, err)
	}
	for _, c := range []struct {
		file string
		want Link
	}{{"", LinkDown}, {"runs", LinkUp}, {"ended", LinkDown}, {"unknown", LinkUnknown}} { // one after the other
		if c.file != "" {
			fake.Write(c.file, "")
		}
		if there, link, err := p.Look(t.Context(), folder, made()); err != nil || !there || link != c.want {
			t.Errorf("%s: %v %v %v", c.file, there, link, err)
		}
	}
	for range 2 { // the second time it leads there already
		check(t, p.Route(t.Context(), folder, made()))
	}
	if fake.Read("dns-"+host) != id {
		t.Error("the name does not lead to the tunnel")
	}
	for range 2 { // the second time it is gone already
		check(t, p.Delete(t.Context(), folder, made()))
	}
	if there, link, err := p.Look(t.Context(), folder, made()); err != nil || there || link != LinkUnknown {
		t.Errorf("gone: %v %v %v", there, link, err)
	}
	check(t, p.Delete(t.Context(), folder, fresh)) // by its name
	look, info := "list --id "+id+" --output json", "info --output json "+id
	want := []string{"create --credentials-file --output json sessionbay-0123abcd", look, info, look, info, look, info, look, info, "route dns " + id + " " + host, "route dns " + id + " " + host,
		"delete -f " + id, "delete -f " + id, look, "delete -f sessionbay-0123abcd"}
	if got := fake.Calls(); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := fake.Read("settings"); got != "" {
		t.Errorf("it was given %q", got)
	}
	entries, err := os.ReadDir(folder)
	check(t, err)
	for _, one := range entries {
		if info, err := one.Info(); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", one.Name(), info.Mode(), err)
		}
	}
	check(t, os.WriteFile(filepath.Join(folder, "tunnel.log"), nil, 0o600)) // of launchd
	check(t, RemoveFiles(folder))
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("%v left", entries)
	}
}

// Whatever goes wrong is told apart as far as the user can do something about it, and no error holds what the
// program said.
func TestWhatCloudflaredRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*cloudflaredtest.Fake)
		do   func(context.Context, *Program, string) error
		want func(error) bool
	}{
		"missing":    {func(f *cloudflaredtest.Fake) { f.Forget("cloudflared") }, create, is(ErrMissing)},
		"signed out": {func(f *cloudflaredtest.Fake) { f.Forget("cert.pem") }, create, is(ErrSignedOut)},
		"denied":     {func(f *cloudflaredtest.Fake) { f.Write("deny", "") }, create, other},
		"half":       {func(f *cloudflaredtest.Fake) { f.Write("break", "") }, create, other},
		"name taken": {func(f *cloudflaredtest.Fake) { f.Write("dns-"+host, "elsewhere") }, route, is(ErrNameTaken)},
		"other zone": {func(f *cloudflaredtest.Fake) { f.Write("zone", "example.org") }, route, func(err error) bool {
			var zone *OtherZoneError
			return errors.As(err, &zone) && zone.Made == host+".example.org"
		}},
		"route denied":  {func(f *cloudflaredtest.Fake) { f.Write("deny", "") }, route, other},
		"look denied":   {func(f *cloudflaredtest.Fake) { f.Write("deny", "") }, look, other},
		"a dead tunnel": {func(f *cloudflaredtest.Fake) { f.Forget("tunnel") }, route, other},
		"delete denied": {func(f *cloudflaredtest.Fake) { f.Write("deny", "") }, func(ctx context.Context, p *Program, d string) error { return p.Delete(ctx, d, made()) }, other},
	} {
		fake := cloudflaredtest.New(t)
		fake.Write("tunnel", fresh.Name)
		c.set(fake)
		if err := c.do(t.Context(), fake.Program(), t.TempDir()); err == nil || !c.want(err) || strings.Contains(err.Error(), cloudflaredtest.Planted) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if fake := cloudflaredtest.New(t); true {
		fake.Write("tunnel", fresh.Name)
		fake.Write("dns-"+host, "elsewhere")
		_ = route(t.Context(), fake.Program(), t.TempDir())
		if fake.Read("dns-"+host) != "elsewhere" {
			t.Error("a name of somebody else was taken")
		}
	}
	fake := cloudflaredtest.New(t)
	fake.Write("hang", "")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := create(ctx, fake.Program(), t.TempDir()); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 5*time.Second {
		t.Errorf("%v after %s", err, time.Since(began))
	}
}

func create(ctx context.Context, p *Program, folder string) error {
	_, err := p.Create(ctx, folder, fresh)
	return err
}
func route(ctx context.Context, p *Program, folder string) error { return p.Route(ctx, folder, made()) }

func look(ctx context.Context, p *Program, folder string) error {
	_, _, err := p.Look(ctx, folder, made())
	return err
}

func is(want error) func(error) bool { return func(err error) bool { return errors.Is(err, want) } }
func other(err error) bool {
	return !errors.Is(err, ErrMissing) && !errors.Is(err, ErrSignedOut) && !errors.Is(err, ErrNameTaken) && !errors.Is(err, ErrUnclear)
}

// What stands in a file of ours is not given to the program unless it looks like what we wrote.
func TestTunnelsThatAreNotOurs(t *testing.T) {
	fake := cloudflaredtest.New(t)
	for _, bad := range []Tunnel{
		{}, {Name: "sessionbay", Host: host}, {Name: "--config=x", Host: host}, {Name: "my-tunnel", Host: host}, {ID: "x", Name: fresh.Name, Host: host},
		{ID: "-f", Name: fresh.Name, Host: host}, {Name: fresh.Name}, {Name: fresh.Name, Host: "example"}, {Name: fresh.Name, Host: "-x.example.com"},
		{Name: fresh.Name, Host: "*.example.com"}, {Name: fresh.Name, Host: "a.example.com\nx: y"}, {Name: fresh.Name, Host: "192.0.2.7"},
	} {
		if bad.IsValid() {
			t.Errorf("%+v is valid", bad)
		}
		_, err := fake.Program().Create(t.Context(), t.TempDir(), bad)
		if err == nil || fake.Program().Route(t.Context(), t.TempDir(), bad) == nil || fake.Program().Delete(t.Context(), t.TempDir(), bad) == nil || WriteConfig(t.TempDir(), "/s", bad) == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	if got := fake.Read("calls"); got != "" {
		t.Errorf("it was run: %s", got)
	}
}

func TestTheConfigurationLeadsToTheSocketOnly(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "it's: #a {folder}")
	check(t, os.Mkdir(folder, 0o700))
	socket := filepath.Join(folder, "http.sock")
	check(t, WriteConfig(folder, socket, made()))
	raw, err := os.ReadFile(ConfigPath(folder))
	check(t, err)
	var got struct {
		Tunnel      string
		Credentials string `yaml:"credentials-file"`
		NoUpdate    bool   `yaml:"no-autoupdate"`
		Ingress     []struct{ Hostname, Service string }
	}
	check(t, yaml.Unmarshal(raw, &got))
	if got.Tunnel != cloudflaredtest.ID || got.Credentials != filepath.Join(folder, "credentials.json") || !got.NoUpdate || len(got.Ingress) != 2 ||
		got.Ingress[0].Hostname != host || got.Ingress[0].Service != "unix:"+socket || got.Ingress[1].Hostname != "" || got.Ingress[1].Service != "http_status:404" {
		t.Errorf("%+v", got)
	}
}

func TestTheServiceOfTheTunnel(t *testing.T) {
	fake, folder := cloudflaredtest.New(t), filepath.Join(t.TempDir(), `a "50%" $HOME`)
	s := fake.Service(folder)
	check(t, s.Remove(t.Context())) // none
	check(t, s.Start(t.Context(), "/opt/my programs/cloudflared"))
	if !s.Active(t.Context()) || !strings.Contains(fake.Unit(), "\n"+`ExecStart="/opt/my programs/cloudflared" tunnel --no-autoupdate --grace-period 2s --config "`+
		strings.NewReplacer(`"`, `\"`, "%", "%%", "$", "$$").Replace(folder)+`/config.yml" run`+"\n") {
		t.Errorf("%s", fake.Unit())
	}
	if strings.Contains(fake.Unit(), "--token") {
		t.Error("a secret is in the arguments")
	}
	// The user has one such service. Another data folder's, or a file of the user, is left alone.
	before := fake.Unit()
	foreign := fake.Service(t.TempDir())
	if foreign.Start(t.Context(), "/x") == nil || foreign.Remove(t.Context()) == nil || foreign.Active(t.Context()) || fake.Unit() != before || !fake.Active() {
		t.Error("the service of another data folder was touched")
	}
	check(t, s.Remove(t.Context()))
	if fake.Unit() != "" || fake.Active() || s.Active(t.Context()) {
		t.Error("the service is still there")
	}
	unit := filepath.Join(".config", "systemd", "user", UnitName)
	fake.Write(unit, "[Service]\nExecStart=/usr/bin/true\n")
	if s.Start(t.Context(), "/x") == nil || s.Remove(t.Context()) == nil || !strings.Contains(fake.Unit(), "true") {
		t.Error("a file of the user was touched")
	}
}

func TestTheServiceOnAMac(t *testing.T) {
	home, folder := t.TempDir(), filepath.Join(t.TempDir(), "a & b")
	var calls []string
	loaded := false
	s := &Service{OS: "darwin", Home: home, Folder: folder, UID: 501, Run: func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+args[0])
		switch args[0] {
		case "bootstrap":
			loaded = true
		case "bootout":
			loaded = false
		case "print":
			if !loaded {
				return "", errors.New("exit status 113")
			}
			return "\tpid = 42\n", nil
		}
		return "", nil
	}}
	check(t, s.Start(t.Context(), "/opt/homebrew/bin/cloudflared"))
	plist, err := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", Label+".plist"))
	check(t, err)
	if !strings.Contains(string(plist), "a &amp; b/config.yml</string>") || !s.Active(t.Context()) ||
		!regexp.MustCompile(`(?s)<string>/usr/bin/env</string>\s*<string>-u</string>\s*<string>TUNNEL_TOKEN</string>.*<string>/opt/homebrew/bin/cloudflared</string>`).Match(plist) {
		t.Errorf("%s", plist)
	}
	other := *s
	other.Folder = t.TempDir()
	if other.Remove(t.Context()) == nil || !loaded {
		t.Error("the job of another data folder was touched")
	}
	check(t, s.Remove(t.Context()))
	if _, err := os.Stat(filepath.Join(home, "Library", "LaunchAgents", Label+".plist")); loaded || !os.IsNotExist(err) {
		t.Errorf("still there: %q", calls)
	}
}

func TestWhatIsSaidOfConnections(t *testing.T) {
	fake := cloudflaredtest.New(t)
	fake.Write("tunnel", fresh.Name)
	for answer, want := range map[string]Link{
		`{"conns":null}`: LinkDown, `{"conns":[]}`: LinkDown, `{"conns":[{"conns":null}]}`: LinkDown,
		`{"conns":[{"conns":[{"is_pending_reconnect":true},{"is_pending_reconnect":false}]}]}`: LinkUp,
		`{}`: LinkUnknown, `{"conns":[{}]}`: LinkUnknown, `{"conns":"some"}`: LinkUnknown, `no JSON`: LinkUnknown, ``: LinkUnknown,
	} {
		fake.Write("info", answer)
		if there, link, err := fake.Program().Look(t.Context(), t.TempDir(), made()); err != nil || !there || link != want {
			t.Errorf("%s: %v %v %v", answer, there, link, err)
		}
	}
}
