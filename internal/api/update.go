package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/update"
)

// Updates looks for newer releases and starts the update that the user approved.
type Updates interface {
	Status() update.Status
	Look(ctx context.Context) error
	Start(ctx context.Context, version string) error
}

func (s *Server) updateTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"POST /api/update":       s.startUpdate,
		"POST /api/update/check": s.lookForUpdate,
	}
}

func (s *Server) noUpdates(w http.ResponseWriter) bool {
	if s.cfg.Updates != nil {
		return false
	}
	writeJSON(w, http.StatusNotFound, apiError{Error: "this is a build from the source, which is never updated by itself"})
	return true
}

// lookForUpdate asks for the newest release now. That it could not be read is in the answer.
func (s *Server) lookForUpdate(w http.ResponseWriter, r *http.Request) {
	if s.noUpdates(w) {
		return
	}
	if err := s.cfg.Updates.Look(r.Context()); err != nil {
		log.Printf("api: %v", err)
	}
	writeJSON(w, http.StatusOK, s.cfg.Updates.Status())
}

// startUpdate begins the update to the version that the user saw and approved, and nothing else: no
// part of where it comes from is the caller's. It outlives this daemon, which it restarts.
func (s *Server) startUpdate(w http.ResponseWriter, r *http.Request) {
	if s.noUpdates(w) {
		return
	}
	var body struct {
		Version string `json:"version"`
	}
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	if s.refuseBusyEditor(w) {
		return
	}
	if s.cfg.DataDir != "" && editor.Switching(s.cfg.DataDir) {
		writeJSON(w, http.StatusConflict, apiError{Error: "VS Code has an interrupted update: retry it or repair VS Code first", Reason: "editor_busy"})
		return
	}
	err := s.cfg.Updates.Start(ctx, body.Version)
	for known, reason := range map[error]string{
		update.ErrBusy: "update_busy", update.ErrNotOffered: "update_changed", update.ErrByHand: "update_by_hand",
	} {
		if errors.Is(err, known) {
			writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reason})
			return
		}
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	log.Printf("api: an update to %s was approved", body.Version)
	writeJSON(w, http.StatusAccepted, s.cfg.Updates.Status())
}

func (s *Server) appUpdateRunning() bool {
	if s.cfg.Updates == nil {
		return false
	}
	job := s.cfg.Updates.Status().Job
	return job != nil && job.Running
}
