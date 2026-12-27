package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/supervisor"
)

// chatMessage is a message as a page has it: its text and the names of its photos.
type chatMessage struct {
	Text   string   `json:"text"`
	Photos []string `json:"photos"`
}

// ChatQueueInput is what to do with the messages that wait for the agent.
type ChatQueueInput struct {
	// ID names the request, whose result is kept until the page has it.
	ID string `json:"id"`
	// Action is "send", at once, or "back".
	Action string `json:"action"`
	// Known are messages that the page sent. The agent may tell only the start of one.
	Known []chatMessage `json:"known"`
}

// maxKnown bounds what a page can say that it sent, and maxKnownBody what that takes: all of
// them can be long.
const (
	maxKnown     = 50
	maxKnownBody = 2 * maxKnown * maxMessageBytes
)

// readKnown reads the body of a request about messages that were sent. One with a photo that is
// no longer stored is left out.
func (s *Server) readKnown(w http.ResponseWriter, r *http.Request) (in ChatQueueInput, known []supervisor.UserMessage, ok bool) {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxKnownBody)).Decode(&in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "invalid request body: " + err.Error()})
		return in, nil, false
	}
	if !chatMessageID.MatchString(in.ID) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the request needs an id"})
		return in, nil, false
	}
	if len(in.Known) > maxKnown {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "too many messages"})
		return in, nil, false
	}
	for _, m := range in.Known {
		if message, ok := s.storedMessage(m); ok {
			known = append(known, message)
		}
	}
	return in, known, true
}

func (s *Server) storedMessage(m chatMessage) (supervisor.UserMessage, bool) {
	message := supervisor.UserMessage{Text: harness.AsCleaned(m.Text, harness.PlainText(m.Text))}
	for _, name := range m.Photos {
		path, err := s.photoPath(name)
		if err != nil {
			return message, false
		}
		message.Photos = append(message.Photos, path)
	}
	return message, textProblem(message.Text) == ""
}

// returnedBody is an answer with what the agent gave back.
func returnedBody(outcome any, reason store.MessageRefusal, returned supervisor.Returned) map[string]any {
	messages := []chatMessage{}
	for _, m := range returned.Messages {
		names := []string{}
		for _, path := range m.Photos {
			names = append(names, filepath.Base(path))
		}
		messages = append(messages, chatMessage{Text: m.Text, Photos: names})
	}
	body := map[string]any{"outcome": outcome, "returned": messages}
	if reason != "" {
		body["reason"] = reason
	}
	if returned.Left {
		body["left"] = true
	}
	return body
}

// chatStop answers POST /sessions/{id}/chat/stop.
func (s *Server) chatStop(w http.ResponseWriter, r *http.Request) {
	in, known, ok := s.readKnown(w, r)
	if !ok {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.answerOnce(w, r, in.ID, func(kept bool) (map[string]any, error) {
		result, err := s.cfg.Supervisor.StopAgent(ctx, r.PathValue("id"), known, kept)
		body := returnedBody(result.Outcome, result.Reason, result.Returned)
		if result.Line != nil {
			body["line"] = result.Line
		}
		return body, err
	})
}

// chatQueue answers POST /sessions/{id}/chat/queue.
func (s *Server) chatQueue(w http.ResponseWriter, r *http.Request) {
	in, known, ok := s.readKnown(w, r)
	if !ok {
		return
	}
	var act func(context.Context, string, []supervisor.UserMessage) (supervisor.QueueResult, error)
	switch in.Action {
	case "send":
		act = s.cfg.Supervisor.SendQueuedNow
	case "back":
		act = s.cfg.Supervisor.TakeBackQueued
	default:
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the action is send or back"})
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.answerOnce(w, r, in.ID, func(kept bool) (map[string]any, error) {
		if !kept {
			return returnedBody(supervisor.QueueRefused, store.RefusedUnkept, supervisor.Returned{}), nil
		}
		result, err := act(ctx, r.PathValue("id"), known)
		return returnedBody(result.Outcome, result.Reason, result.Returned), err
	})
}
