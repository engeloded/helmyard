package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const ownQuery = attachQuery + "&view=own"

type fakeOwnStream struct {
	frames chan tmux.Frame
	closed chan struct{}
	once   sync.Once
	asked  atomic.Int32 // calls of Next

	mu   sync.Mutex
	did  []string
	fail error
	// pasteFail and lost are what Paste and Confirm answer.
	pasteFail, lost error
	// pause, if there, takes how the wait for the Enter of a paste ended.
	pause chan error
}

func newFakeOwnStream() *fakeOwnStream {
	return &fakeOwnStream{frames: make(chan tmux.Frame, 16), closed: make(chan struct{})}
}

func (s *fakeOwnStream) Next() (tmux.Frame, error) {
	s.asked.Add(1)
	select {
	case f, ok := <-s.frames:
		if !ok {
			return f, io.EOF
		}
		return f, nil
	case <-s.closed:
		return tmux.Frame{}, os.ErrClosed
	}
}

func (s *fakeOwnStream) note(what string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.did = append(s.did, what)
	return s.fail
}

func (s *fakeOwnStream) done() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.did)
}

func (s *fakeOwnStream) Write(p []byte) (int, error) { return len(p), s.note("write " + string(p)) }
func (s *fakeOwnStream) Paste(ctx context.Context, text string, submit bool) error {
	s.mu.Lock()
	pause := s.pause
	s.mu.Unlock()
	if submit && pause != nil {
		select {
		case <-ctx.Done():
			pause <- ctx.Err()
		case <-time.After(5 * time.Second):
			pause <- nil
		}
	}
	if submit {
		text += " and Enter"
	}
	return cmp.Or(s.note("paste "+text), s.pasteFail)
}
func (s *fakeOwnStream) Confirm(context.Context) error { return s.lost }
func (s *fakeOwnStream) SetSize(cols, rows uint16, claim bool) error {
	return s.note("size " + strconv.Itoa(int(cols)) + "x" + strconv.Itoa(int(rows)) + " " + strconv.FormatBool(claim))
}
func (s *fakeOwnStream) LoadHistory() error { return s.note("history") }
func (s *fakeOwnStream) Refresh() error     { return s.note("refresh") }

func (s *fakeOwnStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func (s *fakeOwnStream) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

// ownSupervisor is a fakeSupervisor that can give the own view.
type ownSupervisor struct {
	*fakeSupervisor
	check error

	ownMu   sync.Mutex
	streams []*fakeOwnStream
}

func (s *ownSupervisor) CheckStream(context.Context) error { return s.check }

func (s *ownSupervisor) Stream(context.Context, string, supervisor.AttachRequest) (supervisor.StreamTerminal, error) {
	if s.check != nil {
		return nil, s.check
	}
	s.ownMu.Lock()
	defer s.ownMu.Unlock()
	s.streams = append(s.streams, newFakeOwnStream())
	return s.streams[len(s.streams)-1], nil
}

func (s *ownSupervisor) stream(i int) *fakeOwnStream {
	s.ownMu.Lock()
	defer s.ownMu.Unlock()
	return s.streams[i]
}

func newOwnRig(t *testing.T) (*rig, *ownSupervisor) {
	t.Helper()
	r := newRig(t)
	own := &ownSupervisor{fakeSupervisor: r.sup}
	r.server.cfg.Supervisor = own
	return r, own
}

func say(t *testing.T, conn *websocket.Conn, message string) {
	t.Helper()
	if err := conn.WriteMessage(websocket.TextMessage, []byte(message)); err != nil {
		t.Fatal(err)
	}
}

func hears(t *testing.T, conn *websocket.Conn, kind int, want string) {
	t.Helper()
	got, data, err := conn.ReadMessage()
	if err != nil || got != kind || string(data) != want {
		t.Fatalf("got %d %.80q %v, want %d %.80q", got, data, err, kind, want)
	}
}

const checkQuery = "/api/sessions/a/terminal/check?viewer=0123456789abcdef"

func TestTheCheckNamesTheViews(t *testing.T) {
	r, own := newOwnRig(t)
	r.golden("GET", checkQuery, "", 200, `{"attachable":true,"views":["own","tmux"]}`)
	own.check = supervisor.ErrNoStream // an old tmux
	r.golden("GET", checkQuery, "", 200, `{"attachable":true,"views":["tmux"]}`)
	own.check = nil
	r.server.cfg.Config.Terminal.View = config.TerminalViewTmux
	r.golden("GET", checkQuery, "", 200, `{"attachable":true,"views":["tmux"]}`)
	if status, raw := r.call("GET", "/api/sessions/a/terminal?"+strings.SplitN(ownQuery, "?", 2)[1], ""); status != 409 || !strings.Contains(raw, "view_unavailable") {
		t.Errorf("own view where tmux's is set: %d %s", status, raw)
	}
	if status, _ := r.call("GET", "/api/sessions/a/terminal?cols=80&rows=24&viewer=0123456789abcdef&idle_ms=0&view=none", ""); status != 400 {
		t.Errorf("an unknown view: %d", status)
	}
}

// A page that names no view, as every older one, gets tmux's.
func TestAnOlderPageGetsTheOldView(t *testing.T) {
	r, own := newOwnRig(t)
	for _, query := range []string{attachQuery, attachQuery + "&view=tmux"} {
		conn := r.dial(query, terminalProtocol)
		handle := r.sup.current()
		go func() { _, _ = handle.outW.Write([]byte("drawn")) }()
		hears(t, conn, websocket.BinaryMessage, "drawn")
		_ = conn.Close()
	}
	if len(own.streams) != 0 {
		t.Fatal("a stream was started")
	}
}

func TestOwnTerminalBothWays(t *testing.T) {
	r, own := newOwnRig(t)
	conn := r.dial(ownQuery, terminalProtocol)
	stream := own.stream(0)
	screen := strings.Repeat("s", snapshotPart+10)
	stream.frames <- tmux.Frame{Snapshot: true, Cols: 80, Rows: 24, AllHistory: true, Data: []byte(screen)}
	stream.frames <- tmux.Frame{Data: []byte("out\x1b[0m")}
	hears(t, conn, websocket.TextMessage, `{"type":"snapshot","cols":80,"rows":24,"all_history":true,"bytes":`+strconv.Itoa(len(screen))+`}`)
	hears(t, conn, websocket.BinaryMessage, screen[:snapshotPart])
	hears(t, conn, websocket.BinaryMessage, screen[snapshotPart:])
	hears(t, conn, websocket.BinaryMessage, "out\x1b[0m")
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("typed\r")); err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{`{"type":"paste","text":"a\nb"}`, `{"type":"paste","text":"c","submit":true}`, `{"type":"resize","cols":100,"rows":30,"claim":true}`,
		`{"type":"resize","cols":0,"rows":1}`, `not json`, `{"type":"history"}`, `{"type":"refresh"}`, `{"type":"ping"}`} {
		say(t, conn, message)
	}
	hears(t, conn, websocket.TextMessage, `{"type":"pong"}`)
	want := []string{"write typed\r", "paste a\nb", "paste c and Enter", "size 100x30 true", "history", "refresh"}
	if got := stream.done(); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	_ = conn.Close()
	eventually(t, "the stream ends with the viewer", stream.isClosed)
}

