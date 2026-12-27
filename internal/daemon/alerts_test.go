package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/helmyard/internal/config"
)

func TestAlertChannels(t *testing.T) {
	for name, c := range map[string]struct {
		browser, phone bool
		origins        []string
		transports     int
		push, off      bool
	}{
		"nothing":        {},
		"bell":           {browser: true, transports: 1},
		"both":           {browser: true, phone: true, origins: []string{"http://a.example", "https://b.example"}, transports: 2, push: true},
		"phone only":     {phone: true, origins: []string{"https://b.example"}, transports: 1, push: true},
		"no https there": {browser: true, phone: true, origins: []string{"http://a.example"}, transports: 1, off: true},
	} {
		d := &Daemon{dataDir: t.TempDir()}
		out, push, off, err := d.alerts(&config.Config{Alerts: config.Alerts{Browser: c.browser, Phone: c.phone}, AllowedOrigins: c.origins})
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != c.transports || (push != nil) != c.push || (off != "") != c.off {
			t.Errorf("%s: %d transports, push %v, off %q", name, len(out), push != nil, off)
		}
		_, err = os.Stat(filepath.Join(d.dataDir, "webpush.json"))
		if (err == nil) != c.phone {
			t.Errorf("%s: keys made: %v", name, err == nil)
		}
	}
}
