package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/pullurl"
	"github.com/engeloded/sessionbay/internal/store"
)

type sessionPull struct {
	URL       string `json:"url,omitempty"`
	Source    string `json:"source,omitempty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
}

func manualPull(url string) sessionPull {
	if url == "" {
		return sessionPull{}
	}
	return sessionPull{URL: url, Source: "manual"}
}

func (s *Server) getSessionPull(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	state, err := s.cfg.Store.SessionPull(id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if state.URL.Valid || row.Harness.IsShell() {
		writeJSON(w, http.StatusOK, manualPull(state.URL.String))
		return
	}
	pull := s.detectSessionPull(r, id, state.Scan)
	writeJSON(w, http.StatusOK, pull)
}

func (s *Server) detectSessionPull(r *http.Request, id, saved string) sessionPull {
	file, err := s.mainChatFile(r, true)
	var none chat.NoConversation
	if err != nil && (errors.As(err, &none) || errors.Is(err, store.ErrNotFound) || errors.Is(err, os.ErrNotExist)) {
		return sessionPull{}
	}
	if err != nil {
		return sessionPull{Source: "unavailable"}
	}
	return s.advanceSessionPull(id, saved, file)
}

func (s *Server) advanceSessionPull(id, saved string, file chat.File) sessionPull {
	var previous chat.PullScan
	if saved != "" && json.Unmarshal([]byte(saved), &previous) != nil {
		previous = chat.PullScan{}
	}
	found, err := chat.ReadPullScan(file, previous)
	if err != nil {
		return sessionPull{Source: "unavailable"}
	}
	data, err := json.Marshal(found)
	if err != nil || (string(data) != saved && s.cfg.Store.AdvanceSessionPull(id, saved, string(data)) != nil) {
		return sessionPull{Source: "unavailable"}
	}
	switch {
	case found.More:
		return sessionPull{Source: "checking"}
	case found.Ambiguous:
		return sessionPull{Ambiguous: true}
	case found.URL != "":
		return sessionPull{URL: found.URL, Source: "transcript"}
	default:
		return sessionPull{}
	}
}

func (s *Server) setSessionPull(w http.ResponseWriter, r *http.Request) {
	url := ""
	if r.Method == http.MethodPut {
		var body struct {
			URL string `json:"url"`
		}
		if !readBody(w, r, &body) {
			return
		}
		url = pullurl.Canonical(body.URL)
		if url == "" {
			writeError(w, r, invalidRequest("enter a GitHub pull request URL"))
			return
		}
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.cfg.Store.SetSessionPull(r.PathValue("id"), url); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, manualPull(url))
}
