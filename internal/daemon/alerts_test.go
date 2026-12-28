package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/remote"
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
	if got := (&Daemon{}).webPush(&config.Config{}, record, notifier.PushKeys{}).Contact; got != record.Origin {
		t.Errorf("with a remote access: contact %q", got)
	}
}
