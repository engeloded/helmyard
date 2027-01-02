package daemon

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
)

// gh puts a gh of the test's own first on the session PATH: it says whether the one check of one pull
// request fails, as the file "conclusion" says.
func (r *rig) gh() (says func(conclusion string)) {
	r.t.Helper()
	bin := filepath.Join(r.dir, "bin")
	r.check(os.MkdirAll(bin, 0o700))
	state := filepath.Join(r.dir, "conclusion")
	script := `#!/bin/sh
if grep -q '"ids"'; then
printf 'HTTP/2.0 200 OK\r\n\r\n{"data":{"nodes":[{"id":"PR_a","number":12,"title":"Add a cart","url":"https://github.com/acme/shop/pull/12","state":"OPEN","headRefName":"cart","headRefOid":"abc","baseRefName":"main","repository":{"nameWithOwner":"acme/shop","viewerPermission":"WRITE"},"mergeable":"MERGEABLE","mergeStateStatus":"BLOCKED","commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"totalCount":1,"nodes":[{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"%s"}]}}}}]}}]}}' "$(cat ` + state + `)"
else
printf 'HTTP/2.0 200 OK\r\n\r\n{"data":{"viewer":{"login":"someone","pullRequests":{"totalCount":1,"nodes":[{"id":"PR_a","repository":{}}]}},"asked":{"issueCount":0,"nodes":[]}}}'
fi
`
	r.check(os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700))
	return func(conclusion string) { r.check(os.WriteFile(state, []byte(conclusion), 0o600)) }
}

func (r *rig) send(d *Daemon, method, path, body string) {
	r.t.Helper()
	token, err := appdir.ReadToken(r.opts.DataDir)
	r.check(err)
	req, err := http.NewRequest(method, "http://"+d.Addr()+path, strings.NewReader(body))
	r.check(err)
	req.Header.Set("X-SessionBay-Token", token)
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	res.Body.Close()
	if res.StatusCode >= 300 {
		r.t.Fatalf("%s %s: %d", method, path, res.StatusCode)
	}
}

func TestAPullRequestThatFailsRingsOnce(t *testing.T) {
	r := newRig(t)
	says := r.gh()
	says("SUCCESS")
	d, stop := r.serve()
	bells := func(d *Daemon) (n int) {
		for _, b := range d.Bell().Recent(0) {
			if b.Page == "/pulls?pr=PR_a" {
				n++
			}
		}
		return n
	}
	listed := func(d *Daemon, group string) func() bool {
		return func() bool {
			_, raw := r.get(d, "/api/pulls")
			return strings.Contains(raw, `"group":"`+group+`"`)
		}
	}
	again := func(d *Daemon, group string) {
		t.Helper()
		// The button waits 10 s between two; a restart of the integration does not.
		r.send(d, "PUT", "/api/pulls/connection", `{"on":false}`)
		r.send(d, "PUT", "/api/pulls/connection", `{"on":true}`)
		r.waitFor("the group "+group, listed(d, group))
	}
	if _, raw := r.get(d, "/api/pulls"); !strings.Contains(raw, `"status":"off"`) {
		t.Fatal(raw)
	}
	r.send(d, "PUT", "/api/pulls/connection", `{"on":true}`)
	r.waitFor("the list", listed(d, "waiting"))

	// A failure while the daemon is off rings once when it comes back, and not again after that.
	stop()
	says("FAILURE")
	d, stop = r.serve()
	r.waitFor("the failure", listed(d, "failed"))
	r.waitFor("its bell", func() bool { return bells(d) == 1 })
	stop()
	d, stop = r.serve()
	defer stop()
	r.waitFor("the list", listed(d, "failed"))
	if bells(d) != 1 {
		t.Errorf("%d bells after a restart", bells(d))
	}

	// Turned off, the bell goes; and what is there when it is turned on again does not ring.
	again(d, "failed")
	if bells(d) != 0 {
		t.Errorf("%d bells after turning on again", bells(d))
	}
	if _, err := os.Stat(filepath.Join(r.opts.DataDir, pullsCacheFile)); err != nil {
		t.Error(err)
	}
}
