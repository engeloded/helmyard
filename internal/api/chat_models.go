package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// modelIDPattern is what providers call their models, also with an ending such as "[1m]".
var modelIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}(?:\[[A-Za-z0-9]{1,16}\])?$`)

// chatModels answers GET /sessions/{id}/chat/models with those that the agent offers.
func (s *Server) chatModels(w http.ResponseWriter, r *http.Request) {
	models, err := s.cfg.Supervisor.Models(r.Context(), r.PathValue("id"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"models": append([]harness.Model{}, models...)})
}

// agentModels answers GET /agents/{name}/models with those that the agent offers to a new session,
// in the same form as chatModels.
func (s *Server) agentModels(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if agent, ok := s.cfg.Config.Agent(name); !ok || !s.onMachine(agent) {
		writeError(w, r, store.ErrNotFound)
		return
	}
	models, err := s.cfg.Supervisor.AgentModels(r.Context(), name)
	if err != nil {
		log.Printf("agent %s: its models were not read: %v", name, err)
		writeJSON(w, http.StatusBadGateway, apiError{Error: "the agent did not tell its models", Reason: "no_models"})
		return
	}
	offered := []harness.Model{}
	for _, m := range models {
		if !m.Unlisted {
			offered = append(offered, m)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"models": offered})
}

// chatContextLimit answers GET /sessions/{id}/chat/context-limit?model=&window=. The window
// is that of the session's setup, when it is known. The limit is 0 when
// nobody knows it.
func (s *Server) chatContextLimit(w http.ResponseWriter, r *http.Request) {
	model := r.URL.Query().Get("model")
	if !modelIDPattern.MatchString(model) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "there is no such model"})
		return
	}
	window := harness.Window(r.URL.Query().Get("window"))
	if !slices.Contains([]harness.Window{"", harness.WindowUsual, harness.WindowLarger}, window) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "there is no such window"})
		return
	}
	limit, err := s.cfg.Supervisor.ContextLimit(r.Context(), r.PathValue("id"), model, window)
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, limit)
}

// ChatModelInput is the model that a person chose, by the name in the list, and maybe its effort.
type ChatModelInput struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// Restart says that the user confirmed to have the agent started again, for a model with "restart".
	Restart bool `json:"restart"`
	// Answer is what the user answered, "yes" or "no", to what the agent asks about this choice.
	Answer string `json:"answer"`
}

// chatModel answers POST /sessions/{id}/chat/model.
func (s *Server) chatModel(w http.ResponseWriter, r *http.Request) {
	var in ChatModelInput
	if !readBody(w, r, &in) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	choose := s.cfg.Supervisor.ChooseModel
	switch {
	case in.Answer != "" && (in.Restart || in.Answer != "yes" && in.Answer != "no"):
		writeJSON(w, http.StatusBadRequest, apiError{Error: "there is no such answer"})
		return
	case in.Answer != "":
		choose = func(ctx context.Context, id, model, effort string) (supervisor.ModelResult, error) {
			return s.cfg.Supervisor.AnswerModelQuestion(ctx, id, model, effort, in.Answer == "yes")
		}
	case in.Restart:
		choose = s.cfg.Supervisor.RestartWithModel
	}
	result, err := choose(ctx, r.PathValue("id"), in.Model, in.Effort)
	if errors.Is(err, supervisor.ErrNoModel) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "The agent no longer offers this. Nothing was changed."})
		return
	}
	if errors.Is(err, supervisor.ErrNoConversation) {
		writeJSON(w, http.StatusConflict, apiError{Error: "The conversation has not started yet, so the agent cannot go on with it. Send a message first."})
		return
	}
	if errors.Is(err, supervisor.ErrNotRestarted) {
		log.Printf("chat: %v", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "The agent was ended and did not start again. Resume the session: the conversation is kept."})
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
	if result.Effort != "" {
		body["effort"] = result.Effort
	}
	if result.Question != nil {
		body["question"] = result.Question
	}
	writeJSON(w, http.StatusOK, body)
}
