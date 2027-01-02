package api

import (
	"net/http"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// healthz is what a caller with a credential gets; the guard answers the others.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	snapshot := s.feed.current()
	body := map[string]any{
		"status": "ok", "ws_clients": s.gate.held(), "time": time.Now().UTC(), "default_cwd": s.cfg.Home,
		"version": s.cfg.Version, "commit": s.cfg.Commit,
		"unparseable_count": snapshot.UnparseableCount, "derived_updated_at": snapshot.UpdatedAt,
	}
	if s.cfg.Hooks != nil {
		body["hooks"] = s.cfg.Hooks()
	}
	if missing := s.missingHooks(); missing != nil {
		body["missing_hooks"] = missing // for "sessionbay servers" on another machine
	}
	if s.setupPending() {
		body["setup"] = true
	}
	alerts := map[string]any{"browser": s.cfg.Config.Alerts.Browser, "push": s.cfg.Push != nil, "seen_within_minutes": s.cfg.Config.Alerts.SeenWithinMinutes}
	if s.cfg.Config.Alerts.Ntfy.Enabled {
		alerts["ntfy"] = true
	}
	body["alerts"] = alerts
	if status := s.pullStatus(); status != pullsMissing {
		body["github"] = status
	}
	body["tasks"] = "off"
	if s.cfg.Config.HasTasks() {
		body["tasks"] = "on"
	}
	if s.cfg.Config.Experimental.Jira {
		body["jira"] = true
	}
	body["palette"] = s.cfg.Config.Theme.Palette
	body["clock"] = s.cfg.Config.Theme.Clock
	body["editor"] = s.editorHealth()
	if s.cfg.EditorReleases != nil {
		body["editor_update"] = s.editorReleaseStatus(s.editorState().Version, s.editorJob.view())
	}
	if s.cfg.Updates != nil {
		body["update"] = s.cfg.Updates.Status()
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) recoveryList(w http.ResponseWriter, r *http.Request) {
	entries, err := s.cfg.Recovery.List(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	_, view, err := s.view()
	if err != nil {
		writeError(w, r, err)
		return
	}
	type item struct {
		Session     Session `json:"session"`
		Waiting     bool    `json:"waiting"`
		AfterReboot bool    `json:"after_reboot"`
		Reason      string  `json:"reason"`
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		items = append(items, item{s.toSession(e.Session, view), e.Waiting, e.AfterReboot, e.Reason})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// agents lists what can be started, the agents whose program is on this machine, and apart from
// them those that cannot be, with the reason. Addresses and keys are the configuration's.
func (s *Server) agents(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		Name    string        `json:"name"`
		Harness store.Harness `json:"harness"`
		Models  []string      `json:"models"`
		// OtherProvider says that the models which the program itself offers need not be there.
		OtherProvider bool `json:"other_provider,omitempty"`
	}
	c := s.cfg.Config
	items := make([]item, 0, len(c.Agents))
	for _, a := range c.Agents {
		if !s.onMachine(a) {
			continue
		}
		items = append(items, item{a.Name, a.Harness, append([]string{}, a.Models...), a.BaseURL != ""})
	}
	body := map[string]any{"default": s.usualAgent(""), "permission_mode": c.Permissions, "items": items}
	if unavailable, missing := s.unavailable(); len(unavailable) > 0 {
		body["unavailable"] = unavailable
		if missing != "" {
			body["default_missing"] = missing
		}
	}
	writeJSON(w, http.StatusOK, body)
}

type actionChoice struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Agent string `json:"agent,omitempty"`
}

type match struct {
	Type    []string `json:"type,omitempty"`
	Project []string `json:"project,omitempty"`
	Label   []string `json:"label,omitempty"`
	Status  []string `json:"status,omitempty"`
}

func (s *Server) actions(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		actionChoice
		For match `json:"for"`
	}
	items := make([]item, 0, len(s.cfg.Config.Actions))
	for _, a := range s.cfg.Config.Actions {
		items = append(items, item{actionChoice{a.Name, a.Label, a.Agent}, match(a.For)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
