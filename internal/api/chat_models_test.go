package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func (f *fakeWriter) Models(context.Context, string) ([]harness.Model, error) {
	return f.models, f.writeErr
}

func (f *fakeWriter) AgentModels(_ context.Context, agent string) ([]harness.Model, error) {
	f.answered = append(f.answered, agent)
	return f.models, f.writeErr
}

func (f *fakeWriter) ContextLimit(_ context.Context, _, model string, window harness.Window) (harness.ContextLimit, error) {
	f.answered = append(f.answered, model)
	return harness.ContextLimit{Limit: 367_000, Compacts: true}, f.writeErr
}

func (f *fakeWriter) ChooseModel(_ context.Context, _, model, effort string) (supervisor.ModelResult, error) {
	f.answered = append(f.answered, model+" "+effort)
	return f.chosen, f.writeErr
}

func (f *fakeWriter) AnswerModelQuestion(_ context.Context, _, model, effort string, yes bool) (supervisor.ModelResult, error) {
	f.answered = append(f.answered, fmt.Sprintf("%s %s answer %t", model, effort, yes))
	return f.chosen, f.writeErr
}

func (f *fakeWriter) RestartWithModel(_ context.Context, _, model, effort string) (supervisor.ModelResult, error) {
	f.answered = append(f.answered, "restart "+model+" "+effort)
	return f.chosen, f.writeErr
}

func TestChatModels(t *testing.T) {
	w := &fakeWriter{}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "models", ""); status != http.StatusOK || body != `{"models":[]}` {
		t.Errorf("none: %d %s", status, body)
	}
	w.models = []harness.Model{{ID: "opus", Name: "Opus 5.6", Runs: "Opus 5.6", Efforts: []string{"low"}}}
	if status, body := ask(http.MethodGet, "models", ""); status != http.StatusOK || body != `{"models":[{"id":"opus","name":"Opus 5.6","runs":"Opus 5.6","efforts":["low"]}]}` {
		t.Errorf("one: %d %s", status, body)
	}
}

func TestChatContextLimit(t *testing.T) {
	w := &fakeWriter{}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "context-limit?window=usual&model=glm-5.3%5B1m%5D", ""); status != http.StatusOK || body != `{"limit":367000,"compacts":true}` {
		t.Errorf("%d %s", status, body)
	}
	for _, model := range []string{"", "-x", "a%20b", "%22%7D", "a%0Ab"} {
		if status, _ := ask(http.MethodGet, "context-limit?model="+model, ""); status != http.StatusBadRequest {
			t.Errorf("%q: %d", model, status)
		}
	}
	if status, _ := ask(http.MethodGet, "context-limit?model=opus&window=huge", ""); status != http.StatusBadRequest {
		t.Errorf("a window that nothing has: %d", status)
	}
	if len(w.answered) != 1 {
		t.Errorf("asked %q", w.answered)
	}
}

