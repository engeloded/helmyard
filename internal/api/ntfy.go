package api

import (
	"net/http"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/notifier"
)

// ntfyTest sends one test message. With a text, it goes by that configuration, so that a page
// can try what it has not saved yet; without, by the one in force.
func (s *Server) ntfyTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text *string `json:"text"`
	}
	if !readBody(w, r, &body) {
		return
	}
	c := s.cfg.Config
	to, public, allowed, listen := c.Alerts.Ntfy, c.PublicURL, c.AllowedOrigins, s.cfg.Listen
	if body.Text == nil {
		if !to.Enabled {
			writeJSON(w, http.StatusConflict, apiError{Error: "ntfy is off: turn it on in the settings and apply them", Reason: "ntfy_off"})
			return
		}
	} else {
		check, err := s.checkNew(r.Context(), []byte(*body.Text))
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !check.Valid {
			refuseConfig(w, http.StatusUnprocessableEntity, check)
			return
		}
		to, public, allowed = check.Settings.Alerts.Ntfy, check.Settings.PublicURL, check.Settings.AllowedOrigins
		if s.cfg.ListenBy == "" {
			listen = check.Settings.Listen
		}
	}
	if to.Topic == "" {
		writeJSON(w, http.StatusConflict, apiError{Error: "ntfy has no topic yet", Reason: "ntfy_off"})
		return
	}
	record := ""
	if s.cfg.Remote != nil {
		record = s.cfg.Remote.Origin
	}
	base, _ := config.LinkBase(public, allowed, record, listen, s.waitsFor())
	if err := notifier.NewNtfy(to, base).Test(r.Context()); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "ntfy_failed"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
