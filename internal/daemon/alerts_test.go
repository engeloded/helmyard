package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestAlertChannels(t *testing.T) {
	for name, c := range map[string]struct {
		browser, phone bool
		origins        []string
		transports     int
		contact        string
	}{
		"nothing":        {},
		"bell":           {browser: true, transports: 1},
		"both":           {browser: true, phone: true, origins: []string{"http://a.example", "https://b.example"}, transports: 2, contact: "https://b.example"},
		"phone only":     {phone: true, origins: []string{"https://b.example"}, transports: 1, contact: "https://b.example"},
		"no https there": {browser: true, phone: true, origins: []string{"http://a.example"}, transports: 2, contact: publicContact},
		"no origins":     {phone: true, transports: 1, contact: publicContact},
	} {
		d := &Daemon{dataDir: t.TempDir()}
		cfg := &config.Config{Alerts: config.Alerts{Browser: c.browser, Phone: c.phone}, AllowedOrigins: c.origins}
		out, push, err := d.alerts(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != c.transports || (push != nil) != c.phone {
			t.Errorf("%s: %d transports, push %v", name, len(out), push != nil)
		}
		if got := d.webPush(cfg, nil, notifier.PushKeys{}).Contact; c.phone && got != c.contact {
			t.Errorf("%s: contact %q", name, got)
		}
		_, err = os.Stat(filepath.Join(d.dataDir, "webpush.json"))
		if (err == nil) != c.phone {
			t.Errorf("%s: keys made: %v", name, err == nil)
		}
	}
	record := &remote.Record{Way: remote.Other, Origin: "https://yard.example"}
	d := &Daemon{dataDir: t.TempDir()}
	out, _, err := d.alerts(&config.Config{Alerts: config.Alerts{Phone: true}}, record)
	if err != nil {
		t.Fatal(err)
	}
	if push := out[0].(*notifier.WebPush); push.Contact() != record.Origin || push.PublicKey() == "" {
		t.Errorf("with a remote access: contact %q", push.Contact())
	}
	if !d.webPush(&config.Config{Alerts: config.Alerts{HideTitles: true}}, record, notifier.PushKeys{}).HideTitles {
		t.Error("titles that are to be hidden are sent")
	}
}

func TestALostMessageObeysItsSwitch(t *testing.T) {
	ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	d := &Daemon{}
	if d.bell, err = notifier.NewInApp(0, ledger); err != nil {
		t.Fatal(err)
	}
	if d.switches, err = notifier.NewSwitches(ledger); err != nil {
		t.Fatal(err)
	}
	lost := func(id string) {
		d.undelivered(true)(mail.Failure{Mail: store.Mail{ID: id}, To: "b", Says: "it is gone"})
	}
	set := func(kind marker.Kind, on bool) {
		t.Helper()
		if err := d.switches.Set(kind, on); err != nil {
			t.Fatal(err)
		}
	}
	set(marker.Message, false) // finished turns, which this is not
	lost("1")
	set(notifier.Undelivered, false)
	lost("2")
	set(notifier.Undelivered, true)
	lost("3")
	var got []string
	for _, bell := range d.bell.Recent(0) {
		got = append(got, bell.Key)
	}
	if strings.Join(got, " ") != "mail|3 mail|1" {
		t.Errorf("%q", got)
	}
}
