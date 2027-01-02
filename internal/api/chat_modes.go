package api

import (
	"errors"
	"net/http"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// chatModes answers GET /sessions/{id}/chat/modes with the permission modes that the session can
// change to, the one it was started with, and the one its screen tells, empty when it does not.
func (s *Server) chatModes(w http.ResponseWriter, r *http.Request) {
	modes, err := s.cfg.Supervisor.Modes(r.Context(), r.PathValue("id"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"modes": append([]store.PermissionMode{}, modes.Offered...), "began": modes.Began, "harness": modes.Harness, "now": modes.Now})
}

// ChatModeInput is the permission mode that a person chose. Sure says that they confirmed one that
// asks less than the one before.
type ChatModeInput struct {
	Mode store.PermissionMode `json:"mode"`
	Sure bool                 `json:"sure"`
}

// chatMode answers POST /sessions/{id}/chat/mode. The mode in the answer is the one that the
// agent's screen told, and absent when it told none.
func (s *Server) chatMode(w http.ResponseWriter, r *http.Request) {
	var in ChatModeInput
	if !readBody(w, r, &in) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	result, err := s.cfg.Supervisor.ChooseMode(ctx, r.PathValue("id"), in.Mode, in.Sure)
	if errors.Is(err, supervisor.ErrNoMode) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "The agent does not offer this mode here. Nothing was changed."})
		return
	}
	if err != nil {
		writeWriterError(w, err)
		return
	}
	body := map[string]any{"outcome": result.Outcome}
	if result.Reason != "" {
		body["reason"] = result.Reason
	}
	if result.Mode != "" {
		body["mode"] = result.Mode
	}
	writeJSON(w, http.StatusOK, body)
}
