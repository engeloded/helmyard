package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/engeloded/helmyard/internal/agentconf"
	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/store"
)

// AgentConfig shows and changes the agents' own global configuration.
type AgentConfig interface {
	Agents() []store.Harness
	Read(ctx context.Context) []agentconf.Agent
	Preview(ctx context.Context, changes agentconf.Changes) (agentconf.Plan, error)
	Save(ctx context.Context, changes agentconf.Changes, plan string) error
}

// agentConfigTable is open to whoever is logged in, as the configuration of the app is: both decide
// which programs run. What stands in the files is never logged.
func (s *Server) agentConfigTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/agent-config":          s.agentConfig,
		"PUT /api/agent-config":          s.saveAgentConfig,
		"POST /api/agent-config/preview": s.previewAgentConfig,
	}
}

func (s *Server) answerAgentConfig(ctx context.Context, w http.ResponseWriter) {
	agents, fields := []agentconf.Agent{}, []agentconf.Field{}
	if s.cfg.AgentConfig != nil {
		agents, fields = s.cfg.AgentConfig.Read(ctx), agentconf.Fields(s.cfg.AgentConfig.Agents())
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": agents, "fields": fields})
}

func (s *Server) agentConfig(w http.ResponseWriter, r *http.Request) {
	s.answerAgentConfig(r.Context(), w)
}

type agentConfigBody struct {
	Changes agentconf.Changes `json:"changes"`
	Plan    string            `json:"plan"`
}

func (s *Server) readAgentConfig(w http.ResponseWriter, r *http.Request) (body agentConfigBody, ok bool) {
	if !readBody(w, r, &body) {
		return body, false
	}
	if len(body.Changes) == 0 || s.cfg.AgentConfig == nil {
		writeError(w, r, invalidRequest("changes are required"))
		return body, false
	}
	return body, true
}

func refuseAgentConfig(w http.ResponseWriter, err error) {
	var invalid *agentconf.Invalid
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusUnprocessableEntity, apiError{Error: err.Error(), Reason: "invalid_agent_config"})
	case errors.Is(err, agentconf.ErrChanged):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "agent_config_changed"})
	default:
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "agent_config_failed"})
	}
}

func (s *Server) previewAgentConfig(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readAgentConfig(w, r)
	if !ok {
		return
	}
	plan, err := s.cfg.AgentConfig.Preview(r.Context(), body.Changes)
	if err != nil {
		refuseAgentConfig(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// saveAgentConfig does what the preview of that plan showed, and nothing else.
func (s *Server) saveAgentConfig(w http.ResponseWriter, r *http.Request) {
	body, ok := s.readAgentConfig(w, r)
	if !ok {
		return
	}
	if body.Plan == "" {
		writeError(w, r, invalidRequest("plan is required: the id that the preview gave"))
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.cfg.AgentConfig.Save(ctx, body.Changes, body.Plan); err != nil {
		refuseAgentConfig(w, err)
		return
	}
	log.Print("api: the agents' own configuration was changed")
	s.answerAgentConfig(ctx, w)
}

// onMachine reports whether the agent's program is found.
func (s *Server) onMachine(a config.Agent) bool {
	if s.cfg.Programs == nil {
		return true
	}
	program := string(a.Harness)
	if len(a.Command) > 0 {
		program = a.Command[0]
	}
	_, err := s.cfg.Programs(program)
	return err == nil
}

// usualAgent is the first that is on this machine: the preferred one, the configuration's default,
// then any. Without any it is the preferred one or the default, whose start says what is missing.
func (s *Server) usualAgent(preferred string) string {
	c := s.cfg.Config
	names := []string{}
	for _, name := range []string{preferred, c.DefaultAgent} {
		if name != "" {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if a, ok := c.Agent(name); ok && s.onMachine(a) {
			return name
		}
	}
	for _, a := range c.Agents {
		if s.onMachine(a) {
			return a.Name
		}
	}
	return names[0]
}
