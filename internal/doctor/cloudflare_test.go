package doctor_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/cloudflared/cloudflaredtest"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/remote"
)

const cloudAt = "https://sessionbay.example.com"

var ourTunnel = cloudflared.Tunnel{ID: cloudflaredtest.ID, Name: "sessionbay-0a1b2c3d", Host: "sessionbay.example.com"}

func cloudRecord() remote.Record {
	rule := access.Rule{Team: "my-team", Audience: strings.Repeat("a", 64), Email: "me@example.com"}
	return remote.Record{Way: remote.Cloudflare, Origin: cloudAt, Cloudflare: &remote.Tunnelled{Rule: rule, Tunnel: ourTunnel}}
}

// onCloudflare is a healthy host with a fake cloudflared and its systemd. No test looks for the real one.
func onCloudflare(t *testing.T) (*machine, *cloudflaredtest.Fake) {
	t.Helper()
	m, fake := healthy(t), cloudflaredtest.New(t)
	if err := remote.PrepareTunnel(m.DataDir); err != nil {
		t.Fatal(err)
	}
	m.Cloudflared, m.Tunnel = fake.Program(), fake.Service(remote.TunnelDir(m.DataDir))
	return m, fake
}

func startOurs(t *testing.T, m *machine, fake *cloudflaredtest.Fake) {
	t.Helper()
	if err := m.Tunnel.Start(context.Background(), filepath.Join(fake.Dir(), "cloudflared")); err != nil {
		t.Fatal(err)
	}
}

func listenTunnel(t *testing.T, m *machine) {
	t.Helper()
	l, err := remote.ListenTunnel(m.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
}

func TestTheTunnelOfCloudflare(t *testing.T) {
	gone := &cloudflared.Program{Find: func() (string, error) { return "", cloudflared.ErrMissing }}
	other := ourTunnel
	other.Name = "sessionbay-99999999"
	for _, c := range []struct {
		name            string
		record          bool
		made            *cloudflared.Tunnel
		broken          string
		missing         bool
		started, socket bool
		stopped         bool // the daemon does not run
		level           doctor.Level
		said, fix       string
	}{
		{name: "all well", record: true, made: &ourTunnel, started: true, socket: true},
		{name: "nothing set up"},
		{name: "not installed", record: true, made: &ourTunnel, missing: true, level: doctor.Warn, said: cloudAt + " does not work", fix: "sessionbay remote off"},
		{name: "no service", record: true, made: &ourTunnel, socket: true, level: doctor.Warn, said: "does not run", fix: "sessionbay remote"},
		{name: "no socket", record: true, made: &ourTunnel, started: true, level: doctor.Warn, said: "socket", fix: "restart"},
		{name: "no socket without a daemon", record: true, made: &ourTunnel, started: true, stopped: true},
		{name: "left over", made: &ourTunnel, level: doctor.Warn, said: cloudAt + " may still be at Cloudflare", fix: "sessionbay remote off"},
		{name: "another beside the record", record: true, made: &other, started: true, socket: true, level: doctor.Warn,
			said: "still be at Cloudflare", fix: "sessionbay remote off"},
		{name: "a file that cannot be read", broken: "{", level: doctor.Warn, said: "tunnel.json", fix: "cloudflared tunnel list"},
	} {
		m, fake := onCloudflare(t)
		if c.record {
			if err := remote.Save(m.DataDir, cloudRecord()); err != nil {
				t.Fatal(err)
			}
		}
		if c.made != nil {
			if err := remote.SaveTunnel(m.DataDir, *c.made); err != nil {
				t.Fatal(err)
			}
		}
		if c.broken != "" {
			if err := os.WriteFile(filepath.Join(remote.TunnelDir(m.DataDir), "tunnel.json"), []byte(c.broken), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if c.started {
			startOurs(t, m, fake)
		}
		if c.socket {
			listenTunnel(t, m)
		}
		if c.missing {
			m.Cloudflared = gone
		}
		var daemon *doctor.Running
		if !c.stopped {
			daemon = &doctor.Running{Version: "1.0.0", Commit: "abc"}
		}
		checks := slices.DeleteFunc(m.Host.Checks(context.Background(), daemon), func(c doctor.Check) bool { return c.Area != "remote access" })
		switch {
		case len(fake.Calls()) > 0:
			t.Errorf("%s: asked cloudflared %q", c.name, fake.Calls())
		case c.level == "" && len(checks) > 0:
			t.Errorf("%s: %+v", c.name, checks)
		case c.level == "":
		case len(checks) != 1:
			t.Errorf("%s: %+v", c.name, checks)
		case checks[0].Level != c.level || !strings.Contains(checks[0].Message, c.said) || !strings.Contains(checks[0].Fix, c.fix):
			t.Errorf("%s: %+v", c.name, checks[0])
		}
	}
}

// A newer version of the record may name the tunnel, so it is not called left over.
func TestNoTunnelIsLeftBesideANewerRecord(t *testing.T) {
	m, _ := onCloudflare(t)
	if err := remote.SaveTunnel(m.DataDir, ourTunnel); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.DataDir, remote.RecordFile), []byte(`{"version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Host.Checks(context.Background(), nil) {
		if c.Area == "remote access" {
			t.Errorf("%+v", c)
		}
	}
}

func TestOneLineForTheAddressOfATunnel(t *testing.T) {
	m, _ := onCloudflare(t)
	if err := remote.Save(m.DataDir, cloudRecord()); err != nil {
		t.Fatal(err)
	}
	answer := `{"way":"cloudflare","origin":"` + cloudAt + `","in_force":true,"warning":"the program of the tunnel does not run"}`
	checks := doctor.Run(t.Context(), doctor.Options{API: remoteAnswers{answers{"GET /api/remote": answer}, nil}, Host: &m.Host, NoAgents: true, Timing: quick})
	checks = slices.DeleteFunc(checks, func(c doctor.Check) bool { return c.Area != "remote access" })
	if len(checks) != 1 || checks[0].Level != doctor.Warn {
		t.Errorf("%+v", checks)
	}
}
