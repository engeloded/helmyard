package api

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/notifier"
)

const (
	// feedProtocol is what a browser offers before its token: it fails a WebSocket whose
	// server picks none of what it offered.
	feedProtocol = "sessionbay"
	// maxMessage bounds what a viewer sends at once, a paste included.
	maxMessage = 1 << 20
	// writeStall is how long a reader that takes nothing is waited for.
	writeStall = 5 * time.Second
	// A phone that sleeps leaves a connection that looks open. One that no longer answers
	// pings is let go.
	pingEvery   = 10 * time.Second
	peerTimeout = 30 * time.Second
)

// upgrade opens a WebSocket. The guard has checked the origin and the credential.
func upgrade(w http.ResponseWriter, r *http.Request, protocol string) (*websocket.Conn, error) {
	upgrader := websocket.Upgrader{
		Subprotocols:     []string{protocol},
		CheckOrigin:      func(*http.Request) bool { return true },
		HandshakeTimeout: writeStall,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err == nil {
		conn.SetReadLimit(maxMessage)
	}
	return conn, err
}

func (s *Server) derivedStream(w http.ResponseWriter, r *http.Request) {
	stream(s, w, r, s.feed.subscribe, func(message []byte) ([]byte, error) { return message, nil })
}

func (s *Server) bellStream(w http.ResponseWriter, r *http.Request) {
	stream(s, w, r, s.cfg.Bell.Subscribe, func(bell notifier.Bell) ([]byte, error) {
		if !rangFor(r, bell) {
			return nil, nil
		}
		return json.Marshal(map[string]any{"type": "notification", "data": bell})
	})
}

// stream sends everything a subscription gives until either side ends, without what encode makes
// nothing of. What the reader sends is dropped.
func stream[T any](s *Server, w http.ResponseWriter, r *http.Request, subscribe func() (<-chan T, func()), encode func(T) ([]byte, error)) {
	done, ok := s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return
	}
	defer done()
	conn, err := upgrade(w, r, feedProtocol)
	if err != nil {
		return // the upgrader has answered
	}
	defer conn.Close()
	defer s.hold(r, conn)()
	messages, unsubscribe := subscribe()
	defer unsubscribe()

	gone := make(chan struct{})
	heard := func() { _ = conn.SetReadDeadline(time.Now().Add(s.limits.peerTimeout)) }
	conn.SetPongHandler(func(string) error { heard(); return nil })
	go func() {
		defer close(gone)
		for {
			heard()
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(s.limits.ping)
	defer ping.Stop()
	for {
		select {
		case <-gone:
			return
		case <-ping.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(s.limits.stall)) != nil {
				return
			}
		case one, ok := <-messages:
			if !ok {
				return // it fell behind
			}
			message, err := encode(one)
			if err != nil {
				log.Printf("api: %s: %v", r.Pattern, err)
				continue
			}
			if message == nil {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(s.limits.stall))
			if conn.WriteMessage(websocket.TextMessage, message) != nil {
				return
			}
		}
	}
}
