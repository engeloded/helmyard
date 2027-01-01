package notifier

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

type fakeSubs struct {
	mu   sync.Mutex
	subs []store.PushSubscription
}

func (f *fakeSubs) PushSubscriptions() ([]store.PushSubscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.subs), nil
}

func (f *fakeSubs) DropPushSubscription(endpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs = slices.DeleteFunc(f.subs, func(s store.PushSubscription) bool { return s.Endpoint == endpoint })
	return nil
}

func subscription(t *testing.T, endpoint string) store.PushSubscription {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return store.PushSubscription{Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth: base64.RawURLEncoding.EncodeToString(make([]byte, 16))}
}

// toServer calls the fake push service whatever the endpoint names.
func toServer(server *httptest.Server) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // the fake's own certificate
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}}
}

func TestPushSendAndGone(t *testing.T) {
	var mu sync.Mutex
	got := map[string]http.Header{}
	service := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got[r.URL.Path] = r.Header
		if strings.Contains(string(body), "needs you") {
			t.Error("the alert is not encrypted")
		}
		status := map[string]int{"/ok": 201, "/gone": 410, "/unknown": 404, "/broken": 500}[r.URL.Path]
		w.WriteHeader(status)
	}))
	defer service.Close()
	subs := &fakeSubs{}
	for _, path := range []string{"/ok", "/gone", "/unknown", "/broken"} {
		subs.subs = append(subs.subs, subscription(t, "https://push.example.test"+path))
	}
	keys, err := LoadPushKeys(filepath.Join(t.TempDir(), "webpush.json"))
	if err != nil {
		t.Fatal(err)
	}
	push := NewWebPush(WebPushConfig{Keys: keys, Contact: "https://app.example", Subscriptions: subs, Client: toServer(service)})
	ev := Event{Title: "x needs you", Message: "Question", LedgerID: "a", Asks: marker.Question}
	failed := 0
	for _, d := range push.Destinations() {
		if err := push.SendTo(t.Context(), d, ev); err != nil {
			failed++
			if strings.Contains(err.Error(), "push.example") {
				t.Errorf("the error names the endpoint: %v", err)
			}
		}
	}
	if failed != 1 || len(got) != 4 {
		t.Fatalf("failed %d, called %d", failed, len(got))
	}
	if h := got["/ok"]; h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") != "86400" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") {
		t.Errorf("headers: %v", h)
	}
	left := []string{}
	for _, s := range subs.subs {
		left = append(left, strings.TrimPrefix(s.Endpoint, "https://push.example.test"))
	}
	if !slices.Equal(left, []string{"/ok", "/broken"}) {
		t.Errorf("left: %v", left)
	}
}

func TestPushHidesTitles(t *testing.T) {
	ev := Event{Title: "secret-name needs you", Name: "secret-name", Message: "Question: secret-prompt", Prompt: "secret-prompt",
		Cwd: "/secret-folder", TicketKey: "AB-1", LedgerID: "a", SessionID: "c", Asks: marker.Question}
	for hide, want := range map[bool]bool{true: false, false: true} {
		body, err := NewWebPush(WebPushConfig{HideTitles: hide}).payload(ev)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"secret-name", "secret-prompt"} {
			if strings.Contains(string(body), secret) != want {
				t.Errorf("hide %v: %s", hide, body)
			}
		}
		if strings.Contains(string(body), "secret-folder") != want || !strings.Contains(string(body), `"deep_link":"/sessions/a?view=chat"`) {
			t.Errorf("hide %v: %s", hide, body)
		}
	}
}

// With nothing to hide, a pop-up reads as the bell's entry does: the question, or else the
// message, and the folder under it.
func TestPushSaysWhatTheBellShows(t *testing.T) {
	long := strings.Repeat("<&>\x01é ", 2000)
	for name, c := range map[string]struct {
		ev   Event
		want string
	}{
		"a question": {Event{Message: "Question: go?", Prompt: "go?", Cwd: "/w/app"}, "go?\n/w/app"},
		"no prompt":  {Event{Message: "Paused by a usage limit", Cwd: "/w/app"}, "Paused by a usage limit\n/w/app"},
		"no folder":  {Event{Message: "Push works."}, "Push works."},
		"lines":      {Event{Prompt: "one\n\ntwo", Cwd: "/w"}, "one two\n/w"},
	} {
		c.ev.Title = "app needs you"
		body, err := NewWebPush(WebPushConfig{}).payload(c.ev)
		var got map[string]string
		if err != nil || json.Unmarshal(body, &got) != nil || got["title"] != c.ev.Title || got["body"] != c.want {
			t.Errorf("%s: %s %v", name, body, err)
		}
	}
	// A push service takes 4096 bytes, encryption included.
	body, err := NewWebPush(WebPushConfig{}).payload(Event{Title: long, Prompt: long, Message: long, Cwd: "/" + long + "/end-folder",
		LedgerID: strings.Repeat("a", 64), SessionID: strings.Repeat("b", 64), Asks: marker.Question})
	if err != nil || len(body) > 3900 || !strings.Contains(string(body), "end-folder") {
		t.Errorf("%d bytes, %v: %s", len(body), err, body)
	}
}

