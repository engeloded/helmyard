package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/notifier"
)

// A login is told to a slow server too, though the daemon ends right after it, and it stays on the bell of
// somebody who wants no alerts there.
func TestALoginIsToldBeforeTheDaemonEnds(t *testing.T) {
	got, letGo := make(chan string, 1), make(chan struct{})
	ntfy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var said struct{ Title, Message string }
		_ = json.NewDecoder(r.Body).Decode(&said)
		<-letGo
		got <- said.Title + "|" + said.Message
	}))
	defer ntfy.Close()
	r := newRig(t)
	r.opts.Config.Alerts.Browser = false
	r.opts.Config.Alerts.Ntfy.Enabled, r.opts.Config.Alerts.Ntfy.IncludeText = true, true
	r.opts.Config.Alerts.Ntfy.Server, r.opts.Config.Alerts.Ntfy.Topic = ntfy.URL, "t"
	d, stop := r.serve()
	c, err := client.Open(r.opts.DataDir)
	r.check(err)
	raw, err := c.Do(t.Context(), "POST", "/api/login/code", nil)
	r.check(err)
	var made struct {
		Code  string
		Links []string
	}
	r.check(json.Unmarshal(raw, &made))
	link, err := url.Parse(made.Links[0])
	r.check(err)
	req, err := http.NewRequest("POST", "http://"+d.Addr()+"/api/login", strings.NewReader(`{"code":"`+made.Code+`","name":"Safari on iPhone"}`))
	r.check(err)
	req.Host = link.Host
	req.Header.Set("Origin", "http://"+link.Host)
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	_ = res.Body.Close()
	if bells := d.Bell().Recent(0); res.StatusCode != 204 || len(bells) != 1 || bells[0].Asks != notifier.NewDevice || bells[0].Message != "Safari on iPhone" {
		t.Fatalf("%s %+v", res.Status, bells)
	}
	time.AfterFunc(200*time.Millisecond, func() { close(letGo) })
	stop()
	select {
	case said := <-got:
		if !strings.HasPrefix(said, "A new device logged in|Safari on iPhone") {
			t.Errorf("%q", said)
		}
	default:
		t.Error("the daemon ended before the alert was sent")
	}
}
