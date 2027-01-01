package notifier

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func pullEvent(key string) Event {
	return Event{Key: key, Title: "Checks failed: acme/shop #12", Name: "acme/shop", Message: "Add a cart: test", Asks: PullFailed, Page: "/pulls?pr=PR_abc", About: "PR_abc"}
}

func TestPullAlertsRingOnceAndOutliveSnapshots(t *testing.T) {
	sent := &countTransport{}
	n := New(Config{Transports: []Transport{sent}, StatePath: filepath.Join(t.TempDir(), "state.json")})
	ring := func(want int) {
		t.Helper()
		for n.deliver(context.Background()) {
		}
		if len(sent.events) != want {
			t.Fatalf("sent %d, want %d", len(sent.events), want)
		}
	}
	n.ObservePulls([]PullAlert{{Event: pullEvent("a"), Old: true}, {Event: pullEvent("b")}})
	// A snapshot of the sessions closes none of them.
	n.Observe(watcher.Snapshot{}, nil)
	ring(1)
	n.ObservePulls([]PullAlert{{Event: pullEvent("b")}})
	ring(1)
	n.ObservePulls(nil)
	n.ObservePulls([]PullAlert{{Event: pullEvent("b")}})
	ring(1)
}

type countTransport struct{ events []Event }

func (c *countTransport) Send(_ context.Context, ev Event) error {
	c.events = append(c.events, ev)
	return nil
}

func TestPullSwitches(t *testing.T) {
	s, err := NewSwitches(&keptPreferences{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(PullReady, false); err != nil {
		t.Fatal(err)
	}
	if s.Wants(PullReady, "") || !s.Wants(PullFailed, "") || !s.Wants(PullReview, "") {
		t.Error("the switches of pull requests")
	}
}

func TestPublicPullSaysNothingWritten(t *testing.T) {
	for kind, title := range map[string]string{"pr_failed": "A pull request of yours failed", "pr_ready": "A pull request is ready to merge", "pr_review": "Your review is asked for"} {
		ev := pullEvent("a")
		ev.Asks = PullFailed
		switch kind {
		case "pr_ready":
			ev.Asks = PullReady
		case "pr_review":
			ev.Asks = PullReview
		}
		got := ev.Public()
		raw, _ := json.Marshal(got)
		if got.Title != title || got.Page != ev.Page || got.About != ev.About || strings.Contains(string(raw), "acme") || strings.Contains(string(raw), "cart") {
			t.Errorf("%s: %s", kind, raw)
		}
	}
}

func TestPullPushAndBell(t *testing.T) {
	payload, err := (&WebPush{}).payload(pullEvent("a"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got["tag"] != "PR_abc" || got["edge"] != "pull" || got["deep_link"] != "/pulls?pr=PR_abc" {
		t.Errorf("%v", got)
	}
}

func TestPullNtfy(t *testing.T) {
	for _, include := range []bool{true, false} {
		var said ntfyMessage
		server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&said)
		}))
		n := NewNtfy(config.Ntfy{Server: server.URL, Topic: "t", IncludeText: include, Priority: config.NtfyPriority{Finished: "low", NeedsYou: "high"}}, "https://helm.example.com")
		if err := n.Send(context.Background(), pullEvent("a")); err != nil {
			t.Fatal(err)
		}
		server.Close()
		if said.Click != "https://helm.example.com/pulls?pr=PR_abc" || said.Priority != 2 {
			t.Errorf("%+v", said)
		}
		if named := strings.Contains(said.Title+said.Message, "acme"); named != include {
			t.Errorf("include %t: %q %q", include, said.Title, said.Message)
		}
	}
}
