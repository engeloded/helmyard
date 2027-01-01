package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	nativebrowser "github.com/engeloded/sessionbay/internal/browser"
)

func (s *Server) browserTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/browser/runtime":             s.browserRuntime,
		"POST /api/browser/runtime/install":    s.installBrowserRuntime,
		"POST /api/browser/runtime/remove":     s.removeBrowserRuntime,
		"GET /api/browser/stream":              s.streamBrowser,
		"POST /api/browser/pane/close":         s.closeBrowserPane,
		"GET /api/browser/inspect":             s.inspectBrowser,
		"GET /api/browser/devtools/{asset...}": s.browserDevTools,
	}
}

func (s *Server) browserLogin(w http.ResponseWriter, r *http.Request, desktop bool) bool {
	if loginOf(r) == "" {
		writeJSON(w, http.StatusForbidden, apiError{Error: "Open Browser from a logged-in SessionBay page"})
		return false
	}
	agent := strings.ToLower(r.UserAgent())
	if desktop && (r.Header.Get("Sec-CH-UA-Mobile") == "?1" ||
		strings.Contains(agent, "mobile") || strings.Contains(agent, "android") || strings.Contains(agent, "ipad")) {
		writeJSON(w, http.StatusForbidden, apiError{Error: "Browser is available on desktop"})
		return false
	}
	if s.browser == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "Browser is unavailable"})
		return false
	}
	return true
}

func browserSameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if len(r.Header.Values("Origin")) != 1 || !enrollmentOrigin(r) {
		writeJSON(w, http.StatusForbidden, apiError{Error: "Open Browser from this SessionBay's own page"})
		return false
	}
	return true
}

func (s *Server) browserRuntime(w http.ResponseWriter, r *http.Request) {
	if !s.browserLogin(w, r, false) {
		return
	}
	s.browser.ApplyDenied(s.browserDenied(r))
	writeJSON(w, http.StatusOK, s.browser.Status())
}

func (s *Server) installBrowserRuntime(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Version string `json:"version"`
	}
	if s.browserLogin(w, r, false) && browserSameOrigin(w, r) && readBody(w, r, &input) {
		s.browserJob(w, r, "install", input.Version)
	}
}

func (s *Server) removeBrowserRuntime(w http.ResponseWriter, r *http.Request) {
	if s.browserLogin(w, r, false) && browserSameOrigin(w, r) {
		s.browserJob(w, r, "remove", "")
	}
}

func (s *Server) browserJob(w http.ResponseWriter, r *http.Request, action, version string) {
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	if s.appUpdateRunning() {
		done()
		writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay is updating: try again when it is done", Reason: "update_busy"})
		return
	}
	if err := s.browser.StartRuntimeJob(action, version, done); err != nil {
		done()
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, s.browser.Status())
}

func (s *Server) browserDenied(r *http.Request) nativebrowser.Denied {
	result := nativebrowser.Denied{Hosts: []string{s.cfg.BrowserHost}, Ports: []string{s.cfg.Port}}
	host := r.Host
	if split, _, err := net.SplitHostPort(host); err == nil {
		host = split
	}
	if host != "" && !loopback(host) {
		result.Hosts = append(result.Hosts, host)
	}
	for _, origin := range s.origins() {
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" {
			continue
		}
		result.Hosts = append(result.Hosts, u.Hostname())
	}
	if s.cfg.Remote != nil {
		if u, err := url.Parse(s.cfg.Remote.Origin); err == nil {
			result.Hosts = append(result.Hosts, u.Hostname())
		}
	}
	if _, port, err := net.SplitHostPort(s.cfg.Listen); err == nil && !slices.Contains(result.Ports, port) {
		result.Ports = append(result.Ports, port)
	}
	return result
}

func (s *Server) streamBrowser(w http.ResponseWriter, r *http.Request) {
	if !s.browserLogin(w, r, true) || !browserSameOrigin(w, r) {
		return
	}
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer done()
	if !websocket.IsWebSocketUpgrade(r) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "Browser needs a WebSocket connection"})
		return
	}
	conn, err := upgrade(w, r, "")
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer s.hold(r, conn)()
	defer s.hold(r, &canceler{cancel})()
	view, err := s.browser.Attach(ctx, loginOf(r), r.URL.Query().Get("pane"), s.browserDenied(r))
	if err != nil {
		_ = browserWriteJSON(conn, nativebrowser.State{Kind: "state", Error: err.Error()})
		return
	}
	defer view.Close()
	defer s.hold(r, view)()
	send := startBrowserCommands(ctx, view.SendGuarded)
	go readBrowserSocket(ctx, conn, cancel, 32<<10, func(data []byte) bool {
		var input nativebrowser.Command
		if json.Unmarshal(data, &input) != nil {
			return false
		}
		return send(view.CommandGuard(), input)
	})
	writeBrowserView(ctx, conn, view)
}

func (s *Server) closeBrowserPane(w http.ResponseWriter, r *http.Request) {
	if !s.browserLogin(w, r, true) || !browserSameOrigin(w, r) {
		return
	}
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.browser.ClosePane(loginOf(r), r.URL.Query().Get("pane")); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func writeBrowserView(ctx context.Context, conn *websocket.Conn, view *nativebrowser.View) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	var sentState nativebrowser.State
	for {
		select {
		case <-ctx.Done():
			return
		case <-view.Done():
			return
		case <-ping.C:
			if !browserPing(conn) {
				return
			}
		case <-view.Updates():
			state, image, prompt, clipboard := view.Snapshot()
			if state != sentState {
				if !browserWriteJSON(conn, state) {
					return
				}
				sentState = state
			}
			if prompt != nil && !browserWriteJSON(conn, prompt) {
				return
			}
			if clipboard != nil && !browserWriteJSON(conn, clipboard) {
				return
			}
			if len(image) != 0 && !browserWrite(conn, websocket.BinaryMessage, image) {
				return
			}
		}
	}
}

func readBrowserSocket(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc, limit int64, use func([]byte) bool) {
	defer cancel()
	conn.SetReadLimit(limit)
	heard := func() { _ = conn.SetReadDeadline(time.Now().Add(peerTimeout)) }
	heard()
	conn.SetPongHandler(func(string) error { heard(); return nil })
	for ctx.Err() == nil {
		kind, data, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage || !use(data) {
			return
		}
		heard()
	}
}

func browserPing(conn *websocket.Conn) bool {
	return conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeStall)) == nil
}

func browserWrite(conn *websocket.Conn, kind int, data []byte) bool {
	_ = conn.SetWriteDeadline(time.Now().Add(writeStall))
	return conn.WriteMessage(kind, data) == nil
}

func browserWriteJSON(conn *websocket.Conn, value any) bool {
	data, err := json.Marshal(value)
	return err == nil && browserWrite(conn, websocket.TextMessage, data)
}

func (s *Server) browserDevTools(w http.ResponseWriter, r *http.Request) {
	if !s.browserLogin(w, r, true) {
		return
	}
	name := r.PathValue("asset")
	data, ok := s.browser.Frontend(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) {
	case ".js", ".mjs":
		contentType = "text/javascript; charset=utf-8"
	case ".wasm":
		contentType = "application/wasm"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; frame-src 'self' blob:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
}
