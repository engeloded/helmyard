package install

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
	"github.com/engeloded/sessionbay/internal/remote"
)

const (
	tunnelHost    = "sessionbay.example.com"
	deleteTunnel  = "cloudflared tunnel delete -f " + cloudflaredtest.ID
	tunnelJSON    = "tunnel/tunnel.json"
	tunnelDeleted = "delete -f " + cloudflaredtest.ID
)

var madeTunnel = cloudflared.Tunnel{ID: cloudflaredtest.ID, Name: "sessionbay-0a1b2c3d", Host: tunnelHost}

// withTunnel is an installed SessionBay with an address through a fake Cloudflare, whose service runs.
func withTunnel(t *testing.T) (*rig, *cloudflaredtest.Fake) {
	t.Helper()
	r := newRig(t)
	r.check(r.install())
	fake := cloudflaredtest.New(t)
	r.host.Cloudflared, r.host.Tunnel = fake.Program(), fake.Service
	data := r.paths().data
	r.check(remote.PrepareTunnel(data))
	r.check(remote.SaveTunnel(data, madeTunnel))
	r.check(remote.SaveNames(data, []remote.Name{{Host: "old.example.com"}, {Host: tunnelHost, Tunnel: madeTunnel.ID}}))
	rule := access.Rule{Team: "my-team", Audience: strings.Repeat("a", 64), Email: "me@example.com"}
	r.check(remote.Save(data, remote.Record{Way: remote.Cloudflare, Origin: "https://" + tunnelHost,
		Cloudflare: &remote.Tunnelled{Rule: rule, Tunnel: madeTunnel}}))
	r.write(filepath.Join(remote.TunnelDir(data), "credentials.json"), "made up")
	fake.Write("tunnel", madeTunnel.Name)
	r.check(fake.Service(remote.TunnelDir(data)).Start(context.Background(), filepath.Join(fake.Dir(), "cloudflared")))
	r.out.Reset()
	return r, fake
}

func (r *rig) has(name string) bool {
	_, err := os.Lstat(filepath.Join(r.paths().data, name))
	return err == nil
}

func (r *rig) unsaid(what string, all ...string) {
	r.t.Helper()
	for _, one := range all {
		if strings.Contains(r.out.String(), one) {
			r.t.Errorf("%s: %q in %s", what, one, r.out.String())
		}
	}
}

func TestUninstallTakesAwayTheTunnel(t *testing.T) {
	r, fake := withTunnel(t)
	r.check(r.uninstall(Removal{}))
	if fake.Active() || fake.Unit() != "" || !slices.Equal(fake.Calls(), []string{tunnelDeleted}) {
		t.Errorf("%v %q %q", fake.Active(), fake.Unit(), fake.Calls())
	}
	for _, name := range []string{remote.RecordFile, tunnelJSON, "tunnel/credentials.json", "tunnel/setup.yml"} {
		if r.has(name) {
			t.Errorf("%s is kept", name)
		}
	}
	r.said("undone", "tunnel for "+tunnelHost+" was deleted", "DNS record of "+tunnelHost, "DNS record of old.example.com", "Access application", "cert.pem stays", "SessionBay is uninstalled")
	r.unsaid("undone", "warning", "proxy", "tailscale")
	r.check(r.uninstall(Removal{})) // twice
	if len(fake.Calls()) != 1 {
		t.Errorf("%q", fake.Calls())
	}
}

func TestUninstallPurgesAfterTheTunnelIsGone(t *testing.T) {
	r, fake := withTunnel(t)
	r.check(r.uninstallPurging())
	if fake.Unit() != "" || !slices.Equal(fake.Calls(), []string{tunnelDeleted}) || r.has("tunnel") {
		t.Errorf("%q %q %v", fake.Unit(), fake.Calls(), r.has("tunnel"))
	}
	r.said("purged", "was deleted", "DNS record of "+tunnelHost)
}

func TestUninstallTakesAwayATunnelThatWasLeft(t *testing.T) {
	r, fake := withTunnel(t)
	r.check(remote.Remove(r.paths().data))
	r.check(r.uninstall(Removal{}))
	if fake.Unit() != "" || !slices.Equal(fake.Calls(), []string{tunnelDeleted}) || r.has(tunnelJSON) {
		t.Errorf("%q %q", fake.Unit(), fake.Calls())
	}
}

// The service goes all the same, or it would start again and again.
func TestUninstallGoesOnWhenCloudflareCannot(t *testing.T) {
	for name, before := range map[string]func(*rig, *cloudflaredtest.Fake){
		"denied":     func(_ *rig, f *cloudflaredtest.Fake) { f.Write("deny", "") },
		"signed out": func(_ *rig, f *cloudflaredtest.Fake) { f.Forget("cert.pem") },
		"missing":    func(_ *rig, f *cloudflaredtest.Fake) { f.Forget("cloudflared") },
		"no program": func(r *rig, _ *cloudflaredtest.Fake) { r.host.Cloudflared = nil },
	} {
		for _, purged := range []bool{false, true} {
			r, fake := withTunnel(t)
			before(r, fake)
			if purged {
				r.check(r.uninstallPurging())
				r.said(name, "--purge deleted the data folder with the tunnel's credentials", deleteTunnel)
			} else {
				r.check(r.uninstall(Removal{}))
				if !r.has(tunnelJSON) || !r.has("tunnel/credentials.json") || !r.has(remote.RecordFile) {
					t.Errorf("%s: what names the tunnel is gone", name)
				}
			}
			r.said(name, "could not delete", deleteTunnel, "DNS record of "+tunnelHost, "Once the tunnel is deleted", "SessionBay is uninstalled")
			r.unsaid(name, "cert.pem stays", "was deleted", cloudflaredtest.Planted)
			if fake.Unit() != "" || fake.Active() {
				t.Errorf("%s: the service stays", name)
			}
		}
	}
}

