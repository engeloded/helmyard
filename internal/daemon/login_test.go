package daemon

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/client"
)

// A browser logs in with a code of the command line, stays logged in over a restart of the
// daemon, and is out after a logout.
func TestABrowserStaysLoggedIn(t *testing.T) {
	r := newRig(t)
	d, stop := r.serve()
	r.opts.Addr = d.Addr() // as with a fixed port
	var host string        // of the printed link
	ask := func(method, path, body, cookie string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+d.Addr()+path, strings.NewReader(body))
		r.check(err)
		req.Host = host
		req.Header.Set("Origin", "http://"+host)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		res, err := http.DefaultClient.Do(req)
		r.check(err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		r.check(err)
		return res, string(raw)
	}
	command := func(method, path string) []byte {
		t.Helper()
		c, err := client.Open(r.opts.DataDir)
		r.check(err)
		raw, err := c.Do(context.Background(), method, path, nil)
		r.check(err)
		return raw
	}
	var made struct {
		Code  string
		Links []string
	}
	r.check(json.Unmarshal(command("POST", "/api/login/code"), &made))
	_, port, err := net.SplitHostPort(d.Addr())
	r.check(err)
	if len(made.Links) != 1 {
		t.Fatalf("%q", made.Links)
	}
	link, err := url.Parse(made.Links[0])
	r.check(err)
	if host = link.Host; !regexp.MustCompile(`^http://[0-9a-f]{32}\.sessionbay\.localhost:` + port + `/login#code=` + made.Code + `$`).MatchString(made.Links[0]) {
		t.Errorf("%q", made.Links)
	}
	if res, body := ask("GET", "/login", "", ""); res.Header.Get("Content-Security-Policy") == "" || !strings.Contains(body, "<") {
		t.Errorf("the page: %s %.100q", res.Status, body)
	}
	res, body := ask("POST", "/api/login", `{"code":"`+made.Code+`"}`, "")
	if res.StatusCode != 204 || len(res.Cookies()) != 1 || res.Cookies()[0].Name != "sessionbay-"+port {
		t.Fatalf("%s %s", res.Status, body)
	}
	cookie := res.Cookies()[0].Name + "=" + res.Cookies()[0].Value

	stop()
	d, _ = r.serve()
	if res, _ := ask("GET", "/api/agents", "", cookie); res.StatusCode != 200 {
		t.Errorf("after a restart: %s", res.Status)
	}
	command("DELETE", "/api/logins")
	if res, _ := ask("GET", "/api/agents", "", cookie); res.StatusCode != 401 {
		t.Errorf("after a logout: %s", res.Status)
	}
}
