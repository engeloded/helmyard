package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/update"
)

const (
	editorInstall   = "install"
	editorUninstall = "uninstall"
	editorUpgrade   = "update"
	// maxEditorSteps bounds what is kept of a job's output. A failed one ends with lines of the journal.
	maxEditorSteps = 60
)

// editorJob is one install or removal. It outlives the request that began it: the first opening of
// the editor takes minutes, and the page can be left meanwhile.
type editorJob struct {
	mu      sync.Mutex
	action  string
	version string
	started time.Time
	running bool
	steps   []string
	failure string
}

// editorJobView is the job as the page has it.
type editorJobView struct {
	Action  string    `json:"action"`
	Version string    `json:"version,omitempty"`
	Started time.Time `json:"started_at"`
	Running bool      `json:"running"`
	Steps   []string  `json:"steps"`
	Error   string    `json:"error,omitempty"`
}

func (j *editorJob) begin(action, version string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		return false
	}
	j.action, j.running, j.steps, j.failure = action, true, nil, ""
	j.version, j.started = version, time.Now().UTC()
	return true
}

func (j *editorJob) end(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.running = false
	if err != nil {
		j.failure = err.Error()
	}
}

func (j *editorJob) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running
}

// view is nil before the first job.
func (j *editorJob) view() *editorJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.action == "" {
		return nil
	}
	return &editorJobView{Action: j.action, Version: j.version, Started: j.started, Running: j.running, Steps: append([]string{}, j.steps...), Error: j.failure}
}

// Write takes what the installer says, which it writes in whole lines.
func (j *editorJob) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for line := range strings.Lines(string(p)) {
		if line = strings.TrimSpace(line); line != "" {
			j.steps = append(j.steps, line)
		}
	}
	j.steps = j.steps[max(0, len(j.steps)-maxEditorSteps):]
	return len(p), nil
}

func (s *Server) editorTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/editor":               s.editorSetup,
		"POST /api/editor/repair":       s.repairEditor,
		"POST /api/editor/install":      s.installEditor,
		"POST /api/editor/uninstall":    s.uninstallEditor,
		"POST /api/editor/update/check": s.checkEditorUpdate,
		"POST /api/editor/update":       s.startEditorUpdate,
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
		"pin_is_newer": update.Newer(status.Pinned, status.Version),
		"updates":      s.editorReleaseStatus(status.Version, job),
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
		writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay installs VS Code " + e.Pin.Version + " now: look at its license again", Reason: "editor_changed"})
		return
	}
	current := s.editorState().Version
	if update.Newer(current, e.Pin.Version) {
		writeJSON(w, http.StatusConflict, apiError{Error: "Repair the installed VS Code version in Settings", Reason: "editor_changed"})
		return
	}
	action := editorInstall
	var attempt *editor.UpdateAttempt
	if current != "" && current != e.Pin.Version {
		action = editorUpgrade
		attempt = &editor.UpdateAttempt{From: current, To: e.Pin.Version, Commit: e.Pin.Commit}
	}
	s.runEditorJob(w, r, action, e.Pin.Version, attempt, func(ctx context.Context) error { return e.Install(ctx, true) })
}

func (s *Server) repairEditor(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Editor == nil {
		s.noEditor(w)
		return
	}
	var body struct {
		Version string `json:"version"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.Version == "" || s.editorState().Version != body.Version {
		writeJSON(w, http.StatusConflict, apiError{Error: "The installed VS Code version changed: look again", Reason: "editor_changed"})
		return
	}
	e := s.cfg.Editor(&s.editorJob)
	s.runEditorJob(w, r, editorInstall, body.Version, nil, func(ctx context.Context) error { return e.Repair(ctx, body.Version) })
}

func (s *Server) uninstallEditor(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Editor == nil {
		s.noEditor(w)
		return
	}
	e := s.cfg.Editor(&s.editorJob)
	s.runEditorJob(w, r, editorUninstall, "", nil, func(ctx context.Context) error { return e.Uninstall(ctx, false) })
}

func (s *Server) noEditor(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotFound, apiError{Error: "VS Code cannot be installed on this machine"})
}

// runEditorJob answers at once. The end of the daemon cuts the job off; an install that is asked for
// again completes it.
func (s *Server) runEditorJob(w http.ResponseWriter, r *http.Request, action, version string, attempt *editor.UpdateAttempt, do func(context.Context) error) {
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	s.updateMu.Lock()
	appBusy := s.appUpdateRunning()
	begun := !appBusy && s.editorJob.begin(action, version)
	s.updateMu.Unlock()
	if !begun {
		done()
		if appBusy {
			writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay is updating: try again when it is done", Reason: "update_busy"})
		} else {
			writeJSON(w, http.StatusConflict, apiError{Error: "Another VS Code operation is in progress", Reason: "editor_busy"})
		}
		return
	}
	if attempt != nil {
		attempt.Started = s.editorJob.view().Started
		if err := attempt.Save(s.cfg.DataDir); err != nil {
			s.editorJob.end(err)
			done()
			writeError(w, r, err)
			return
		}
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	release := s.gate.hold(&canceler{cancel}, "")
	go func() {
		defer done()
		defer release()
		defer cancel()
		err := do(ctx)
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("SessionBay stopped before this was done: %w", err)
		}
		if err != nil {
			log.Printf("api: editor %s: %v", action, err)
		} else {
			log.Printf("api: editor %s: done", action)
		}
		if attempt != nil {
			attempt.Finished = true
			if err != nil {
				attempt.Error = err.Error()
			}
			s.saveEditorAttempt(*attempt)
		}
		s.editorJob.end(err)
	}()
	s.answerEditor(w, r, http.StatusAccepted)
}
