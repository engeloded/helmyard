package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const (
	// terminalProtocol is what the terminal's stream speaks, and what is answered.
	terminalProtocol = "terminal"
	// closeNoTerminal says that the session's tmux is gone: the viewer must not connect again
	// by itself. When only the attach process ends there is no such code.
	closeNoTerminal = 4001
)

// streamLimits are the times that bound a stream. Tests shorten them.
type streamLimits struct {
	stall       time.Duration // for a viewer that does not take its output
	ping        time.Duration // between two pings
	peerTimeout time.Duration // for a viewer that sends nothing, not even a pong
	window      int           // of the own view; 0 is terminalWindow
}

// TerminalText is a terminal's text. ScreenOnly says that it has no scrollback, because a
// full-screen program owns the terminal.
type TerminalText struct {
	Text       string `json:"text"`
	ScreenOnly bool   `json:"screen_only"`
}

// terminal is the session's terminal over a WebSocket, in the view that ?view= names: tmux's,
// which is also what a page that names none gets, or own (see ownTerminal). In tmux's view
// there are binary frames both ways, and from the viewer also JSON frames for its size. It
// attaches before it upgrades, so that a refusal is a plain HTTP answer.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) {
	request, err := attachRequest(r.URL.Query())
	view := config.TerminalView(r.URL.Query().Get("view"))
	if err == nil && view != "" && view != config.TerminalViewTmux && view != config.TerminalViewOwn {
		err = invalidRequest("view must be own or tmux")
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	done, ok := s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return
	}
	defer done()
	id := r.PathValue("id")
	gone := func() bool {
		err := s.cfg.Supervisor.CheckTerminal(context.Background(), id)
		return errors.Is(err, supervisor.ErrNoTerminal) || errors.Is(err, store.ErrNotFound)
	}
	if view == config.TerminalViewOwn {
		s.ownTerminal(w, r, id, request, gone)
		return
	}
	// Not the request's context: the attach lives as long as the stream.
	handle, err := s.cfg.Supervisor.Attach(context.Background(), id, request)
	if err != nil {
		writeError(w, r, err)
		return
	}
	defer handle.Close()
	conn, err := upgrade(w, r, terminalProtocol)
	if err != nil {
		return
	}
	defer conn.Close()
	defer s.hold(r, conn)()
	streamTerminal(conn, handle, s.limits, gone)
}

// TerminalCheck says that an attach would be admitted, and which views this SessionBay can give,
// the one it prefers first. A SessionBay that names none has tmux's only.
type TerminalCheck struct {
	Attachable bool                  `json:"attachable"`
	Views      []config.TerminalView `json:"views,omitempty"`
}

// terminalCheck says whether an attach would be admitted: a browser does not tell a page why
// a WebSocket was refused.
func (s *Server) terminalCheck(w http.ResponseWriter, r *http.Request) {
	viewer, err := viewerID(r.URL.Query())
	if err == nil {
		err = s.cfg.Supervisor.CheckAttach(r.Context(), r.PathValue("id"), viewer)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, TerminalCheck{Attachable: true, Views: s.terminalViews(r.Context())})
}

// terminalText gives the text for a reader who selects and copies from it, which a finger
// cannot do on the live terminal. ?screen=1 leaves out what scrolled off above.
func (s *Server) terminalText(w http.ResponseWriter, r *http.Request) {
	text, err := s.cfg.Supervisor.TerminalText(r.Context(), r.PathValue("id"), r.URL.Query().Get("screen") == "1")
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, text)
}

// viewerPattern is what a page may call itself: a random name, long enough that no two pages
// choose the same by chance.
var viewerPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

func viewerID(query url.Values) (string, error) {
	id := query.Get("viewer")
	if !viewerPattern.MatchString(id) {
		return "", invalidRequest("viewer must be 16 to 64 letters, digits, - or _")
	}
	return id, nil
}

