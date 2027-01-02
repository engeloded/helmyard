package api

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const attachQuery = "/api/sessions/a/terminal?cols=80&rows=24&viewer=0123456789abcdef&idle_ms=1500"

func (r *rig) dial(path, protocol string) *websocket.Conn {
	r.t.Helper()
	dialer := websocket.Dialer{Subprotocols: []string{protocol, tokenProtocol + testToken}}
	conn, res, err := dialer.Dial("ws"+strings.TrimPrefix(r.http.URL, "http")+path, nil)
	r.check(err)
	// The token is never said back.
	if conn.Subprotocol() != protocol || strings.Contains(res.Header.Get("Sec-WebSocket-Protocol"), testToken) {
		r.t.Fatalf("answered with %q", conn.Subprotocol())
	}
	r.t.Cleanup(func() { _ = conn.Close() })
	r.check(conn.SetReadDeadline(time.Now().Add(10 * time.Second)))
	return conn
}

// dialAs opens a WebSocket with the credential that change sets.
func (r *rig) dialAs(change func(*http.Request), path string) *websocket.Conn {
	r.t.Helper()
	req, err := http.NewRequest("GET", r.http.URL, nil)
	r.check(err)
	change(req)
	conn, _, err := (&websocket.Dialer{Subprotocols: []string{feedProtocol}}).Dial("ws"+strings.TrimPrefix(r.http.URL, "http")+path, req.Header)
	r.check(err)
	r.t.Cleanup(func() { _ = conn.Close() })
	r.check(conn.SetReadDeadline(time.Now().Add(10 * time.Second)))
	return conn
}

func (r *rig) read(conn *websocket.Conn) (int, string) {
	r.t.Helper()
	kind, data, err := conn.ReadMessage()
	r.check(err)
	return kind, string(data)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out: " + what)
		}
	}
}

func TestTerminalBothWays(t *testing.T) {
	r := newRig(t)
	conn := r.dial(attachQuery, terminalProtocol)
	handle := r.sup.current()
	want := supervisor.AttachRequest{Viewer: "0123456789abcdef", Cols: 80, Rows: 24, Idle: 1500 * time.Millisecond}
	if !slices.Equal(r.sup.attached, []supervisor.AttachRequest{want}) {
		t.Fatalf("%+v", r.sup.attached)
	}
	go func() { _, _ = handle.outW.Write([]byte("shown\x1b[0m")) }()
	if kind, got := r.read(conn); kind != websocket.BinaryMessage || got != "shown\x1b[0m" {
		t.Fatalf("%d %q", kind, got)
	}
	r.check(conn.WriteMessage(websocket.BinaryMessage, []byte("typed\r")))
	buf := make([]byte, 6)
	_, err := io.ReadFull(handle.inR, buf)
	r.check(err)
	if string(buf) != "typed\r" {
		t.Fatalf("%q", buf)
	}
	for _, control := range []string{`{"type":"resize","cols":100,"rows":30,"claim":true}`, `{"type":"resize","cols":0,"rows":1}`, `not json`, `{"type":"ping"}`} {
		r.check(conn.WriteMessage(websocket.TextMessage, []byte(control)))
	}
	if kind, got := r.read(conn); kind != websocket.TextMessage || got != `{"type":"pong"}` {
		t.Fatalf("%d %q", kind, got)
	}
	handle.mu.Lock()
	sizes := slices.Clone(handle.sizes)
	handle.mu.Unlock()
	if !slices.Equal(sizes, [][3]int{{100, 30, 1}}) {
		t.Fatalf("%v", sizes)
	}
	r.check(conn.Close())
	eventually(t, "the attach ends with the viewer", handle.isClosed)
}

func TestTerminalGone(t *testing.T) {
	r := newRig(t)
	conn := r.dial(attachQuery, terminalProtocol)
	r.sup.setErr(supervisor.ErrNoTerminal)
	r.check(r.sup.current().outW.Close())
	_, _, err := conn.ReadMessage()
	if !websocket.IsCloseError(err, closeNoTerminal) {
		t.Fatalf("%v", err)
	}
	// Only the attach process ends: the viewer may connect again.
	r.sup.setErr(nil)
	conn = r.dial(attachQuery, terminalProtocol)
	r.check(r.sup.current().outW.Close())
	if _, _, err := conn.ReadMessage(); err == nil || websocket.IsCloseError(err, closeNoTerminal) {
		t.Fatalf("%v", err)
	}
}

func TestSilentViewerIsDropped(t *testing.T) {
	r := newRig(t)
	r.server.limits = streamLimits{stall: time.Second, ping: 20 * time.Millisecond, peerTimeout: 200 * time.Millisecond}
	r.dial(attachQuery, terminalProtocol) // never reads, so never answers a ping
	eventually(t, "the attach of a silent viewer ends", r.sup.current().isClosed)
}

