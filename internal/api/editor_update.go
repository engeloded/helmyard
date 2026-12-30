package api

import (
	"context"
	"net/http"

	"github.com/engeloded/helmyard/internal/editor"
)

type editorReleaseView struct {
	editor.UpdateStatus
	Current string         `json:"current"`
	Job     *editorJobView `json:"job,omitempty"`
}

func (s *Server) editorReleaseStatus(current string, job *editorJobView) *editorReleaseView {
	if s.cfg.EditorReleases == nil {
		return nil
	}
	view := &editorReleaseView{UpdateStatus: s.cfg.EditorReleases.Status(current), Current: current}
	if current != "" && job != nil && job.Action == editorUpgrade {
		view.Job = job
	}
	return view
}

func (s *Server) checkEditorUpdate(w http.ResponseWriter, r *http.Request) {
	if s.cfg.EditorReleases == nil {
		s.noEditor(w)
		return
	}
	s.cfg.EditorReleases.Check(r.Context())
	s.answerEditor(w, r, http.StatusOK)
}

func (s *Server) startEditorUpdate(w http.ResponseWriter, r *http.Request) {
	if s.cfg.EditorReleases == nil || s.cfg.Editor == nil {
		s.noEditor(w)
		return
	}
	var body struct {
		Version       string `json:"version"`
		OfferID       string `json:"offer_id"`
		AcceptLicense bool   `json:"accept_license"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if !body.AcceptLicense {
		writeError(w, r, invalidRequest("accept_license is required: the license is at "+editor.LicenseLink))
		return
	}
	offer, err := s.cfg.EditorReleases.Confirm(s.editorState().Version, body.Version, body.OfferID)
	if err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "editor_changed"})
		return
	}
	e := s.cfg.Editor(&s.editorJob)
	s.runEditorJob(w, r, editorUpgrade, offer.Version, func(ctx context.Context) error {
		return e.Upgrade(ctx, offer)
	})
}
