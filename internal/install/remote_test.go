package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

const tailTarget = "http://127.0.0.1:7171"

func place(port int) tailscale.Place {
	return tailscale.Place{Name: tailscaletest.Name, Port: port, To: "7171"}
}

// withTailscale is an installed SessionBay with an address through a fake Tailscale. made is that of the record.
func withTailscale(t *testing.T, made bool) (*rig, *tailscaletest.Fake) {
	r := newRig(t)
	r.check(r.install())
	fake := tailscaletest.New(t)
	r.host.Tailscale = fake.Program()
	fake.Write("at-7443", tailTarget)
	at := place(7443)
	data := r.paths().data
	r.check(os.MkdirAll(data, 0o700))
	r.check(remote.Save(data, remote.Record{Way: remote.Tailscale, Origin: at.Origin(), Tailscale: &remote.Served{Place: at, Made: made}}))
	return r, fake
}

func (r *rig) uninstallPurging() error {
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	return r.uninstall(Removal{Purge: true})
}

func (r *rig) said(what string, all ...string) {
	r.t.Helper()
	for _, one := range all {
		if !strings.Contains(r.out.String(), one) {
			r.t.Errorf("%s: no %q in %s", what, one, r.out.String())
		}
	}
}

func TestUninstallTakesAwayWhatTailscaleServes(t *testing.T) {
	r, fake := withTailscale(t, true)
	r.check(remote.SaveUndo(r.paths().data, []tailscale.Place{place(443)})) // of an earlier change
	fake.Write("at-443", tailTarget)
	r.check(r.uninstall(Removal{}))
	if fake.At("7443") != "" || fake.At("443") != "" {
		t.Errorf("still served: %q", fake.Changes())
	}
	r.said("undone", "does not serve "+place(7443).Origin()+" any more", "does not serve "+place(443).Origin())
	for _, name := range []string{remote.RecordFile, remote.UndoFile} {
		if _, err := os.Stat(filepath.Join(r.paths().data, name)); err == nil {
			t.Errorf("%s is kept", name)
		}
	}
	// Twice.
	before := len(fake.Changes())
	r.check(r.uninstall(Removal{}))
	if len(fake.Changes()) != before || strings.Contains(r.out.String(), "proxy") {
		t.Errorf("%q\n%s", fake.Changes(), r.out.String())
	}
}

func TestUninstallLeavesWhatIsNotOurs(t *testing.T) {
	for name, c := range map[string]struct {
		made   bool
		before func(*tailscaletest.Fake)
		said   string
	}{
		"the user had it": {false, func(*tailscaletest.Fake) {}, "before SessionBay"},
		// The daemon keeps what the record names, also when a change that stopped half way listed it.
		"the user had it, and it is on the list": {false, nil, "before SessionBay"},
		"another name now":                       {true, func(f *tailscaletest.Fake) { f.Rename("new.example.com") }, "works again. Take it away then: " + place(7443).OffCommand()},
		"something else now":                     {true, func(f *tailscaletest.Fake) { f.Write("at-7443", "http://127.0.0.1:3000") }, "something else"},
		"made public by user":                    {true, func(f *tailscaletest.Fake) { f.Write("serve", `{"AllowFunnel":{"`+tailscaletest.Name+`:7443":true}}`) }, "something else"},
		"changed, and leads here": {true, func(f *tailscaletest.Fake) {
			f.Write("serve", `{"TCP":{"7443":{"TCPForward":"127.0.0.1:7171"}}}`)
		}, place(7443).OffCommand()},
	} {
		r, fake := withTailscale(t, c.made)
		if c.before != nil {
			c.before(fake)
		} else {
			r.check(remote.SaveUndo(r.paths().data, []tailscale.Place{place(7443)}))
		}
		had := fake.At("7443")
		r.check(r.uninstall(Removal{}))
		if len(fake.Changes()) != 0 || fake.At("7443") != had {
			t.Errorf("%s: %q", name, fake.Changes())
		}
		r.said(name, c.said)
	}
}