func TestAttachQueryIsChecked(t *testing.T) {
	r := newRig(t)
	for _, query := range []string{"", "cols=80&rows=24&viewer=short&idle_ms=0", "cols=0&rows=24&viewer=0123456789abcdef&idle_ms=0",
		"cols=80&rows=70000&viewer=0123456789abcdef&idle_ms=0", "cols=80&rows=24&viewer=0123456789abcdef"} {
		if status, raw := r.call("GET", "/api/sessions/a/terminal?"+query, ""); status != 400 {
			t.Errorf("%s: %d %s", query, status, raw)
		}
	}
	if len(r.sup.attached) > 0 {
		t.Error("attached")
	}
}

func TestFeeds(t *testing.T) {
	r := newRig(t)
	derived := r.dial("/api/ws", feedProtocol)
	bells := r.dial("/api/notifications/ws", feedProtocol)
	next := func() Snapshot {
		t.Helper()
		var got struct {
			Type string
			Data Snapshot
		}
		_, raw := r.read(derived)
		r.check(json.Unmarshal([]byte(raw), &got))
		if got.Type != "derived" {
			t.Fatal(raw)
		}
		return got.Data
	}
	if got := next(); len(got.Sessions) != 0 {
		t.Fatalf("at once: %+v", got)
	}
	r.add("a")
	r.check(r.server.Refresh(0))
	if got := next(); len(got.Sessions) != 1 {
		t.Fatalf("%+v", got)
	}
	r.check(r.server.Refresh(0)) // nothing changed: not said again
	r.add("b", func(s *store.Session) { s.ParentSessionID = "a" })
	r.check(r.server.Refresh(0))
	if got := next(); len(got.Sessions) != 2 || got.Sessions[0].HelperOf != "a" || got.Sessions[0].Under != "a" || len(got.Groups) != 1 {
		t.Fatalf("%+v", got)
	}
	eventually(t, "two clients", func() bool { return r.server.gate.held() == 2 })
	r.check(r.bell.Send(t.Context(), notifier.Event{Title: "t", Asks: marker.Question}))
	if _, raw := r.read(bells); !strings.HasPrefix(raw, `{"data":{"id":`) || !strings.Contains(raw, `"type":"notification"`) {
		t.Fatal(raw)
	}
}

// A page that reads slowly gets the newest and not all between, and is not let go for it.
func TestASlowReaderOfTheFeedGetsTheNewest(t *testing.T) {
	r := newRig(t)
	messages, unsubscribe := r.server.feed.subscribe()
	defer unsubscribe()
	for n := range 50 {
		r.server.feed.publish(Snapshot{RecoveryCount: n + 1})
	}
	var got struct{ Data Snapshot }
	r.check(json.Unmarshal(<-messages, &got))
	if got.Data.RecoveryCount != 50 {
		t.Errorf("it got message %d", got.Data.RecoveryCount)
	}
	r.server.feed.publish(Snapshot{RecoveryCount: 51})
	if message, ok := <-messages; !ok || !strings.Contains(string(message), `"recovery_count":51`) {
		t.Errorf("then: %t %s", ok, message)
	}
}

func TestStopRefusesAndWaits(t *testing.T) {
	r := newRig(t)
	conn := r.dial(attachQuery, terminalProtocol)
	feed := r.dial("/api/ws", feedProtocol)
	r.read(feed)
	r.sup.block, r.sup.started = make(chan struct{}), make(chan struct{})
	launched := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest("POST", r.http.URL+"/api/sessions", strings.NewReader(`{"cwd":"/x"}`))
		req.Header.Set(tokenHeader, testToken)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			launched <- 0
			return
		}
		_ = res.Body.Close()
		launched <- res.StatusCode
	}()
	<-r.sup.started
	r.server.Stop()
	for _, c := range []*websocket.Conn{conn, feed} {
		if _, _, err := c.ReadMessage(); err == nil {
			t.Fatal("a WebSocket stayed open")
		}
	}
	for _, route := range []string{"POST /api/sessions", "POST /api/sessions/a/resume", "POST /api/sessions/a/kill", "DELETE /api/sessions/a",
		"PATCH /api/sessions/a", "POST /api/notifications/clear", "POST /api/login/code", "DELETE /api/logins", "GET /api/ws", "GET " + attachQuery} {
		method, path, _ := strings.Cut(route, " ")
		if status, raw := r.call(method, path, `{}`); status != 503 || !strings.Contains(raw, "daemon_stopping") {
			t.Errorf("%s: %d %s", route, status, raw)
		}
	}
	if status, raw := r.call("POST", "/api/sessions/a/chat/plan", `{"plan":"v1","number":1}`); status != 503 || !strings.Contains(raw, "daemon_stopping") {
		t.Errorf("the answer to a plan: %d %s", status, raw)
	}
	waited := make(chan struct{})
	go func() { r.server.Wait(); close(waited) }()
	select {
	case <-waited:
		t.Fatal("did not wait for the start under way")
	case <-time.After(100 * time.Millisecond):
	}
	close(r.sup.block)
	if status := <-launched; status != 201 {
		t.Errorf("the start under way ended with %d", status)
	}
	<-waited
}
