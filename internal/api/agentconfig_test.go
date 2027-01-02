package api

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentconf"
	"github.com/engeloded/sessionbay/internal/store"
)

type fakeAgentConfig struct {
	fail  error
	saved agentconf.Changes
	plan  string
}

func (f *fakeAgentConfig) Agents() []store.Harness { return []store.Harness{store.HarnessCodex} }
func (f *fakeAgentConfig) Read(context.Context) []agentconf.Agent {
	return []agentconf.Agent{{Harness: store.HarnessCodex, Path: "/h/config.toml"}}
}
func (f *fakeAgentConfig) Preview(context.Context, agentconf.Changes) (agentconf.Plan, error) {
	return agentconf.Plan{ID: "p1", Files: []agentconf.FilePlan{}}, f.fail
}
func (f *fakeAgentConfig) Save(_ context.Context, c agentconf.Changes, plan string) error {
	if f.fail == nil {
		f.saved, f.plan = c, plan
	}
	return f.fail
}

func TestAgentConfig(t *testing.T) {
	r := newRig(t)
	if status, raw := r.call("GET", "/api/agent-config", ""); status != 200 || !strings.Contains(raw, `"agents":[]`) {
		t.Error(status, raw)
	}
	fake := &fakeAgentConfig{}
	r.server.cfg.AgentConfig = fake
	_, raw := r.call("GET", "/api/agent-config", "")
	if !strings.Contains(raw, "/h/config.toml") || !strings.Contains(raw, "agents.enabled") || strings.Contains(raw, "modelSettings") {
		t.Error("the settings of the agents on this machine only:", raw)
	}
	const changes = `"changes":{"codex":{"set":{"subagents":false}}}`
	if status, raw := r.call("POST", "/api/agent-config/preview", "{"+changes+"}"); status != 200 || !strings.Contains(raw, `"id":"p1"`) || fake.saved != nil {
		t.Error(status, raw)
	}
	for _, body := range []string{`{}`, `{"plan":"p1"}`, "{" + changes + "}"} {
		if status, raw := r.call("PUT", "/api/agent-config", body); status != 400 || fake.saved != nil {
			t.Error(body, status, raw)
		}
	}
	save := "{" + changes + `,"plan":"p1"}`
	for _, c := range []struct {
		fail   error
		status int
		reason string
	}{{&agentconf.Invalid{Why: "no"}, 422, "invalid_agent_config"}, {agentconf.ErrChanged, 409, "agent_config_changed"}, {errors.New("x"), 409, "agent_config_failed"}} {
		fake.fail = c.fail
		if status, raw := r.call("PUT", "/api/agent-config", save); status != c.status || !strings.Contains(raw, c.reason) {
			t.Error(status, raw)
		}
	}
	fake.fail = nil
	other := func(q *http.Request) { q.Header.Set("Origin", "https://evil.example") }
	if status, _ := r.call("PUT", "/api/agent-config", save, other); status != 403 || fake.saved != nil {
		t.Error("another page's request:", status)
	}
	want := agentconf.Changes{store.HarnessCodex: {Set: map[string]any{"subagents": false}}}
	if status, raw := r.call("PUT", "/api/agent-config", save); status != 200 || fake.plan != "p1" || !reflect.DeepEqual(fake.saved, want) {
		t.Error(status, raw, fake.saved)
	}
}

func TestOnlyAgentsOfThisMachineAreOffered(t *testing.T) {
	r := newRig(t)
	found := map[string]bool{"codex": true}
	r.server.cfg.Programs = func(name string) (string, error) {
		if found[name] {
			return "/bin/" + name, nil
		}
		return "", errors.New("no")
	}
	r.golden("GET", "/api/agents", "", 200, `{"default":"other","permission_mode":"ask","items":[{"name":"other","harness":"codex","models":[]}],"default_missing":"main","unavailable":[{"name":"main","harness":"claude","reason":"wrapper was not found in the PATH of your login shell; use its full path (an alias or a shell function cannot be run)"}]}`)
	if _, raw := r.call("GET", "/api/config", ""); !strings.Contains(raw, `"choices":["codex"]`) {
		t.Error(raw)
	}
	// An action of an agent that is missing opens with one that is there.
	found = map[string]bool{"wrapper": true}
	if _, raw := r.call("POST", "/api/actions/chat/prompt", `{"ticket_project":"AB","ticket_key":"AB-1"}`); !strings.Contains(raw, `"agent":"main"`) || !strings.Contains(raw, "read AB-1") {
		t.Error(raw)
	}
	found = nil
	r.golden("GET", "/api/agents", "", 200, `{"default":"main","permission_mode":"ask","items":[],"default_missing":"main","unavailable":[{"name":"main","harness":"claude","reason":"wrapper was not found in the PATH of your login shell; use its full path (an alias or a shell function cannot be run)"},{"name":"other","harness":"codex","reason":"codex was not found in the PATH of your login shell; use its full path (an alias or a shell function cannot be run)"}]}`)
}