// Chat takes the answer to a question, but not to one that comes before the conversation.
func TestPushLinksToWhereTheAnswerGoes(t *testing.T) {
	for want, ev := range map[string]Event{
		"/sessions/a?view=chat": {LedgerID: "a", Asks: marker.Dialog},
		"/sessions/a":           {LedgerID: "a", Asks: marker.Dialog, InTerminal: true},
		"/sessions/b":           {LedgerID: "b", Asks: marker.Message},
		"/":                     {Asks: marker.Dialog},
	} {
		for _, hide := range []bool{false, true} {
			body, err := NewWebPush(WebPushConfig{HideTitles: hide}).payload(ev)
			if err != nil || !strings.Contains(string(body), `"deep_link":"`+want+`"`) {
				t.Errorf("%+v: %s %v", ev, body, err)
			}
		}
	}
}

func TestPushRefusesPrivateAddresses(t *testing.T) {
	for _, endpoint := range []string{
		"http://push.example/x", "https://", "https://user@push.example/x", "https://localhost/x", "https://a.localhost./x",
		"https://127.0.0.1/x", "https://[::1]/x", "https://10.1.2.3/x", "https://172.16.0.1/x", "https://192.168.1.1/x",
		"https://169.254.169.254/x", "https://100.64.0.1/x", "https://0.0.0.0/x", "https://[fe80::1]/x", "https://[fd00::1]/x",
		"https://[::ffff:127.0.0.1]/x", "https://[64:ff9b::a00:1]/x", "https://push.example/" + strings.Repeat("a", maxEndpoint),
	} {
		if CheckPushEndpoint(endpoint) == nil {
			t.Errorf("accepted: %.80s", endpoint)
		}
	}
	for _, endpoint := range []string{"https://push.example/x", "https://8.8.8.8/x", "https://[2606:4700::1111]:443/x"} {
		if err := CheckPushEndpoint(endpoint); err != nil {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
	// The client itself refuses, whatever a name stood for when it was subscribed.
	called := false
	service := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer service.Close()
	subs := &fakeSubs{subs: []store.PushSubscription{subscription(t, service.URL+"/x")}}
	keys, err := LoadPushKeys(filepath.Join(t.TempDir(), "webpush.json"))
	if err != nil {
		t.Fatal(err)
	}
	push := NewWebPush(WebPushConfig{Keys: keys, Subscriptions: subs})
	err = push.Send(t.Context(), Event{})
	if err == nil || !strings.Contains(err.Error(), "not a public one") || called {
		t.Errorf("send to loopback: %v, called %v", err, called)
	}
}

func TestPushKeysAreKeptPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "webpush.json")
	first, err := LoadPushKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", info, err)
	}
	if again, err := LoadPushKeys(path); err != nil || again != first {
		t.Fatalf("not the same keys: %v", err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPushKeys(path); err == nil {
		t.Error("a broken file was accepted")
	}
}

func TestPushTestNamesTheDeviceThatItCannotReach(t *testing.T) {
	gone := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) }))
	defer gone.Close()
	subs := &fakeSubs{subs: []store.PushSubscription{subscription(t, "https://push.example/a")}}
	keys, err := LoadPushKeys(filepath.Join(t.TempDir(), "webpush.json"))
	if err != nil {
		t.Fatal(err)
	}
	w := NewWebPush(WebPushConfig{Keys: keys, Contact: "https://example.com/contact", Subscriptions: subs, Client: toServer(gone)})
	if err := w.Test(context.Background(), "https://push.example/other"); err == nil {
		t.Error("a device that did not subscribe: no error")
	}
	if err := w.Test(context.Background(), "https://push.example/a"); err == nil {
		t.Error("a device that the service says is gone: no error")
	}
}

func TestPushRemembersWhyADeviceWasNotReached(t *testing.T) {
	status := http.StatusForbidden
	service := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"reason":"BadJwtToken"}`))
	}))
	defer service.Close()
	subs := &fakeSubs{subs: []store.PushSubscription{subscription(t, "https://push.example/a")}}
	keys, err := LoadPushKeys(filepath.Join(t.TempDir(), "webpush.json"))
	if err != nil {
		t.Fatal(err)
	}
	w := NewWebPush(WebPushConfig{Keys: keys, Contact: "https://example.com/contact", Subscriptions: subs, Client: toServer(service)})
	if got := w.LastError("https://push.example/a"); got != "" {
		t.Errorf("before any send: %q", got)
	}
	_ = w.Test(context.Background(), "https://push.example/a")
	if got := w.LastError("https://push.example/a"); !strings.Contains(got, "403 (BadJwtToken)") {
		t.Errorf("refused: %q", got)
	}
	status = http.StatusCreated
	if err := w.Test(context.Background(), "https://push.example/a"); err != nil || w.LastError("https://push.example/a") != "" {
		t.Errorf("sent: %v, %q", err, w.LastError("https://push.example/a"))
	}
}