func TestPurgeWaitsForTheServiceOfTheTunnel(t *testing.T) {
	r, fake := withTunnel(t)
	fake.Break(true)
	if err := r.uninstallPurging(); err == nil || !strings.Contains(err.Error(), "--purge") {
		t.Fatalf("%v", err)
	}
	// Nothing at Cloudflare goes while the program of the tunnel may run.
	if len(fake.Calls()) != 0 || !r.has(tunnelJSON) || !r.has("tunnel/credentials.json") || !r.has(remote.RecordFile) {
		t.Errorf("%q", fake.Calls())
	}
	r.said("broken", "systemctl --user disable --now "+cloudflared.UnitName)
	fake.Break(false)
	r.check(r.uninstallPurging())
	if fake.Unit() != "" || r.has("tunnel") {
		t.Errorf("run again: %q", fake.Unit())
	}
}

func TestUninstallKeepsTheTunnelWhoseServiceItCannotStop(t *testing.T) {
	r, fake := withTunnel(t)
	fake.Break(true)
	r.check(r.uninstall(Removal{}))
	if len(fake.Calls()) != 0 || !r.has(tunnelJSON) || !r.has(remote.RecordFile) {
		t.Errorf("%q", fake.Calls())
	}
	r.said("broken", "disable --now "+cloudflared.UnitName, deleteTunnel, "SessionBay is uninstalled")
}

// A user has one service of a tunnel. One of another data folder stays, and does not run ours.
func TestUninstallLeavesTheTunnelOfAnotherFolder(t *testing.T) {
	r, fake := withTunnel(t)
	r.check(fake.Service(remote.TunnelDir(r.paths().data)).Remove(context.Background()))
	r.check(fake.Service(t.TempDir()).Start(context.Background(), filepath.Join(fake.Dir(), "cloudflared")))
	unit := fake.Unit()
	r.check(r.uninstallPurging())
	if fake.Unit() != unit || !slices.Equal(fake.Calls(), []string{tunnelDeleted}) || r.has("tunnel") {
		t.Errorf("%q %q", fake.Unit(), fake.Calls())
	}
}

func TestUninstallWithATunnelFileThatCannotBeRead(t *testing.T) {
	for _, purged := range []bool{false, true} {
		r, fake := withTunnel(t)
		r.check(remote.Remove(r.paths().data))
		r.write(filepath.Join(r.paths().data, tunnelJSON), "{")
		if purged {
			r.check(r.uninstallPurging())
			r.said("unread", "--purge deletes it")
			if at, ask := strings.Index(r.out.String(), "cloudflared tunnel list"), strings.Index(r.out.String(), `Type "delete"`); at < 0 || at > ask {
				t.Errorf("warned too late:\n%s", r.out.String())
			}
		} else {
			r.check(r.uninstall(Removal{}))
			if !r.has(tunnelJSON) {
				t.Error("the file is gone")
			}
		}
		r.said("unread", tunnelJSON+" cannot be read", "cloudflared tunnel list")
		r.unsaid("unread", "tailscale")
		if fake.Unit() != "" || len(fake.Calls()) != 0 {
			t.Errorf("%q %q", fake.Unit(), fake.Calls())
		}
	}
}

// The record cannot be read, and the file of the tunnel still names it.
func TestUninstallWithARecordThatCannotBeRead(t *testing.T) {
	r, fake := withTunnel(t)
	r.write(filepath.Join(r.paths().data, remote.RecordFile), "{")
	r.check(r.uninstall(Removal{}))
	r.said("record", remote.RecordFile+" cannot be read", "cloudflared tunnel list", "was deleted")
	if fake.Unit() != "" || !slices.Equal(fake.Calls(), []string{tunnelDeleted}) {
		t.Errorf("%q %q", fake.Unit(), fake.Calls())
	}
}

// A service of ours is taken away also when the files that named the tunnel are gone.
func TestUninstallTakesAwayAServiceWithoutFiles(t *testing.T) {
	r, fake := withTunnel(t)
	r.check(remote.Remove(r.paths().data))
	r.check(remote.ForgetTunnel(r.paths().data))
	r.check(remote.SaveNames(r.paths().data, nil))
	r.check(r.uninstall(Removal{}))
	if fake.Unit() != "" || len(fake.Calls()) != 0 {
		t.Errorf("%q %q", fake.Unit(), fake.Calls())
	}
	r.unsaid("nothing to say", "cert.pem", "warning")
}

func TestUninstallTakesAwayATunnelMadeWhileItAsked(t *testing.T) {
	r, fake := withTunnel(t)
	data := r.paths().data
	r.check(remote.Remove(data))
	r.check(remote.ForgetTunnel(data))
	r.host.In, r.host.lines = askedNow(func() string {
		r.check(remote.SaveTunnel(data, madeTunnel))
		return "delete\n"
	}), nil
	r.check(r.uninstall(Removal{Purge: true}))
	if !slices.Equal(fake.Calls(), []string{tunnelDeleted}) || fake.Unit() != "" {
		t.Errorf("%q", fake.Calls())
	}
}

// A name that SessionBay never led anywhere is somebody else's: nobody is told to delete it.
func TestUninstallNamesOnlyWhatItMade(t *testing.T) {
	r, _ := withTunnel(t)
	r.check(remote.Remove(r.paths().data))
	r.check(remote.SaveNames(r.paths().data, nil))
	r.check(r.uninstall(Removal{}))
	r.said("not led", "was deleted at Cloudflare", "cert.pem stays")
	r.unsaid("not led", "DNS record")
}
