package api

import (
	"errors"
	"io"
	"net/http"

	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// maxReport bounds what the plugin in an agent can say at once.
const maxReport = 4 << 10

// chatReported takes from the plugin in an agent what that runs with now: POST
// /sessions/{id}/chat/reported. It is admitted as chatDraft is, and answered with nothing. The plugin
// says it again after a conflict and after a failure of the daemon, and after nothing else.
func (s *Server) chatReported(w http.ResponseWriter, r *http.Request) {
	if !isOwnReport(s.cfg.DraftKey, r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxReport))
	if err != nil {
		http.Error(w, "The report could not be read.", http.StatusBadRequest)
		return
	}
	said, err := claudemod.Read(body)
	if err != nil {
		http.Error(w, "This is no report.", http.StatusBadRequest)
		return
	}
	switch err := s.cfg.Supervisor.TakeReport(r.Context(), r.PathValue("id"), said); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, supervisor.ErrEarlyReport):
		http.Error(w, "The session is not known to run yet.", http.StatusConflict)
	case errors.Is(err, supervisor.ErrStaleReport), errors.Is(err, store.ErrRunChanged), errors.Is(err, store.ErrNotFound):
		http.Error(w, "No such session runs.", http.StatusNotFound)
	default:
		writeError(w, r, err)
	}
}
