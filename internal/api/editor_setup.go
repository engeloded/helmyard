package api

import (
	"context"
	"net/http"

	"github.com/engeloded/helmyard/internal/editor"
)

const (
	editorInstall   = "install"
	editorUninstall = "uninstall"
)

func (s *Server) editorTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/editor":            s.editorSetup,
		"POST /api/editor/install":   s.installEditor,
		"POST /api/editor/uninstall": s.uninstallEditor,
	}
}

func (s *Server) editorSetup(w http.ResponseWriter, r *http.Request) {
	s.answerEditor(w, r, http.StatusOK)
}

func (s *Server) answerEditor(w http.ResponseWriter, r *http.Request, code int) {
	if s.cfg.Editor == nil {
		writeJSON(w, http.StatusOK, map[string]any{"supported": false})
		return
	}
	job := s.editorJob.view() // before the state, which is then at least as new
	status, err := s.cfg.Editor(&s.editorJob).Status(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, code, map[string]any{
		"supported": true, "installed": status.Installed, "running": status.Running(), "version": status.Version,
		"offered": status.Pinned, "license": editor.LicenseLink, "accepted": status.Accepted, "job": job,
	})
}

// installEditor installs the version whose license the user accepted on the page, and nothing
// without that.
func (s *Server) installEditor(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AcceptLicense bool   `json:"accept_license"`
		Version       string `json:"version"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if s.cfg.Editor == nil {
		s.noEditor(w)
		return
	}
	e := s.cfg.Editor(&s.editorJob)
	if !body.AcceptLicense {
		writeError(w, r, invalidRequest("accept_license is required: the license is at "+editor.LicenseLink))
		return
	}
	if body.Version != e.Pin.Version {
		writeJSON(w, http.StatusConflict, apiError{Error: "Helmyard installs VS Code " + e.Pin.Version + " now: look at its license again", Reason: "editor_changed"})
		return
	}
	s.runEditorJob(w, r, editorInstall, func(ctx context.Context) error { return e.Install(ctx, true) })
}

func (s *Server) uninstallEditor(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Editor == nil {
		s.noEditor(w)
		return
	}
	e := s.cfg.Editor(&s.editorJob)
	s.runEditorJob(w, r, editorUninstall, func(ctx context.Context) error { return e.Uninstall(ctx, false) })
}

func (s *Server) noEditor(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotFound, apiError{Error: "VS Code cannot be installed on this machine"})
}

func (s *Server) runEditorJob(w http.ResponseWriter, r *http.Request, action string, do func(context.Context) error) {
	busy := apiError{Error: "VS Code is being installed or removed already", Reason: "editor_busy"}
	if s.runJob(w, r, &s.editorJob, "editor "+action, action, busy, do) {
		s.answerEditor(w, r, http.StatusAccepted)
	}
}
