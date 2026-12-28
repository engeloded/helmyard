package api

import (
	"net/http"
	"strconv"

	"github.com/engeloded/helmyard/internal/notifier"
)

// maxBells is how many one answer holds.
const maxBells = 50

func (s *Server) listBells(w http.ResponseWriter, r *http.Request) {
	limit := maxBells
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, r, invalidRequest("limit must be a positive number"))
			return
		}
		limit = min(n, maxBells)
	}
	items := []notifier.Bell{}
	for _, bell := range s.cfg.Bell.Recent(0) {
		if len(items) < limit && rangFor(r, bell) {
			items = append(items, bell)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// rangFor reports whether a bell is for who asks. Another Helmyard gets those of this one's sessions
// alone: not what this one heard from a third, and no pull request, which it asks GitHub of itself.
func rangFor(r *http.Request, bell notifier.Bell) bool {
	return !isPeer(r) || bell.Server == "" && !notifier.IsPull(bell.Asks)
}

func (s *Server) dismissBell(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		writeError(w, r, invalidRequest("id must be a positive number"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if !s.cfg.Bell.Dismiss(id) {
		writeJSON(w, http.StatusNotFound, apiError{Error: "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": id})
}

func (s *Server) clearBells(w http.ResponseWriter, r *http.Request) {
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.cfg.Bell.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}
