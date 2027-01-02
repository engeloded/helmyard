package api

// The terminal in SessionBay's own view, ?view=own on the terminal's WebSocket. It has the
// subprotocol and the query of tmux's view, so that an older SessionBay in between passes it on.
// Which views there are is told by the terminal's check; one that tells none has only tmux's,
// and ignores view=own. web/src/components/advanced/terminalStream.ts is the other end.
//
// From the daemon:
//
//	text   {"type":"snapshot","cols":C,"rows":R,"all_history":B,"bytes":N}
//	       The binary messages that follow, N bytes in all, set the whole terminal anew at
//	       C x R. Text messages can come between them.
//	binary any other: the program's output, unchanged.
//	text   {"type":"pong"}
//
// From the page:
//
//	binary                                              input, one key or report whole
//	text   {"type":"paste","text":S,"submit":B}         pasted as a terminal does it; with
//	                                                    submit, Enter follows into that pane
//	text   {"type":"resize","cols":C,"rows":R,"claim":B} with claim, take the window over
//	text   {"type":"history"}                           a snapshot with all of the history
//	text   {"type":"refresh"}                           a new snapshot
//	text   {"type":"ack","bytes":N}                     N more bytes are in the terminal
//	text   {"type":"ping"}                              answered once all before it is done
//
// Input or a paste that does not reach the terminal ends the connection, with no answer.
//
// Backpressure: the page acks what its terminal has taken, of snapshots and output alike.
// While terminalWindow bytes or more are not acked, nothing more is taken from the stream,
// which then keeps a bounded queue and starts the page over with a snapshot once it takes
// again. So a slow page holds up neither the program, nor others, nor the daemon's memory.
// The end is as in tmux's view: close code 4001 when the session's terminal is gone.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	// terminalWindow is how much can be on its way to a page's terminal.
	terminalWindow = 512 << 10
	// snapshotPart is how much of a snapshot one message has, so that a slow network shows
	// that it gets on, and answers to pings come through.
	snapshotPart = 64 << 10
	// pageBacklog is how many messages of the page wait while one is applied.
	pageBacklog = 16
)

// streamer is a Supervisor that can give the own view.
type streamer interface {
	CheckStream(ctx context.Context) error
	Stream(ctx context.Context, id string, req supervisor.AttachRequest) (supervisor.StreamTerminal, error)
}

var _ streamer = (*supervisor.Supervisor)(nil)

// terminalViews are the views that can be given, the preferred first; none where only the
// old one was ever there.
func (s *Server) terminalViews(ctx context.Context) []config.TerminalView {
	st, ok := s.cfg.Supervisor.(streamer)
	if !ok {
		return nil
	}
	if s.cfg.Config.Terminal.View != config.TerminalViewTmux {
		err := st.CheckStream(ctx)
		if err == nil {
			return []config.TerminalView{config.TerminalViewOwn, config.TerminalViewTmux}
		}
		if !errors.Is(err, supervisor.ErrNoStream) {
			log.Printf("api: terminal views: %v", err)
		}
	}
	return []config.TerminalView{config.TerminalViewTmux}
}

func (s *Server) ownTerminal(w http.ResponseWriter, r *http.Request, id string, request supervisor.AttachRequest, gone func() bool) {
	st, ok := s.cfg.Supervisor.(streamer)
	if !ok || s.cfg.Config.Terminal.View == config.TerminalViewTmux {
		writeError(w, r, supervisor.ErrNoStream)
		return
	}
	// Not the request's context: the stream lives as long as the WebSocket.
	handle, err := st.Stream(context.Background(), id, request)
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
	serveStream(conn, handle, s.limits, gone)
}

