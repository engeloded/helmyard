package api

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func (s *Server) restartSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RunID string `json:"run_id"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.RunID) == "" || len(in.RunID) > 128 {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "A session run is required to restart."})
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	row, err := s.cfg.Supervisor.Restart(ctx, r.PathValue("id"), in.RunID)
	var refused supervisor.RestartRefused
	switch {
	case err == nil:
		s.answerSession(w, r, http.StatusOK, row, nil)
	case errors.Is(err, supervisor.ErrNotRestarted):
		log.Printf("api: restart: %v", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "The agent ended and could not start again. Resume the session to continue the conversation.", Reason: "not_restarted"})
	case errors.As(err, &refused):
		writeJSON(w, http.StatusConflict, apiError{Error: restartRefusal(refused.Reason), Reason: string(refused.Reason)})
	case errors.Is(err, store.ErrRunChanged), errors.Is(err, store.ErrStateChanged):
		writeJSON(w, http.StatusConflict, apiError{Error: "The session has changed. Open its actions again to restart the current run.", Reason: "state_changed"})
	case errors.Is(err, supervisor.ErrNoConversation):
		writeJSON(w, http.StatusConflict, apiError{Error: "The agent needs a conversation before it can restart. Send a message first.", Reason: "no_conversation"})
	case errors.Is(err, supervisor.ErrRestartByHand):
		writeJSON(w, http.StatusConflict, apiError{Error: "This agent was started in the terminal. End it there before resuming the session.", Reason: "manual_agent"})
	default:
		writeError(w, r, err)
	}
}

func restartRefusal(reason store.MessageRefusal) string {
	switch reason {
	case store.RefusedDead:
		return "This session has no running agent to restart."
	case store.RefusedQuestion:
		return "Answer the agent's question before restarting."
	case store.RefusedDraft:
		return "Clear or send the draft in the agent before restarting."
	case store.RefusedQueue:
		return "Wait for the agent's queued messages to finish before restarting."
	case store.RefusedBusy:
		return "Wait for the agent to finish its work before restarting."
	default:
		return "SessionBay could not confirm that the agent was ready to restart. Check its terminal and try again."
	}
}