func TestChatChooseModel(t *testing.T) {
	w := &fakeWriter{chosen: supervisor.ModelResult{Outcome: supervisor.ModelChanged}}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodPost, "model", `{"model":"opus","effort":"low"}`); status != http.StatusOK || body != `{"outcome":"changed"}` || w.answered[0] != "opus low" {
		t.Errorf("%d %s, %q", status, body, w.answered)
	}
	w.chosen.Effort = "high"
	if _, body := ask(http.MethodPost, "model", `{"model":"opus"}`); body != `{"effort":"high","outcome":"changed"}` {
		t.Errorf("the effort that it has: %s", body)
	}
	w.chosen = supervisor.ModelResult{Outcome: supervisor.ModelAsks, Question: &harness.ModelQuestion{Title: "Switch model?", Text: []string{"It costs more."}}}
	if _, body := ask(http.MethodPost, "model", `{"model":"opus"}`); body != `{"outcome":"asks","question":{"title":"Switch model?","text":["It costs more."]}}` {
		t.Errorf("what the agent asks: %s", body)
	}
	w.chosen = supervisor.ModelResult{Outcome: supervisor.ModelChanged}
	for _, answer := range []string{"yes", "no"} {
		ask(http.MethodPost, "model", `{"model":"opus","effort":"low","answer":"`+answer+`"}`)
		if want := fmt.Sprintf("opus low answer %t", answer == "yes"); w.answered[len(w.answered)-1] != want {
			t.Errorf("%s: %q", answer, w.answered)
		}
	}
	for _, body := range []string{`{"model":"opus","answer":"maybe"}`, `{"model":"opus","answer":"yes","restart":true}`} {
		if status, _ := ask(http.MethodPost, "model", body); status != http.StatusBadRequest {
			t.Errorf("%s: %d", body, status)
		}
	}
	w.chosen = supervisor.ModelResult{Outcome: supervisor.ModelRefused, Reason: store.RefusedDraft}
	if status, body := ask(http.MethodPost, "model", `{"model":"opus"}`); status != http.StatusOK || body != `{"outcome":"refused","reason":"draft"}` {
		t.Errorf("refused: %d %s", status, body)
	}
	if status, _ := ask(http.MethodPost, "model", `{"model":"team/fast-1","restart":true}`); status != http.StatusOK || w.answered[len(w.answered)-1] != "restart team/fast-1 " {
		t.Errorf("restart: %d, %q", status, w.answered)
	}
	w.writeErr = fmt.Errorf("%w: SECRET", supervisor.ErrNotRestarted)
	if status, body := ask(http.MethodPost, "model", `{"model":"team/fast-1","restart":true}`); status != http.StatusInternalServerError || !strings.Contains(body, "Resume the session") || strings.Contains(body, "SECRET") {
		t.Errorf("not restarted: %d %s", status, body)
	}
	w.writeErr = supervisor.ErrNoConversation
	if status, _ := ask(http.MethodPost, "model", `{"model":"team/fast-1","restart":true}`); status != http.StatusConflict {
		t.Errorf("no conversation: %d", status)
	}
	w.writeErr = supervisor.ErrNoModel
	if status, _ := ask(http.MethodPost, "model", `{"model":"x"}`); status != http.StatusBadRequest {
		t.Errorf("not offered: %d", status)
	}
	if status, _ := ask(http.MethodPost, "model", `oops`); status != http.StatusBadRequest {
		t.Errorf("nonsense: %d", status)
	}
}

// The New session and Resume dialogs have no session to ask about.
func TestAgentModels(t *testing.T) {
	r := newRig(t)
	r.sup.fakeWriter.models = []harness.Model{{ID: "opus", Name: "Opus 5.6", Runs: "Opus 5.6"}, {ID: "haiku", Unlisted: true}}
	name := r.server.cfg.Config.Agents[0].Name
	r.golden("GET", "/api/agents/"+name+"/models", "", 200, `{"models":[{"id":"opus","name":"Opus 5.6","runs":"Opus 5.6"}]}`)
	r.golden("GET", "/api/agents/nobody/models", "", 404, `{"error":"not found"}`)
	r.sup.fakeWriter.writeErr = errors.New("/secret/path failed")
	r.golden("GET", "/api/agents/"+name+"/models", "", 502, `{"error":"the agent did not tell its models","reason":"no_models"}`)
}

func (f *fakeWriter) Modes(context.Context, string) (supervisor.SessionModes, error) {
	return f.modes, f.writeErr
}

func (f *fakeWriter) ChooseMode(_ context.Context, _ string, mode store.PermissionMode, sure bool) (supervisor.ModeResult, error) {
	f.answered = append(f.answered, fmt.Sprintf("%s %t", mode, sure))
	return f.moded, f.writeErr
}

func TestChatModes(t *testing.T) {
	w := &fakeWriter{modes: supervisor.SessionModes{Offered: []store.PermissionMode{"ask", "auto"}, Began: "ask", Harness: "claude", Now: "auto"}, moded: supervisor.ModeResult{Outcome: supervisor.ModeUnsure, Mode: "ask"}}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "modes", ""); status != http.StatusOK || body != `{"began":"ask","harness":"claude","modes":["ask","auto"],"now":"auto"}` {
		t.Errorf("%d %s", status, body)
	}
	if status, body := ask(http.MethodPost, "mode", `{"mode":"auto"}`); status != http.StatusOK || body != `{"mode":"ask","outcome":"unsure"}` {
		t.Errorf("not confirmed: %d %s", status, body)
	}
	w.moded = supervisor.ModeResult{Outcome: supervisor.ModelRefused, Reason: store.RefusedBusy}
	if status, body := ask(http.MethodPost, "mode", `{"mode":"auto","sure":true}`); status != http.StatusOK || body != `{"outcome":"refused","reason":"busy"}` {
		t.Errorf("refused: %d %s", status, body)
	}
	if want := []string{"auto false", "auto true"}; !slices.Equal(w.answered, want) {
		t.Errorf("asked %q", w.answered)
	}
	w.writeErr = supervisor.ErrNoMode
	if status, _ := ask(http.MethodPost, "mode", `{"mode":"yolo","sure":true}`); status != http.StatusBadRequest {
		t.Errorf("not offered: %d", status)
	}
}