type snapshotHeader struct {
	Type       string `json:"type"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	AllHistory bool   `json:"all_history"`
	Bytes      int    `json:"bytes"`
}

// pageMessage is a text message of the page.
type pageMessage struct {
	Type  string `json:"type"`
	Cols  uint16 `json:"cols"`
	Rows  uint16 `json:"rows"`
	Claim bool   `json:"claim"`
	Text  string `json:"text"`
	// Submit says of a paste that Enter follows it.
	Submit bool `json:"submit"`
	Bytes  int  `json:"bytes"`
}

// streamSocket is the connection of one viewer in the own view.
type streamSocket struct {
	conn   *websocket.Conn
	handle supervisor.StreamTerminal
	limits streamLimits

	done  chan struct{} // closed once the connection is to end
	pongs chan struct{} // one for each ping of the page
	taken chan struct{} // the page has acked something

	// gone is done once nothing more can be read from the page.
	gone context.Context

	mu      sync.Mutex
	unacked int
}

// serveStream moves a stream to the page and the page's input to the stream until one side
// ends. ended says, once the stream is over, whether the session's tmux is gone.
func serveStream(conn *websocket.Conn, handle supervisor.StreamTerminal, limits streamLimits, ended func() bool) {
	c := &streamSocket{conn: conn, handle: handle, limits: limits,
		done: make(chan struct{}), pongs: make(chan struct{}, 16), taken: make(chan struct{}, 1)}
	want, frames := make(chan struct{}, 1), make(chan tmux.Frame)
	over := make(chan error, 1) // the stream's end
	var running sync.WaitGroup
	defer running.Wait()
	defer func() {
		// Both closes unblock the goroutines that read.
		_ = conn.Close()
		_ = handle.Close()
	}()
	var once sync.Once
	stop := func() { once.Do(func() { close(c.done) }) }
	defer stop()

	// The socket is read on while a message is applied, so that its end is known at once.
	gone, isGone := context.WithCancel(context.Background())
	c.gone = gone
	c.onClose(isGone)
	incoming := make(chan pageFrame, pageBacklog)
	running.Go(func() {
		defer close(incoming)
		defer isGone()
		c.receive(incoming)
	})
	running.Go(func() {
		defer stop()
		c.apply(incoming)
	})
	running.Go(func() { c.pull(want, frames, over) })

	ping := time.NewTicker(limits.ping)
	defer ping.Stop()
	window := cmp.Or(limits.window, terminalWindow)
	asked := false
	for {
		if !asked && c.waiting() < window {
			asked = true
			want <- struct{}{}
		}
		var err error
		select {
		case <-c.done:
			return
		case <-ping.C:
			err = c.ping()
		case <-c.pongs:
			err = c.write(websocket.TextMessage, pong.data)
		case <-c.taken:
		case f := <-frames:
			asked = false
			err = c.send(f)
		case gone := <-over:
			if !errors.Is(gone, io.EOF) {
				log.Printf("api: terminal stream: %v", gone)
			}
			if ended() {
				message := websocket.FormatCloseMessage(closeNoTerminal, "tmux ended")
				_ = conn.WriteControl(websocket.CloseMessage, message, time.Now().Add(limits.stall))
			}
			return
		}
		if err != nil {
			return
		}
	}
}

// onClose has closed called when the page closes, before the close is answered, as the answer
// can wait for a write that is under way.
func (c *streamSocket) onClose(closed func()) {
	reply := c.conn.CloseHandler()
	c.conn.SetCloseHandler(func(code int, text string) error {
		closed()
		return reply(code, text)
	})
}

// pull takes a frame from the stream for each one wanted, until the stream ends, which it tells
// over, or the connection does. Next is asked only when the page has room, so that what waits
// stays in the stream.
func (c *streamSocket) pull(want <-chan struct{}, frames chan<- tmux.Frame, over chan<- error) {
	for {
		select {
		case <-c.done:
			return
		case <-want:
		}
		f, err := c.handle.Next()
		if err != nil {
			over <- err
			return
		}
		select {
		case frames <- f:
		case <-c.done:
			return
		}
	}
}

// write waits for a page as long as for one that says nothing: behind a snapshot on a slow
// network, the buffers take that long to have room again.
func (c *streamSocket) write(kind int, data []byte) error {
	_ = c.conn.SetWriteDeadline(time.Now().Add(c.limits.peerTimeout))
	return c.conn.WriteMessage(kind, data)
}

func (c *streamSocket) ping() error {
	return c.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(c.limits.peerTimeout))
}

// errOver says that the connection is to end.
var errOver = errors.New("api: the terminal's connection is over")

// send writes a frame. A snapshot goes in parts with a ping after each: the page answers it
// when the part has come, which tells that it is there while it sends nothing else.
func (c *streamSocket) send(f tmux.Frame) error {
	c.mu.Lock()
	c.unacked += len(f.Data)
	c.mu.Unlock()
	if !f.Snapshot {
		return c.write(websocket.BinaryMessage, f.Data)
	}
	header, err := json.Marshal(snapshotHeader{Type: "snapshot", Cols: f.Cols, Rows: f.Rows, AllHistory: f.AllHistory, Bytes: len(f.Data)})
	if err != nil {
		return err
	}
	if err := c.write(websocket.TextMessage, header); err != nil {
		return err
	}
	for rest := f.Data; len(rest) > 0; {
		select {
		case <-c.done:
			return errOver
		case <-c.pongs:
			if err := c.write(websocket.TextMessage, pong.data); err != nil {
				return err
			}
		default:
		}
		n := min(len(rest), snapshotPart)
		if err := c.write(websocket.BinaryMessage, rest[:n]); err != nil {
			return err
		}
		rest = rest[n:]
		if err := c.ping(); err != nil {
			return err
		}
	}
	return nil
}

func (c *streamSocket) waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unacked
}

// pageFrame is one message of the page as it came.
type pageFrame struct {
	kind int
	data []byte
}

// receive reads what the page sends until the connection ends.
func (c *streamSocket) receive(incoming chan<- pageFrame) {
	heard := func() { _ = c.conn.SetReadDeadline(time.Now().Add(c.limits.peerTimeout)) }
	c.conn.SetPongHandler(func(string) error { heard(); return nil })
	for {
		// The time the terminal took for the messages before does not count against the viewer.
		heard()
		kind, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		select {
		case incoming <- pageFrame{kind, data}:
		case <-c.done:
			return
		}
	}
}

// apply applies the messages in order until they end or the stream refuses one.
func (c *streamSocket) apply(incoming <-chan pageFrame) {
	for f := range incoming {
		switch f.kind {
		case websocket.BinaryMessage:
			if _, err := c.handle.Write(f.data); err != nil {
				return
			}
		case websocket.TextMessage:
			if !c.message(f.data) {
				return
			}
		}
	}
}

// message applies a text message of the page. Anything unknown is ignored. What is pasted is
// never logged. Where input did not reach the terminal the connection ends, and with it what
// the page sent after it: the page then knows that it was not delivered.
func (c *streamSocket) message(data []byte) (goOn bool) {
	var m pageMessage
	if json.Unmarshal(data, &m) != nil {
		return true
	}
	var err error
	switch m.Type {
	case "paste":
		// A message to submit is given up with its socket: the page puts it back then.
		parent := context.Background()
		if m.Submit {
			parent = c.gone
		}
		ctx, cancel := context.WithTimeout(parent, writeStall)
		defer cancel()
		if err := c.handle.Paste(ctx, m.Text, m.Submit); err != nil {
			log.Printf("api: terminal paste: %v", err)
			return false
		}
	case "resize":
		if m.Cols != 0 && m.Rows != 0 {
			err = c.handle.SetSize(m.Cols, m.Rows, m.Claim)
		}
	case "history":
		err = c.handle.LoadHistory()
	case "refresh":
		err = c.handle.Refresh()
	case "ack":
		if m.Bytes > 0 {
			c.mu.Lock()
			c.unacked = max(0, c.unacked-m.Bytes)
			c.mu.Unlock()
			select {
			case c.taken <- struct{}{}:
			default:
			}
		}
	case "ping":
		ctx, cancel := context.WithTimeout(context.Background(), writeStall)
		defer cancel()
		if err := c.handle.Confirm(ctx); err != nil {
			log.Printf("api: terminal input: %v", err)
			return false
		}
		select {
		case c.pongs <- struct{}{}:
		case <-c.done:
			return false
		}
	}
	if err != nil {
		log.Printf("api: terminal %s: %v", m.Type, err)
	}
	return true
}
