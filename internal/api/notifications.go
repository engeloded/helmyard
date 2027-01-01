package api

import (
	"net/http"
	"strconv"

	"github.com/engeloded/sessionbay/internal/notifier"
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
	if login := loginOf(r); login != "" {
		for i := range items { // a copy of the bell's
			items[i].Own = items[i].Key == notifier.DeviceKey(login)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// rangFor reports whether a bell is for who asks. Another SessionBay gets those of this one alone, and not what
// this one heard from a third. What is about this one's own devices is not for it either: its user has a list of
// their own, and the link would lead to that one. Nor is a pull request, which it asks GitHub of itself.
func rangFor(r *http.Request, bell notifier.Bell) bool {
	return bell.Server == "" && bell.Asks != notifier.NewDevice && !notifier.IsPull(bell.Asks) || !isPeer(r)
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