func TestOwnTerminalGone(t *testing.T) {
	r, own := newOwnRig(t)
	conn := r.dial(ownQuery, terminalProtocol)
	r.sup.setErr(supervisor.ErrNoTerminal)
	close(own.stream(0).frames)
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, closeNoTerminal) {
		t.Fatalf("%v", err)
	}
	r.sup.setErr(nil)
	// Reconnect: only the client ended.
	conn = r.dial(ownQuery, terminalProtocol)
	close(own.stream(1).frames)
	if _, _, err := conn.ReadMessage(); err == nil || websocket.IsCloseError(err, closeNoTerminal) {
		t.Fatalf("%v", err)
	}
}

// A page that does not ack gets no more than the window, and holds up no other.
func TestOwnTerminalSlowViewer(t *testing.T) {
	r, own := newOwnRig(t)
	r.server.limits.window = 10
	slow, quick := r.dial(ownQuery, terminalProtocol), r.dial(ownQuery, terminalProtocol)
	first, second := own.stream(0), own.stream(1)
	for range 3 {
		first.frames <- tmux.Frame{Data: []byte("12345678")}
	}
	hears(t, slow, websocket.BinaryMessage, "12345678")
	hears(t, slow, websocket.BinaryMessage, "12345678")
	time.Sleep(100 * time.Millisecond)
	if asked := first.asked.Load(); asked != 2 || len(first.frames) != 1 {
		t.Fatalf("asked %d times for a full window, %d wait", asked, len(first.frames))
	}
	for range 5 {
		second.frames <- tmux.Frame{Data: []byte("ab")}
		hears(t, quick, websocket.BinaryMessage, "ab")
		say(t, quick, `{"type":"ack","bytes":2}`)
	}
	// What is typed and asked goes on meanwhile.
	say(t, slow, `{"type":"ping"}`)
	hears(t, slow, websocket.TextMessage, `{"type":"pong"}`)
	say(t, slow, `{"type":"ack","bytes":16}`)
	hears(t, slow, websocket.BinaryMessage, "12345678")
}