// attachRequest reads ?cols=&rows=&viewer=&idle_ms=. Nothing has a default: a made-up value
// would disturb every other viewer.
func attachRequest(query url.Values) (supervisor.AttachRequest, error) {
	var req supervisor.AttachRequest
	for name, to := range map[string]*uint16{"cols": &req.Cols, "rows": &req.Rows} {
		value, err := strconv.ParseUint(query.Get(name), 10, 16)
		if err != nil || value == 0 {
			return req, invalidRequest(name + " must be a number from 1 to " + strconv.Itoa(math.MaxUint16))
		}
		*to = uint16(value)
	}
	var err error
	if req.Viewer, err = viewerID(query); err != nil {
		return req, err
	}
	// 40 bits of milliseconds are 34 years.
	idle, err := strconv.ParseUint(query.Get("idle_ms"), 10, 40)
	if err != nil {
		return req, invalidRequest("idle_ms must be a number of milliseconds")
	}
	req.Idle = time.Duration(idle) * time.Millisecond
	return req, nil
}

// frame is queued for the one writer of a WebSocket.
type frame struct {
	kind int
	data []byte
}

// pong answers a viewer's {"type":"ping"}. A page cannot see WebSocket pings, so it sends
// its own to notice a dead connection. Frames are handled in order, so the answer also says
// that all input sent before has reached the terminal.
var pong = frame{websocket.TextMessage, []byte(`{"type":"pong"}`)}

// streamTerminal moves bytes both ways until one side ends. A viewer that does not take its
// output is dropped rather than left to hold up the reading of the terminal. ended says,
// once the attach process is gone, whether the session's tmux is gone too.
func streamTerminal(conn *websocket.Conn, handle supervisor.Terminal, limits streamLimits, ended func() bool) {
	out := make(chan frame, 16)
	done := make(chan struct{}) // closed once; out never is, as two send on it
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			close(done)
			// Both closes unblock the goroutines that read.
			_ = conn.Close()
			_ = handle.Close()
		})
	}
	var running sync.WaitGroup
	defer running.Wait()
	defer cleanup()
	// Each goroutine reports once; true when the attach process is gone.
	exit := make(chan bool, 3)

	running.Go(func() {
		ping := time.NewTicker(limits.ping)
		defer ping.Stop()
		for {
			select {
			case <-done:
				return
			case <-ping.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(limits.stall)) != nil {
					exit <- false
					return
				}
			case one := <-out:
				_ = conn.SetWriteDeadline(time.Now().Add(limits.stall))
				if conn.WriteMessage(one.kind, one.data) != nil {
					exit <- false
					return
				}
			}
		}
	})

	heard := func() { _ = conn.SetReadDeadline(time.Now().Add(limits.peerTimeout)) }
	conn.SetPongHandler(func(string) error { heard(); return nil })
	running.Go(func() {
		for {
			// The time the terminal took for the last message does not count against the viewer.
			heard()
			kind, data, err := conn.ReadMessage()
			if err != nil {
				exit <- false
				return
			}
			switch kind {
			case websocket.BinaryMessage:
				if _, err := handle.Write(data); err != nil {
					exit <- false
					return
				}
			case websocket.TextMessage:
				if control(data, handle) {
					select {
					case out <- pong:
					case <-done:
						return
					}
				}
			}
		}
	})

	running.Go(func() {
		buf := make([]byte, 4096)
		for {
			n, err := handle.Read(buf)
			if n > 0 {
				select {
				case out <- frame{websocket.BinaryMessage, append([]byte(nil), buf[:n]...)}:
				case <-time.After(limits.stall):
					exit <- false
					return
				case <-done:
					return
				}
			}
			if err != nil {
				exit <- true
				return
			}
		}
	})

	if gone := <-exit; gone && ended() {
		message := websocket.FormatCloseMessage(closeNoTerminal, "tmux ended")
		_ = conn.WriteControl(websocket.CloseMessage, message, time.Now().Add(limits.stall))
	}
}

// control applies a JSON frame of the viewer, and reports one that asks for an answer.
// Anything unknown is ignored.
func control(data []byte, handle supervisor.Terminal) (answer bool) {
	var f struct {
		Type  string `json:"type"`
		Cols  uint16 `json:"cols"`
		Rows  uint16 `json:"rows"`
		Claim bool   `json:"claim"`
	}
	if json.Unmarshal(data, &f) != nil {
		return false
	}
	switch f.Type {
	case "resize":
		if f.Cols != 0 && f.Rows != 0 {
			if err := handle.SetSize(f.Cols, f.Rows, f.Claim); err != nil {
				log.Printf("api: resize: %v", err)
			}
		}
	case "ping":
		return true
	}
	return false
}
