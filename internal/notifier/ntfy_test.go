package notifier

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/marker"
)

type published struct {
	auth, path string
	body       map[string]any
}

// ntfyServer is a fake ntfy server. It never is a real one.
func ntfyServer(t *testing.T, status int) (string, <-chan published) {
	t.Helper()
	got := make(chan published, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		p := published{auth: r.Header.Get("Authorization"), path: r.URL.Path}
		_ = json.Unmarshal(raw, &p.body)
		got <- p
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server.URL, got
}

func secretEvent(asks marker.Kind) Event {
	return Event{Key: "k", Title: "api needs you", Name: "api", Message: "Question: SECRET-PROMPT", Prompt: "SECRET-PROMPT",
		Cwd: "/home/x/SECRET-PATH", LedgerID: "l", SessionID: "s", TicketKey: "T-1", Asks: asks}
}

func TestNtfySendsWhatTheAlertSaysAndALink(t *testing.T) {
	url, got := ntfyServer(t, 200)
	t.Setenv("TEST_NTFY_TOKEN", "tk_fake")
	n := NewNtfy(config.Ntfy{Enabled: true, Server: url + "/sub/", Topic: "my-topic", TokenEnv: "TEST_NTFY_TOKEN", IncludeText: true,
		Priority: config.NtfyPriority{NeedsYou: "urgent", Finished: "high", Limit: "default"}}, "https://yard.example/")
	for _, one := range []struct {
		asks       marker.Kind
		inTerminal bool
		link       string
		priority   any
	}{
		{marker.Question, false, "https://yard.example/sessions/l?view=chat", 5.0},
		{marker.Dialog, true, "https://yard.example/sessions/l", 5.0},
		{marker.Message, false, "https://yard.example/sessions/l", 4.0},
		{Limited, false, "https://yard.example/sessions/l", nil},
	} {
		ev := secretEvent(one.asks)
		ev.InTerminal = one.inTerminal
		if err := n.Send(t.Context(), ev); err != nil {
			t.Fatal(err)
		}
		p := <-got
		if p.path != "/sub/" || p.auth != "Bearer tk_fake" || p.body["topic"] != "my-topic" || p.body["title"] != "api needs you" || p.body["priority"] != one.priority {
			t.Fatal(one.asks, p)
		}
		if p.body["click"] != one.link || p.body["message"] != "Question: SECRET-PROMPT\n"+one.link {
			t.Fatal(one.asks, p.body)
		}
		if raw, _ := json.Marshal(p.body); strings.Contains(string(raw), "SECRET-PATH") || strings.Contains(string(raw), "T-1") {
			t.Fatal("says too much:", string(raw))
		}
	}
}

func TestNtfyWithoutTheAgentsTextSaysTheReason(t *testing.T) {
	url, got := ntfyServer(t, 200)
	n := NewNtfy(config.Ntfy{Server: url, Topic: "t"}, "http://127.0.0.1:7171")
	ev := secretEvent(marker.Dialog)
	ev.LedgerID = "" // a session the app did not start has no page
	_ = n.Send(t.Context(), ev)
	p := <-got
	if p.body["message"] != "Waits for your answer" || p.body["click"] != nil || p.auth != "" {
		t.Fatal(p)
	}
}

func TestNtfyBoundsTheTextAndDropsControlCharacters(t *testing.T) {
	url, got := ntfyServer(t, 200)
	n := NewNtfy(config.Ntfy{Server: url, Topic: "t", IncludeText: true}, "")
	ev := secretEvent(marker.Question)
	ev.Title, ev.Message = "a\x1b[31m\u202ename"+strings.Repeat("t", 500), "one\x00two\r\n"+strings.Repeat("é", 5000)
	_ = n.Send(t.Context(), ev)
	p := <-got
	title, message := p.body["title"].(string), p.body["message"].(string)
	if len([]rune(title)) > maxTitle || len([]rune(message)) > ntfyMaxText || strings.ContainsAny(title+message, "\x1b\x00\r\n\u202e") || !strings.HasPrefix(message, "one two") {
		t.Fatalf("%q %q", title, message)
	}
}

// What the daemon wrote about a limit is no text of the agent, so it goes also without that.
func TestNtfySaysWhenALimitEnds(t *testing.T) {
	url, got := ntfyServer(t, 200)
	n := NewNtfy(config.Ntfy{Server: url, Topic: "t"}, "")
	ev := secretEvent(Limited)
	ev.Title, ev.Message = "api is paused", "Paused by its weekly usage limit until 15:04 UTC"
	if err := n.Send(t.Context(), ev); err != nil {
		t.Fatal(err)
	}
	if p := <-got; p.body["message"] != ev.Message || p.body["title"] != ev.Title {
		t.Fatal(p.body)
	}
}

// A send that fails, times out or finds no room says so, so that it is tried again.
func TestNtfyReportsWhatWasNotSent(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	n := NewNtfy(config.Ntfy{Server: server.URL, Topic: "t"}, "")
	n.timeout = 500 * time.Millisecond
	errs := make(chan error)
	for range ntfyAtOnce + 1 {
		go func() { errs <- n.Send(t.Context(), secretEvent(marker.Question)) }()
	}
	if err := <-errs; err == nil || !strings.Contains(err.Error(), "too slow") {
		t.Fatal("no room:", err)
	}
	for range ntfyAtOnce {
		if err := <-errs; err == nil || !strings.Contains(err.Error(), "in time") {
			t.Fatal("timeout:", err)
		}
	}
	refusing, _ := ntfyServer(t, 500)
	if err := NewNtfy(config.Ntfy{Server: refusing, Topic: "t"}, "").Send(t.Context(), secretEvent(marker.Question)); err == nil {
		t.Fatal("a refusal passes for delivered")
	}
}

func TestNtfyFailuresNameNoTopicServerOrToken(t *testing.T) {
	refusing, _ := ntfyServer(t, 403)
	redirecting := httptest.NewServer(http.RedirectHandler("http://127.0.0.1:1/SECRET", http.StatusFound))
	defer redirecting.Close()
	t.Setenv("TEST_NTFY_TOKEN", "tk_SECRET\nx")
	for name, c := range map[string]config.Ntfy{
		"refused":    {Server: refusing, Topic: "SECRET"},
		"redirected": {Server: redirecting.URL, Topic: "SECRET"},
		"down":       {Server: "http://127.0.0.1:1", Topic: "SECRET"},
		"bad token":  {Server: refusing, Topic: "SECRET", TokenEnv: "TEST_NTFY_TOKEN"},
		"no token":   {Server: refusing, Topic: "SECRET", TokenEnv: "TEST_NTFY_UNSET"},
	} {
		err := NewNtfy(c, "https://SECRET.example").Test(t.Context())
		if err == nil || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "127.0.0.1") {
			t.Fatal(name, err)
		}
	}
}

func TestNtfyLinksANewDeviceToTheList(t *testing.T) {
	for _, include := range []bool{true, false} {
		url, got := ntfyServer(t, 200)
		n := NewNtfy(config.Ntfy{Enabled: true, Server: url, Topic: "t", IncludeText: include}, "https://yard.example/")
		if err := n.Send(t.Context(), DeviceEvent("id", "Safari on iPhone", false)); err != nil {
			t.Fatal(err)
		}
		body := (<-got).body
		if body["click"] != "https://yard.example/settings/remote" || body["title"] != "A new device logged in" ||
			strings.Contains(body["message"].(string), "Safari") != include {
			t.Errorf("include_text %v: %v", include, body)
		}
	}
}
