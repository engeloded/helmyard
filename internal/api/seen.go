package api

import (
	"net/http"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// maxWaitKey bounds the key of a wait that a page names.
const maxWaitKey = 300

// seen keeps that the user has seen the finished turn that a page showed. The page names the wait and
// not a time, so a request that arrives late cannot mark a turn that was never shown. One that waits
// no more, and a question, write nothing.
func (s *Server) seen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.Key == "" || len(body.Key) > maxWaitKey {
		writeError(w, r, invalidRequest("key must have 1 to 300 characters"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	id := r.PathValue("id")
	if _, err := s.cfg.Store.GetSession(id); err != nil {
		writeError(w, r, err)
		return
	}
	for _, wait := range s.cfg.Waits() {
		if wait.Key == body.Key && wait.LedgerID == id && wait.Asks == marker.Message {
			if err := s.cfg.Store.SeeTurn(id, wait.SessionID, wait.TurnEnd); err != nil {
				writeError(w, r, err)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// SeenEnd identifies a finished turn that an idle session can put back in Finished.
type SeenEnd struct {
	Key  string
	Seen store.SeenTurn
}

func (s *Server) seenEnds() map[string]SeenEnd {
	if s.cfg.SeenEnds == nil {
		return nil
	}
	return s.cfg.SeenEnds()
}

func (end SeenEnd) keyFor(live Live) string {
	if live.Activity == watcher.Idle && !live.AgentExited && live.Paused == nil && end.Seen.ConversationID == live.SessionID {
		return end.Key
	}
	return ""
}

func (s *Server) unread(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.Key == "" || len(body.Key) > maxWaitKey {
		writeError(w, r, invalidRequest("key must have 1 to 300 characters"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	id := r.PathValue("id")
	if _, err := s.cfg.Store.GetSession(id); err != nil {
		writeError(w, r, err)
		return
	}
	end := s.seenEnds()[id]
	if end.Key != body.Key {
		writeError(w, r, store.ErrStateChanged)
		return
	}
	if err := s.cfg.Store.ReopenSeenTurn(id, end.Seen); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
