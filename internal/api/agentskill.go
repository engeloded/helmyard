package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/store"
)

// AgentSkill looks after the skill that tells the agents how to use the command line. It costs tokens, so
// nothing installs it but the user's own click or command.
type AgentSkill interface {
	Status() []agentskill.Status
	Install(h store.Harness, shown agentskill.State) error
	Remove(h store.Harness, shown agentskill.State) error
}

func (s *Server) agentSkillTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/agent-skill":          func(w http.ResponseWriter, _ *http.Request) { s.answerAgentSkill(w) },
		"POST /api/agent-skill/install": s.changeAgentSkill("installed", AgentSkill.Install),
		"POST /api/agent-skill/remove":  s.changeAgentSkill("removed", AgentSkill.Remove),
	}
}

func (s *Server) answerAgentSkill(w http.ResponseWriter) {
	items := []agentskill.Status{}
	if s.cfg.AgentSkill != nil {
		items = s.cfg.AgentSkill.Status()
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "text": agentskill.Text(), "cost": agentskill.CostOf()})
}

// changeAgentSkill changes it for one agent. state is what the page showed.
func (s *Server) changeAgentSkill(what string, change func(AgentSkill, store.Harness, agentskill.State) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Harness store.Harness    `json:"harness"`
			State   agentskill.State `json:"state"`
		}
		if !readBody(w, r, &body) {
			return
		}
		if body.Harness == "" || body.State == "" || s.cfg.AgentSkill == nil {
			writeError(w, r, invalidRequest("harness and state are required, as GET /api/agent-skill says them"))
			return
		}
		_, done, ok := s.act(w, r)
		if !ok {
			return
		}
		defer done()
		if err := change(s.cfg.AgentSkill, body.Harness, body.State); err != nil {
			reason := "skill_failed"
			if errors.Is(err, agentskill.ErrChanged) {
				reason = "skill_changed"
			}
			writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reason})
			return
		}
		log.Printf("api: the skill of %s was %s", body.Harness, what)
		s.answerAgentSkill(w)
	}
}
