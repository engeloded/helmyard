package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

func (s *Server) inspectBrowser(w http.ResponseWriter, r *http.Request) {
	if !s.browserLogin(w, r, true) || !browserSameOrigin(w, r) {
		return
	}
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer done()
	view, login := r.URL.Query().Get("view"), loginOf(r)
	if !s.browser.InspectorAllowed(view, login, nil) {
		writeJSON(w, http.StatusForbidden, apiError{Error: "Take control of Browser to use DevTools"})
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
	inspector, err := s.browser.Inspect(ctx, view, login)
	if err != nil {
		return
	}
	defer s.browser.ReleaseInspector(inspector)
	replies := make(chan []byte, 1)
	go readBrowserSocket(ctx, conn, cancel, 256<<10, func(data []byte) bool {
		response, err := s.browser.InspectorInput(ctx, view, login, inspector, data)
		if err != nil {
			return false
		}
		if len(response) == 0 {
			return true
		}
		select {
		case replies <- response:
			return true
		case <-ctx.Done():
			return false
		}
	})
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if !s.browser.InspectorAllowed(view, login, inspector) || !browserPing(conn) {
				return
			}
		case event, ok := <-inspector.Events():
			if !ok || !s.browser.InspectorAllowed(view, login, inspector) || !browserWrite(conn, websocket.TextMessage, event) {
				return
			}
		case response := <-replies:
			if !s.browser.InspectorAllowed(view, login, inspector) || !browserWrite(conn, websocket.TextMessage, response) {
				return
			}
		}
	}
}
