package doctor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

const (
	tailAt     = "https://" + tailscaletest.Name + ":7443"
	tailTarget = "http://127.0.0.1:7171"
)

// The fake stands in for the program in every case: no test looks for the real one.
func TestTheEntryOfTailscale(t *testing.T) {
	place := tailscale.Place{Name: tailscaletest.Name, Port: 7443, To: "7171"}
	record := &remote.Record{Way: remote.Tailscale, Origin: tailAt, Tailscale: &remote.Served{Place: place, Made: true}}
	served := func(f *tailscaletest.Fake) { f.Write("at-7443", tailTarget) }
	for _, c := range []struct {
		name      string
		record    *remote.Record
		left      []tailscale.Place
		before    func(*tailscaletest.Fake)
		missing   bool
		os        string
		level     doctor.Level
		said, fix string
	}{
		{name: "all well", record: record, before: served},
		{name: "nothing set up", before: func(f *tailscaletest.Fake) { f.Write("hang", "") }},
		{name: "gone", record: record, level: doctor.Warn, said: "does not serve " + tailAt, fix: "sessionbay remote"},
		{name: "foreign", record: record, before: func(f *tailscaletest.Fake) { f.Write("at-7443", "http://127.0.0.1:3000") },
			level: doctor.Warn, said: "something else", fix: "sessionbay remote"},
		{name: "public", record: record, before: func(f *tailscaletest.Fake) {
			f.Write("serve", `{"AllowFunnel":{"`+tailscaletest.Name+`:7443":true}}`)
		}, level: doctor.Fail, said: "Funnel", fix: "tailscale funnel status"},
		{name: "signed out", record: record, before: func(f *tailscaletest.Fake) { f.Write("status", `{"BackendState":"NeedsLogin"}`) },
			level: doctor.Warn, said: "signed in", fix: "sudo tailscale up"},
		{name: "off on a Mac", record: record, os: "darwin", before: func(f *tailscaletest.Fake) { f.Write("status", `{"BackendState":"Stopped"}`) },
			level: doctor.Warn, said: "turned off", fix: "Tailscale app"},
		{name: "no certificates", record: record, before: func(f *tailscaletest.Fake) {
			f.Write("status", `{"BackendState":"Running","Self":{"DNSName":"`+tailscaletest.Name+`."}}`)
		}, level: doctor.Warn, said: "certificates", fix: "admin/dns"},
		{name: "renamed", record: record, before: func(f *tailscaletest.Fake) { f.Rename("other.tail1234.ts.net") },
			level: doctor.Warn, said: "other.tail1234.ts.net", fix: "sessionbay remote"},
		{name: "not installed", record: record, missing: true, level: doctor.Warn, said: "not found", fix: "sessionbay remote off"},
		{name: "slow", record: record, before: func(f *tailscaletest.Fake) { f.Write("hang", "") }, level: doctor.Warn, said: "did not answer", fix: "tailscale status"},
		{name: "unclear", record: record, before: func(f *tailscaletest.Fake) { f.Write("status", "{") }, level: doctor.Warn, said: "did not answer"},
		{name: "left over", left: []tailscale.Place{place}, before: served, level: doctor.Warn, said: "still served", fix: place.OffCommand()},
		{name: "left and changed", left: []tailscale.Place{place}, before: func(f *tailscaletest.Fake) {
			f.Write("serve", `{"TCP":{"7443":{"TCPForward":"127.0.0.1:7171"}}}`)
		}, level: doctor.Warn, said: "still leads to SessionBay", fix: place.OffCommand()},
		{name: "left, but gone", left: []tailscale.Place{place}},
		{name: "left and not to be seen", left: []tailscale.Place{place}, missing: true, level: doctor.Warn, said: "may still", fix: place.OffCommand()},
		{name: "on the list and in the record", record: record, left: []tailscale.Place{place}, before: served},
	} {
		m, fake := healthy(t), tailscaletest.New(t)
		if err := os.MkdirAll(m.DataDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if c.record != nil {
			if err := remote.Save(m.DataDir, *c.record); err != nil {
				t.Fatal(err)
			}
		}
		if err := remote.SaveUndo(m.DataDir, c.left); err != nil {
			t.Fatal(err)
		}
		if c.before != nil {
			c.before(fake)
		}
		m.OS, m.Tailscale, m.TailscaleWait = "linux", fake.Program(), 5*time.Second
		if c.os != "" {
			m.OS = c.os
		}
		if c.name == "slow" || c.name == "nothing set up" {
			m.TailscaleWait = 100 * time.Millisecond
		}
		if c.missing {
			m.Tailscale = &tailscale.Program{Find: func() (string, error) { return "", tailscale.ErrMissing }}
		}
		start := time.Now()
		checks := m.Checks(context.Background(), nil)
		checks = slices.DeleteFunc(checks, func(c doctor.Check) bool { return c.Area != "remote access" })
		switch {
		case len(fake.Changes()) > 0 || time.Since(start) > 20*time.Second:
			t.Errorf("%s: %q after %s", c.name, fake.Changes(), time.Since(start))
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

func TestAListThatCannotBeReadIsSaid(t *testing.T) {
	m := healthy(t)
	m.Tailscale = tailscaletest.New(t).Program()
	if err := os.MkdirAll(m.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.DataDir, remote.UndoFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	checks := m.Checks(context.Background(), nil)
	if !slices.ContainsFunc(checks, func(c doctor.Check) bool {
		return c.Area == "remote access" && strings.Contains(c.Message, remote.UndoFile)
	}) {
		t.Errorf("%+v", checks)
	}
}

// Each address has one line, and one that does not work is not called good by the daemon, which cannot see that.
func TestOneLineForEachAddress(t *testing.T) {
	place := tailscale.Place{Name: tailscaletest.Name, Port: 7443, To: "7171"}
	other := tailscale.Place{Name: tailscaletest.Name, Port: 443, To: "7171"}
	for name, c := range map[string]struct {
		status string
		answer string
		left   []tailscale.Place
		want   []string
	}{
		"turned off": {`{"BackendState":"Stopped"}`, `{"way":"tailscale","origin":"` + tailAt + `","in_force":true}`, nil, []string{"turned off"}},
		"a leftover beside a warning": {tailscaletest.Up, `{"way":"tailscale","origin":"` + tailAt + `","in_force":true,"warning":"it is closed"}`,
			[]tailscale.Place{other}, []string{other.Origin() + " is still served", "it is closed"}},
		"the ports the other way round": {tailscaletest.Up, `{"way":"tailscale","origin":"` + other.Origin() + `","in_force":true,"warning":"it is closed"}`,
			[]tailscale.Place{place}, []string{place.Origin() + " is still served", "it is closed"}},
	} {
		place := place
		if strings.HasPrefix(name, "the ports") {
			place = other
		}
		fake := tailscaletest.New(t)
		fake.Write("status", c.status)
		fake.Write("at-7443", tailTarget)
		fake.Write("at-443", tailTarget)
		m := healthy(t)
		m.Tailscale = fake.Program()
		if err := os.MkdirAll(m.DataDir, 0o700); err != nil {
			t.Fatal(err)
		}
		record := remote.Record{Way: remote.Tailscale, Origin: place.Origin(), Tailscale: &remote.Served{Place: place, Made: true}}
		if err := errors.Join(remote.Save(m.DataDir, record), remote.SaveUndo(m.DataDir, c.left)); err != nil {
			t.Fatal(err)
		}
		checks := doctor.Run(t.Context(), doctor.Options{API: remoteAnswers{answers{"GET /api/remote": c.answer}, nil}, Host: &m.Host, NoAgents: true, Timing: quick})
		checks = slices.DeleteFunc(checks, func(c doctor.Check) bool { return c.Area != "remote access" })
		if len(checks) != len(c.want) {
			t.Fatalf("%s: %+v", name, checks)
		}
		for i, want := range c.want {
			if checks[i].Level == doctor.OK || !strings.Contains(checks[i].Message, want) {
				t.Errorf("%s: %+v, not %q", name, checks[i], want)
			}
		}
	}
}
