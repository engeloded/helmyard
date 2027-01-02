package peer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

const (
	testID     = "0123456789abcdef0123456789abcdef"
	testSecret = "the-secret-of-this-connection"
	testToken  = "the-token"
	testHeader = "X-Test-Token"
)

// fakeDaemon registers a bridge and says what it was asked.
type fakeDaemon struct {
	t      *testing.T
	http   *httptest.Server
	mu     sync.Mutex
	seen   []*http.Request
	leave  chan struct{} // closed to end the registration
	gone   chan struct{} // closed when the bridge has left
	status int
}

func newDaemon(t *testing.T) *fakeDaemon {
	t.Helper()
	d := &fakeDaemon{t: t, leave: make(chan struct{}), gone: make(chan struct{}), status: http.StatusOK}
	d.http = httptest.NewServer(d)
	t.Cleanup(d.http.Close)
	return d
}

func (d *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == ConnectPath {
		if r.Header.Get(testHeader) != testToken || r.URL.Query().Get("peer") != "someone" {
			d.t.Errorf("registered as %q", r.URL.RawQuery)
		}
		w.WriteHeader(d.status)
		_ = json.NewEncoder(w).Encode(Registration{Secret: testSecret, Hello: Hello{Level: APILevel, ServerID: testID, Name: "box", Version: "1.2.3", Alerts: true, MissingHooks: []string{"codex"}}})
		_ = http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
		case <-d.leave:
		}
		close(d.gone)
		return
	}
	d.mu.Lock()
	d.seen = append(d.seen, r)
	d.mu.Unlock()
	if websocket.IsWebSocketUpgrade(r) {
		conn, err := (&websocket.Upgrader{Subprotocols: []string{"terminal"}}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			kind, message, err := conn.ReadMessage()
			if err != nil || conn.WriteMessage(kind, append([]byte("echo "), message...)) != nil {
				return
			}
		}
	}
	body, _ := io.ReadAll(r.Body)
	_, _ = io.WriteString(w, r.Method+" "+r.URL.RequestURI()+" "+string(body))
}

func (d *fakeDaemon) requests() []*http.Request {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]*http.Request(nil), d.seen...)
}

func (d *fakeDaemon) daemon() Daemon {
	return Daemon{Address: d.http.Listener.Addr().String(), Token: testToken, TokenHeader: testHeader}
}

// connect starts a bridge for the daemon. noise stands before what it says.
func connect(t *testing.T, d *fakeDaemon, noise string) (*Link, <-chan error) {
	t.Helper()
	here, there := net.Pipe()
	served := make(chan error, 1)
	go func() {
		_, _ = io.WriteString(there, noise)
		served <- Serve(context.Background(), there, d.daemon(), "someone")
	}()
	link, err := Open(t.Context(), here)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = link.Close() })
	return link, served
}

func within[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(20 * time.Second):
		t.Fatalf("timed out: %s", what)
		panic("not reached")
	}
}

func TestABridgeCarriesRequests(t *testing.T) {
	d := newDaemon(t)
	link, _ := connect(t, d, "Welcome to box\nlast login: today")
	if want := (Hello{Level: APILevel, ServerID: testID, Name: "box", Version: "1.2.3", Alerts: true, MissingHooks: []string{"codex"}}); !reflect.DeepEqual(link.Hello, want) {
		t.Errorf("%+v", link.Hello)
	}
	client := &http.Client{Transport: link.Transport()}
	var all sync.WaitGroup
	for range 8 { // at the same time, over one stream
		all.Go(func() {
			request, _ := http.NewRequest("POST", "http://server/api/sessions/a%2Fb/chat/messages?x=1", strings.NewReader("hello"))
			for _, name := range []string{"Cookie", "Origin", "Authorization", "X-Forwarded-For", "Sec-Fetch-Site", testHeader, SecretHeader} {
				request.Header.Set(name, "from the hub")
			}
			response, err := client.Do(request)
			if err != nil {
				t.Error(err)
				return
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			if response.StatusCode != 200 || string(body) != "POST /api/sessions/a%2Fb/chat/messages?x=1 hello" {
				t.Errorf("%d %q", response.StatusCode, body)
			}
		})
	}
	all.Wait()
	for _, r := range d.requests() {
		if r.Header.Get(SecretHeader) != testSecret || r.Host != d.daemon().Address {
			t.Errorf("%s: %v", r.Host, r.Header)
		}
		for name, values := range r.Header {
			if strings.Contains(strings.Join(values, ""), "from the hub") {
				t.Errorf("%s was passed on", name)
			}
		}
	}
}

func TestABridgeCarriesWebSockets(t *testing.T) {
	d := newDaemon(t)
	link, _ := connect(t, d, "")
	dialer := websocket.Dialer{
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return link.Dial(ctx) },
		Subprotocols:   []string{"terminal", "sessionbay-token.abc"},
	}
	conn, _, err := dialer.Dial("ws://server/api/sessions/a/terminal?cols=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte{0, 1}); err != nil {
		t.Fatal(err)
	}
	kind, message, err := conn.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || string(message) != "echo \x00\x01" {
		t.Errorf("%d %q %v", kind, message, err)
	}
	if got := d.requests()[0].Header.Get("Sec-Websocket-Protocol"); got != "terminal" {
		t.Errorf("passed on: %q", got)
	}
}

