package api

import (
	"errors"
	"net/http"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
)

const noSuchKind = "there is no such kind of alert"

func (s *Server) listAlertKinds(w http.ResponseWriter, _ *http.Request) {
	items := []notifier.Switch{}
	if s.cfg.AlertSwitches != nil {
		items = s.cfg.AlertSwitches.List()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) setAlertKind(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind marker.Kind `json:"kind"`
		On   *bool       `json:"on"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if in.On == nil {
		writeError(w, r, invalidRequest("on must be true or false"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if s.cfg.AlertSwitches == nil {
		writeError(w, r, invalidRequest(noSuchKind))
		return
	}
	switch err := s.cfg.AlertSwitches.Set(in.Kind, *in.On); {
	case errors.Is(err, notifier.ErrNoSwitch):
		writeError(w, r, invalidRequest(noSuchKind))
	case err != nil:
		writeError(w, r, err)
	default:
		s.listAlertKinds(w, r)
	}
}