// Through another SessionBay: a server of this version gives its own view, and an older one
// names no views and answers with tmux's bytes whatever is asked.
func TestTheViewsOfAConnectedServer(t *testing.T) {
	stream := newFakeOwnStream()
	stream.frames <- tmux.Frame{Snapshot: true, Cols: 80, Rows: 24, Data: []byte("screen")}
	newer, _ := newHubRig(t, func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Query().Get("view") != "own" {
			t.Errorf("the view was lost on the way: %q", q.URL.RawQuery)
		}
		conn, err := upgrade(w, q, terminalProtocol)
		if err != nil {
			return
		}
		serveStream(conn, stream, streamLimits{stall: time.Second, ping: time.Second, peerTimeout: 10 * time.Second}, func() bool { return false })
	})
	const there = "/api/servers/abcdef"
	conn := newer.dial(there+ownQuery, terminalProtocol)
	hears(t, conn, websocket.TextMessage, `{"type":"snapshot","cols":80,"rows":24,"all_history":false,"bytes":6}`)
	hears(t, conn, websocket.BinaryMessage, "screen")
	say(t, conn, `{"type":"ping"}`)
	hears(t, conn, websocket.TextMessage, `{"type":"pong"}`)

	older, _ := newHubRig(t, func(w http.ResponseWriter, q *http.Request) {
		if !strings.HasSuffix(q.URL.Path, "/terminal") {
			writeJSON(w, http.StatusOK, map[string]bool{"attachable": true})
			return
		}
		conn, err := upgrade(w, q, terminalProtocol)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte("drawn"))
		_, _, _ = conn.ReadMessage()
	})
	older.golden("GET", there+checkQuery, "", 200, `{"attachable":true}`)
	hears(t, older.dial(there+ownQuery, terminalProtocol), websocket.BinaryMessage, "drawn")
}

type lockedBuffer struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

func TestOwnTerminalPasteIsNotLogged(t *testing.T) {
	var logged lockedBuffer // the server still writes while the test reads
	old := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(old)
	r, own := newOwnRig(t)
	conn := r.dial(ownQuery, terminalProtocol)
	own.stream(0).fail = os.ErrClosed
	say(t, conn, `{"type":"paste","text":"a secret"}`)
	// A paste that failed ends the connection.
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure) {
		t.Fatalf("%v", err)
	}
	if got := logged.String(); strings.Contains(got, "secret") || !strings.Contains(got, "terminal paste") {
		t.Errorf("log: %q", got)
	}
}

// A snapshot that takes longer than a silent viewer is waited for: the pings between its parts
// keep the connection.
func TestOwnTerminalASlowSnapshotKeepsTheConnection(t *testing.T) {
	r, own := newOwnRig(t)
	r.server.limits = streamLimits{stall: time.Second, ping: time.Hour, peerTimeout: 600 * time.Millisecond}
	conn := r.dial(ownQuery, terminalProtocol)
	const parts = 10
	own.stream(0).frames <- tmux.Frame{Snapshot: true, Cols: 80, Rows: 24, Data: make([]byte, parts*snapshotPart)}
	for range parts + 1 { // the header and the parts
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(150 * time.Millisecond)
	}
	say(t, conn, `{"type":"ping"}`)
	hears(t, conn, websocket.TextMessage, `{"type":"pong"}`)
}

// Once the connection is to end, the rest of a snapshot is not sent.
func TestOwnTerminalASnapshotStops(t *testing.T) {
	r, own := newOwnRig(t)
	conn := r.dial(ownQuery, terminalProtocol)
	stream := own.stream(0)
	stream.fail = os.ErrClosed // the stream takes no input any more
	const total = 32 << 20
	stream.frames <- tmux.Frame{Snapshot: true, Cols: 80, Rows: 24, Data: make([]byte, total)}
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("x")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the input", func() bool { return len(stream.done()) == 1 })
	time.Sleep(200 * time.Millisecond)
	got := 0
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		got += len(data)
	}
	if got >= total {
		t.Fatal("the whole snapshot was sent")
	}
}

// Where a paste or a key did not reach the terminal, the connection ends: the page then keeps
// its draft, what follows is not run, and no answer says that it arrived.
func TestOwnTerminalLostInputEndsTheConnection(t *testing.T) {
	for name, lose := range map[string]func(*fakeOwnStream){
		"a paste that fails": func(s *fakeOwnStream) { s.pasteFail = errors.New("no buffer") },
		"a closed pane":      func(s *fakeOwnStream) { s.lost = errors.New("no pane") },
	} {
		t.Run(name, func(t *testing.T) {
			r, own := newOwnRig(t)
			conn := r.dial(ownQuery, terminalProtocol)
			lose(own.stream(0))
			if name == "a paste that fails" {
				say(t, conn, `{"type":"paste","text":"draft"}`)
				_ = conn.WriteMessage(websocket.BinaryMessage, []byte("\r"))
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`))
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			kind, data, err := conn.ReadMessage()
			var timeout net.Error
			if err == nil || errors.As(err, &timeout) && timeout.Timeout() {
				t.Fatalf("the connection goes on: %d %q %v", kind, data, err)
			}
			if slices.Contains(own.stream(0).done(), "write \r") {
				t.Errorf("Enter was run: %q", own.stream(0).done())
			}
		})
	}
}

// A socket that drops while a message waits for its Enter takes the Enter with it: the page
// has put the message back by then.
func TestOwnTerminalPressesNoEnterForADroppedSocket(t *testing.T) {
	r, own := newOwnRig(t)
	conn := r.dial(ownQuery, terminalProtocol)
	stream, pause := own.stream(0), make(chan error, 1)
	stream.mu.Lock()
	stream.pause = pause
	stream.mu.Unlock()
	say(t, conn, `{"type":"paste","text":"draft","submit":true}`)
	say(t, conn, `{"type":"ping"}`)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-pause; !errors.Is(err, context.Canceled) {
		t.Errorf("the pause ended with %v", err)
	}
}