func TestABridgeCarriesNothingElse(t *testing.T) {
	d := newDaemon(t)
	link, _ := connect(t, d, "")
	client := &http.Client{Transport: link.Transport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, route := range []string{"POST /api/login/code", "DELETE /api/logins", "GET /api/config", "PUT /api/config", "GET /api/diagnostics",
		"GET " + ConnectPath, "GET /", "GET /vscode/", "PUT /api/sessions", "GET /api/sessions/a/transcript", "POST /api/sessions/../login/code", "POST /api//login/code"} {
		method, path, _ := strings.Cut(route, " ")
		request, _ := http.NewRequest(method, "http://server"+path, nil)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode < 300 {
			t.Errorf("%s: %d", route, response.StatusCode)
		}
	}
	if seen := d.requests(); len(seen) > 0 {
		t.Errorf("%d reached the daemon, such as %s", len(seen), seen[0].URL)
	}
}

func TestALinkEndsOnBothSides(t *testing.T) {
	t.Run("the hub ends it", func(t *testing.T) {
		d := newDaemon(t)
		link, served := connect(t, d, "")
		if err := link.Close(); err != nil {
			t.Error(err)
		}
		if err := within(t, "the bridge", served); err != nil {
			t.Error(err)
		}
		within(t, "the registration", d.gone)
	})
	t.Run("the daemon ends it", func(t *testing.T) {
		d := newDaemon(t)
		link, served := connect(t, d, "")
		close(d.leave)
		if err := within(t, "the bridge", served); err != nil {
			t.Error(err)
		}
		within(t, "the link", link.Done())
	})
}

func TestOnlyTheHubOpensStreams(t *testing.T) {
	here, there := net.Pipe()
	go func() {
		_ = writeHello(there, Hello{Level: 1, ServerID: testID})
		mux, err := yamux.Server(there, muxConfig())
		if err == nil {
			_, _ = mux.Open()
		}
	}()
	link, err := Open(t.Context(), here)
	if err != nil {
		t.Fatal(err)
	}
	within(t, "the end of the link", link.Done())
}

func TestWhatIsNoBridge(t *testing.T) {
	hello := func(s string) string { return marker + s + "\n" }
	for name, said := range map[string]string{
		"nothing": "", "a shell": "command not found\n", "too much noise": strings.Repeat("noise\n", maxNoise), "a line without end": strings.Repeat("x", 2*maxNoise),
		"no JSON": hello("{"), "no id": hello(`{"level":1}`), "a bad id": hello(`{"level":1,"server_id":"../x"}`), "no level": hello(`{"server_id":"` + testID + `"}`),
		"cut off": marker + `{"level":1`,
	} {
		if got, err := readHello(bufio.NewReader(strings.NewReader(said))); !errors.Is(err, ErrNoBridge) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	got, err := readHello(bufio.NewReader(strings.NewReader(hello(`{"level":7,"server_id":"` + testID + `","name":"a\u001b[31m\u202eb","later":{}}`))))
	if err != nil || got.Level != 7 || got.Name != "a[31mb" {
		t.Errorf("of another version: %+v %v", got, err)
	}
}

// The field came after the first release. Without it nothing is known, which is not that nothing is
// missing, and one of before it takes no notice.
func TestTheHooksInAHello(t *testing.T) {
	for said, want := range map[string][]string{
		``: nil, `,"missing_hooks":null`: nil, `,"missing_hooks":[]`: {}, `,"missing_hooks":["codex","claude","codex"]`: {"claude", "codex"},
		`,"missing_hooks":["a'b","$(x)","\u001b[31mclaude","claude\n","","CODEX","later","` + strings.Repeat("x", 5000) + `"]`: {},
		`,"missing_hooks":["codex"` + strings.Repeat(`,"codex","'; id"`, 900) + `]`:                                            {"codex"},
	} {
		got, err := parseHello(`{"level":1,"server_id":"` + testID + `"` + said + `}`)
		if err != nil || !reflect.DeepEqual(got.MissingHooks, want) {
			t.Errorf("%s: %#v %v", said, got.MissingHooks, err)
		}
		raw, err := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), "missing_hooks") != (want != nil) {
			t.Errorf("%s: %s %v", said, raw, err)
		}
	}
	if APILevel != 1 {
		t.Error("a field more is no reason for another level")
	}
}

func TestABridgeWithoutADaemon(t *testing.T) {
	var out strings.Builder
	if err := Refuse(&out, NotRunning, ""); err != nil {
		t.Fatal(err)
	}
	var refusal *Refusal
	if _, err := readHello(bufio.NewReader(strings.NewReader(out.String()))); !errors.As(err, &refusal) || refusal.Reason != NotRunning {
		t.Errorf("%v", err)
	}
	d := newDaemon(t)
	d.status = http.StatusForbidden
	close(d.leave)
	here, there := net.Pipe()
	served := make(chan error, 1)
	go func() { served <- Serve(context.Background(), there, d.daemon(), "someone") }()
	if _, err := Open(t.Context(), here); !errors.As(err, &refusal) || refusal.Reason != Failed {
		t.Errorf("%v", err)
	}
	if err := within(t, "the bridge", served); err == nil {
		t.Error("the bridge says that all is well")
	}
}

func TestWaitingForAHelloEnds(t *testing.T) {
	here, there := net.Pipe()
	defer there.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := Open(ctx, here); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if _, err := here.Write([]byte("x")); err == nil {
		t.Error("the stream is still open")
	}
}

// The longest that a page waits is two minutes, for going back in a conversation.
func TestALinkDoesNotWaitForever(t *testing.T) {
	link, _ := connect(t, newDaemon(t), "")
	if link.http.ResponseHeaderTimeout <= 2*time.Minute || link.http.ResponseHeaderTimeout > 5*time.Minute {
		t.Errorf("%v", link.http.ResponseHeaderTimeout)
	}
}
