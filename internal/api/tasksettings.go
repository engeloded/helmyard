package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// settingsTable are the routes of the settings of a board, where the project's source keeps some. The text
// can name a command that the engine runs, as the configuration can. It is never logged.
func (s *Server) settingsTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/tasks/settings":        s.taskSettings,
		"PUT /api/tasks/settings":        s.saveTaskSettings,
		"POST /api/tasks/settings/check": s.checkTaskSettings,
	}
}

// writerOf is keeperOf for what changes settings, or tries to.
func (s *Server) writerOf(ctx context.Context, body settingsBody) (tracker.SettingsKeeper, error) {
	keeper, err := s.keeperOf(body.Project)
	if err != nil {
		return keeper, err
	}
	p, err := s.cfg.Tickets.Named(body.Project)
	if err == nil {
		err = s.sameSource(ctx, p, body.Board, body.Origin)
	}
	if errors.Is(err, errNoBoard) {
		// Saving the settings is what repairs such a board, and their revision says which file is meant.
		err = nil
	}
	return keeper, err
}

// keeperOf is the source of the project, for the settings of its boards. It is taken as it is, as
// the guard has no settings.
func (s *Server) keeperOf(project string) (tracker.SettingsKeeper, error) {
	p, err := s.cfg.Tickets.Named(project)
	if err != nil {
		return nil, err
	}
	keeper, ok := p.Source.(tracker.SettingsKeeper)
	if !ok {
		return nil, tracker.Fail(tracker.NotFound, "The boards of this project have no settings of their own.")
	}
	return keeper, nil
}

// settingsRefused is why settings were not taken, and at which key.
type settingsRefused struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
	Key    string `json:"key,omitempty"`
}

func writeSettingsError(w http.ResponseWriter, r *http.Request, err error) {
	var refused *tracker.SettingsError
	if !errors.As(err, &refused) {
		writeTrackerError(w, r, err)
		return
	}
	status := http.StatusUnprocessableEntity
	switch refused.Code {
	case tracker.SettingsChanged, tracker.SettingsBusy:
		status = http.StatusConflict
	case tracker.SettingsMissing:
		status = http.StatusNotFound
	}
	writeJSON(w, status, settingsRefused{refused.Message, "settings_" + refused.Code, refused.Key})
}

func (s *Server) taskSettings(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	keeper, err := s.keeperOf(r.URL.Query().Get("project"))
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	found, err := keeper.ReadSettings(ctx, r.URL.Query().Get("board"))
	if err != nil {
		writeSettingsError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, found)
}

type settingsBody struct {
	inProject
	Text     *string `json:"text"`
	Revision *string `json:"revision"`
}

func readSettingsBody(w http.ResponseWriter, r *http.Request) (settingsBody, bool) {
	var body settingsBody
	if !readBody(w, r, &body) {
		return body, false
	}
	if body.Text == nil || body.Revision == nil {
		writeError(w, r, invalidRequest("text and revision are required"))
		return body, false
	}
	return body, true
}

func (s *Server) checkTaskSettings(w http.ResponseWriter, r *http.Request) {
	body, ok := readSettingsBody(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	keeper, err := s.writerOf(ctx, body)
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	if _, err := keeper.SaveSettings(ctx, body.Board, *body.Text, *body.Revision, true); err != nil {
		writeSettingsError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

func (s *Server) saveTaskSettings(w http.ResponseWriter, r *http.Request) {
	body, ok := readSettingsBody(w, r)
	if !ok {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	keeper, err := s.writerOf(ctx, body)
	if err != nil {
		writeTrackerError(w, r, err)
		return
	}
	revision, err := keeper.SaveSettings(ctx, body.Board, *body.Text, *body.Revision, false)
	if err != nil {
		writeSettingsError(w, r, err)
		return
	}
	log.Print("api: the settings of a ticket board were saved")
	writeJSON(w, http.StatusOK, map[string]any{"revision": revision})
}
