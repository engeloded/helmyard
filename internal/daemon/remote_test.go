package daemon

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/helmyard/internal/appdir"
	"github.com/engeloded/helmyard/internal/remote"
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
