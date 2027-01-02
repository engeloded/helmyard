package notifier

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/watcher"
)

// several is a transport of several devices, or of one server, that takes until it is let go.
type several struct {
	fake
	letGo chan struct{}
	sent  atomic.Int32
}

func (s *several) Background()            {}
func (s *several) Destinations() []string { return []string{"a", "b"} }
func (s *several) SendTo(ctx context.Context, _ string, ev Event) error {
	return s.Send(ctx, ev)
}

func (s *several) Send(ctx context.Context, ev Event) error {
	<-s.letGo
	s.sent.Add(1)
	return s.fake.Send(ctx, ev)
}

type only struct{ Transport }

func (only) Background() {}

func TestANewDeviceIsToldOnceAndWaitsForNothing(t *testing.T) {
	r := newRig(t)
	devices, server := &several{letGo: make(chan struct{})}, &several{letGo: make(chan struct{})}
	server.refuse = 1
	r.cfg.Transports = []Transport{r.to, devices, only{server}}
	r.n = New(r.cfg)
	r.n.Tell(DeviceEvent("id", "Safari on iPhone", false))
	// The bell has it at once, whoever is slow.
	got := r.want(1, "the bell")[0]
	if got.Title != "A new device logged in" || got.Message != "Safari on iPhone" || got.Key != "device|id" {
		t.Errorf("%+v", got)
	}
	close(devices.letGo)
	close(server.letGo)
	r.n.Wait()
	if devices.sent.Load() != 2 || server.sent.Load() != 1 {
		t.Errorf("%d devices, %d to the server", devices.sent.Load(), server.sent.Load())
	}
	if waits := r.see(time.Hour); len(waits) != 0 || len(r.n.Waits()) != 0 {
		t.Errorf("%+v", waits)
	}
	r.want(1, "an hour later")
	if server.sent.Load() != 1 {
		t.Error("tried again")
	}
	r.n.Observe(watcher.Snapshot{}, nil)
}

func TestWhatAnAlertSaysOfADevice(t *testing.T) {
	ev := DeviceEvent("id", "Safari on iPhone", false)
	for _, hide := range []bool{false, true} {
		body, err := NewWebPush(WebPushConfig{HideTitles: hide}).payload(ev)
		var got map[string]string
		if err != nil || json.Unmarshal(body, &got) != nil {
			t.Fatalf("%s %v", body, err)
		}
		if got["title"] != "A new device logged in" || got["deep_link"] != "/settings/remote" || got["edge"] != "new_device" || got["tag"] != "device|id" {
			t.Errorf("hide %v: %s", hide, body)
		}
		if strings.Contains(string(body), "Safari") == hide {
			t.Errorf("hide %v: %s", hide, body)
		}
	}
	if got := DeviceEvent("id", "", false).Message; got != UnknownDevice {
		t.Errorf("%q", got)
	}
}
