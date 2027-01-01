package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func TestEffortIsOneThatTheModelHas(t *testing.T) {
	r := newRig(t)
	r.add("s", func(s *store.Session) { s.Agent, s.Model = "main", "small" })
	r.add("sh", func(s *store.Session) { s.Agent, s.Harness, s.PermissionMode = "shell", store.HarnessShell, "" })
	r.sup.fakeWriter.models = []harness.Model{
		{ID: "default", Resolved: "big-1", Efforts: []string{"low", "max"}}, {ID: "big", Efforts: []string{"low", "max"}},
		{ID: "small", Efforts: []string{"low", "high"}}, {ID: "served"},
	}
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/api/sessions", `{"cwd":"/x","effort":"max"}`, 201},
		{"/api/sessions", `{"cwd":"/x","effort":"high"}`, 400}, // the first model of the configuration is big
		{"/api/sessions", `{"cwd":"/x","model":"small","effort":"high"}`, 201},
		{"/api/sessions", `{"cwd":"/x","agent":"other","effort":"high"}`, 400}, // the agent's own model
		{"/api/sessions", `{"cwd":"/x","agent":"other","model":"typed","effort":"high"}`, 201},
		{"/api/sessions", `{"cwd":"/x","agent":"other","model":"served","effort":"high"}`, 201},
		{"/api/sessions", `{"cwd":"/x","agent":"other","model":"typed","effort":"bogus"}`, 400},
		{"/api/sessions", `{"cwd":"/x","shell":true,"effort":"low"}`, 400},
		{"/api/conversations/x/resume", `{"effort":"high"}`, 200}, // the conversation's model
		{"/api/conversations/x/resume", `{"model":"big","effort":"high"}`, 400},
		{"/api/sessions/s/resume", `{"effort":"high"}`, 200},
		{"/api/sessions/s/resume", `{"effort":"max"}`, 400},
		{"/api/sessions/s/resume", `{"model":"big","effort":"max"}`, 200},
		{"/api/sessions/s/resume", `{"model":"huge"}`, 400},
		{"/api/sessions/nobody/resume", `{"effort":"low"}`, 404},
	} {
		if status, raw := r.call("POST", c.path, c.body); status != c.want {
			t.Errorf("%s %s: %d %s", c.path, c.body, status, raw)
		} else if status == 400 && strings.Contains(c.body, "bogus") && !strings.Contains(raw, "low, max, high") {
			t.Errorf("the refusal does not say what there is: %s", raw)
		}
	}
	if got := r.sup.launches; got[0].Effort != "max" || got[0].Model != "big" || got[len(got)-1].Effort != "high" {
		t.Errorf("%+v", got)
	}
	if got := r.sup.choices; len(got) != 2 || got[0] != (supervisor.Choice{Effort: "high"}) || got[1] != (supervisor.Choice{Model: "big", Effort: "max"}) {
		t.Errorf("%+v", got)
	}
	// Then the agent itself has to judge.
	r.sup.fakeWriter.writeErr = errors.New("no answer")
	if status, raw := r.call("POST", "/api/sessions", `{"cwd":"/x","effort":"new"}`); status != 201 {
		t.Errorf("%d %s", status, raw)
	}
}