// What cannot be undone is named with its command, and stays on the list unless the data goes.
func TestUninstallGoesOnWhenTailscaleCannot(t *testing.T) {
	for name, before := range map[string]func(*rig, *tailscaletest.Fake){
		"denied":  func(_ *rig, f *tailscaletest.Fake) { f.Write("deny", "") },
		"broken":  func(_ *rig, f *tailscaletest.Fake) { f.Write("serve", "{") },
		"missing": func(r *rig, _ *tailscaletest.Fake) { r.host.Tailscale = nil },
	} {
		for _, purged := range []bool{false, true} {
			r, fake := withTailscale(t, true)
			before(r, fake)
			data := r.paths().data
			if purged {
				r.check(r.uninstallPurging())
				r.said(name, "tailscale serve --https=7443 off", "--purge deleted SessionBay's list")
				continue
			}
			r.check(r.uninstall(Removal{}))
			r.said(name, "could not", "tailscale serve --https=7443 off", "SessionBay is uninstalled")
			if left, err := remote.ToUndo(data); err != nil || !slices.Equal(left, []tailscale.Place{place(7443)}) {
				t.Errorf("%s: %v %v", name, left, err)
			}
			if record, err := remote.Load(data); err != nil || record == nil {
				t.Errorf("%s: the record is gone: %v", name, err)
			}
		}
	}
}

// What cannot be read is said before --purge is agreed to, since it goes with the data.
func TestPurgeSaysThatAListIsUnread(t *testing.T) {
	for _, file := range []string{remote.UndoFile, remote.RecordFile} {
		r, fake := withTailscale(t, true)
		r.write(filepath.Join(r.paths().data, file), "{")
		r.host.In = strings.NewReader("no\n")
		if err := r.uninstall(Removal{Purge: true}); err == nil || len(fake.Changes()) != 0 {
			t.Errorf("%s: %v %q", file, err, fake.Changes())
		}
		r.said(file, file, "tailscale serve status")
		if at, warned := strings.Index(r.out.String(), "tailscale serve status"), strings.Index(r.out.String(), `Type "delete"`); at > warned {
			t.Errorf("%s: warned too late:\n%s", file, r.out.String())
		}
	}
}

func TestUninstallKeepsTheWordOnAProxy(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.check(os.MkdirAll(r.paths().data, 0o700))
	r.check(remote.Save(r.paths().data, remote.Record{Way: remote.Other, Origin: "https://h.example.com"}))
	r.check(r.uninstall(Removal{}))
	r.said("other", "Your own proxy or tunnel is not changed")
}

// The files that name what is to undo can be broken, and the data is kept.
func TestUninstallSaysWhatItCannotRead(t *testing.T) {
	for _, file := range []string{remote.RecordFile, remote.UndoFile} {
		r, _ := withTailscale(t, true)
		r.check(os.WriteFile(filepath.Join(r.paths().data, file), []byte("{"), 0o600))
		r.check(r.uninstall(Removal{}))
		r.said(file, file+" cannot be read", "tailscale serve status")
		if strings.Contains(r.out.String(), "--purge deletes it") {
			t.Errorf("%s: %s", file, r.out.String())
		}
	}
}

type askedNow func() string

func (f askedNow) Read(p []byte) (int, error) { return copy(p, f()), nil }

// The questions can stand for a while, and the daemon still runs then.
func TestUninstallTakesAwayWhatWasSetUpWhileItAsked(t *testing.T) {
	r, fake := withTailscale(t, true)
	r.host.In, r.host.lines = askedNow(func() string {
		fake.Write("at-443", tailTarget)
		r.check(remote.SaveUndo(r.paths().data, []tailscale.Place{place(443)}))
		return "delete\n"
	}), nil
	r.check(r.uninstall(Removal{Purge: true}))
	if fake.At("443") != "" || fake.At("7443") != "" {
		t.Errorf("still served: %q", fake.Changes())
	}
}
