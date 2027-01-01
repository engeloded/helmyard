package supervisor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	claudeOffers = `{"type":"control_response","response":{"response":{"models":[` +
		`{"value":"default","resolvedModel":"claude-opus-5-6","displayName":"Default"},` +
		`{"value":"opus","resolvedModel":"claude-opus-5-6[1m]","displayName":"Opus"},` +
		`{"value":"sonnet","resolvedModel":"claude-sonnet-5-6","displayName":"Sonnet","supportedEffortLevels":["low","high"]}]}}}`
	gatewayLists = `{"data":[{"id":"claude-sonnet-5-6"},{"id":"other/claude-sonnet-5-6"},{"id":"team/fast-1","display_name":"Fast One"},{"id":"twin-a","display_name":"Twin"},{"id":"twin-b","display_name":"Twin"}]}`
)

type fakeGateway struct {
	*httptest.Server
	asked  []string
	status int
}

func newGateway(t *testing.T) *fakeGateway {
	g := &fakeGateway{status: http.StatusOK}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.asked = append(g.asked, fmt.Sprintf("%s %s [%s] [%s] [%s]", r.Method, r.URL, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"), r.Header.Get("X-Team")))
		w.WriteHeader(g.status)
		_, _ = w.Write([]byte(gatewayLists))
	}))
	t.Cleanup(g.Close)
	return g
}

// ownClaude is a rig whose Claude has these settings of its own, and this environment.
func ownClaude(t *testing.T, settings string, spec AgentSpec) *rig {
	r, _ := asked(t, "read -r question; echo \"[$"+harness.ClaudeDiscovery+"]\" >> \"${0%/*}/log\"; echo '"+claudeOffers+"'; cat > /dev/null\n")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	was := r.agents["plain-claude"]
	was.Env = map[string]string{"CLAUDE_CONFIG_DIR": dir}
	for name, value := range spec.Env {
		was.Env[name] = value
	}
	was.Secrets, was.Unset, was.OtherProvider = spec.Secrets, spec.Unset, spec.OtherProvider
	r.agents["plain-claude"] = was
	return r
}

func idsOf(models []harness.Model) (ids []string) {
	for _, m := range models {
		if !m.Unlisted {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

var servedIDs = []string{"default", "sonnet", "other/claude-sonnet-5-6", "team/fast-1", "twin-a", "twin-b"}

func TestModelsOfAClaudeWithAGateway(t *testing.T) {
	g := newGateway(t)
	for name, c := range map[string]struct {
		settings string
		spec     AgentSpec
		want     string
	}{
		"in the configuration": {`{}`, AgentSpec{Env: map[string]string{"ANTHROPIC_BASE_URL": g.URL + "/"}, Secrets: map[string]string{"ANTHROPIC_AUTH_TOKEN": "tok"}, Unset: []string{"ANTHROPIC_API_KEY"}, OtherProvider: true},
			"GET /v1/models?limit=1000 [Bearer tok] [] []"},
		"in its own settings, which count more": {`{"env":{"ANTHROPIC_BASE_URL":"` + g.URL + `/own","ANTHROPIC_API_KEY":"key","ANTHROPIC_AUTH_TOKEN":"","ANTHROPIC_CUSTOM_HEADERS":"X-Team: blue"}}`,
			AgentSpec{Env: map[string]string{"ANTHROPIC_BASE_URL": "http://127.0.0.1:1"}}, "GET /own/v1/models?limit=1000 [] [key] [blue]"},
		"with a command for the key": {`{"env":{"ANTHROPIC_BASE_URL":"` + g.URL + `","ANTHROPIC_API_KEY":"","ANTHROPIC_AUTH_TOKEN":"","ANTHROPIC_CUSTOM_HEADERS":""},"apiKeyHelper":"echo printed"}`,
			AgentSpec{}, "GET /v1/models?limit=1000 [Bearer printed] [printed] []"},
	} {
		g.asked = nil
		r := ownClaude(t, c.settings, c.spec)
		var got []harness.Model
		for range 2 { // the second is kept
			var err error
			if got, err = r.AgentModels(ctx, "plain-claude"); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if !slices.Equal(idsOf(got), servedIDs) || !slices.Equal(g.asked, []string{c.want}) {
			t.Fatalf("%s: %+v; asked %q", name, got, g.asked)
		}
		if at := slices.IndexFunc(got, func(m harness.Model) bool { return m.ID == "opus" }); at < 0 || got[at].Resolved == "" {
			t.Errorf("%s: nobody can tell what opus stands for: %+v", name, got)
		}
		got = slices.DeleteFunc(slices.Clone(got), func(m harness.Model) bool { return m.Unlisted })
		if got[2].Name != "other/claude-sonnet-5-6" || !slices.Equal(got[2].Efforts, []string{"low", "high"}) || got[3].Name != "Fast One" || got[4].Name != "twin-a" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// What a profile exports reaches the sessions, but not a daemon that systemd started.
func TestGatewayThatTheLoginShellExports(t *testing.T) {
	g := newGateway(t)
	r := ownClaude(t, `{}`, AgentSpec{Unset: []string{"ANTHROPIC_API_KEY"}})
	home := t.TempDir()
	profile := "export ANTHROPIC_BASE_URL=" + g.URL + " ANTHROPIC_AUTH_TOKEN=mine ANTHROPIC_API_KEY=not-for-it ANTHROPIC_CUSTOM_HEADERS=\n"
	for _, name := range []string{".bash_profile", ".zprofile"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(profile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	got, err := r.AgentModels(ctx, "plain-claude")
	if err != nil || !slices.Equal(idsOf(got), servedIDs) || !slices.Equal(g.asked, []string{"GET /v1/models?limit=1000 [Bearer mine] [] []"}) {
		t.Errorf("%+v, %v; asked %q", got, err, g.asked)
	}
}

func TestGatewayThatDoesNotListItsModels(t *testing.T) {
	g := newGateway(t)
	g.status = http.StatusNotFound
	r := ownClaude(t, `{"env":{"ANTHROPIC_BASE_URL":"`+g.URL+`","ANTHROPIC_AUTH_TOKEN":"SECRET"}}`, AgentSpec{})
	if got, err := r.AgentModels(ctx, "plain-claude"); err != nil || !slices.Equal(idsOf(got), []string{"default", "opus", "sonnet"}) {
		t.Errorf("a proxy of the maker's: %+v, %v", got, err)
	}
	// The program's own list is not that of another provider.
	r = ownClaude(t, `{}`, AgentSpec{Env: map[string]string{"ANTHROPIC_BASE_URL": g.URL}, Secrets: map[string]string{"ANTHROPIC_AUTH_TOKEN": "SECRET"}, OtherProvider: true})
	if got, err := r.AgentModels(ctx, "plain-claude"); err == nil || got != nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("another provider: %+v, %v", got, err)
	}
}

// A new endpoint or key counts at once, not when the kept list is old.
func TestModelsAreAskedAgainForAnotherEndpoint(t *testing.T) {
	first, second := newGateway(t), newGateway(t)
	settings := func(base, key string) string {
		return `{"env":{"ANTHROPIC_BASE_URL":"` + base + `","ANTHROPIC_AUTH_TOKEN":"` + key + `"}}`
	}
	r := ownClaude(t, settings(first.URL, "one"), AgentSpec{})
	file := filepath.Join(r.agents["plain-claude"].Env["CLAUDE_CONFIG_DIR"], "settings.json")
	for _, text := range []string{settings(first.URL, "one"), settings(first.URL, "two"), settings(second.URL, "two")} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := r.AgentModels(ctx, "plain-claude"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(first.asked) != 2 || len(second.asked) != 1 {
		t.Errorf("asked %q and %q", first.asked, second.asked)
	}
}

// Only a wrapper's Claude knows where the wrapper leads, so it is told to look itself.
func TestAWrappersClaudeLooksForAGatewayItself(t *testing.T) {
	r := ownClaude(t, `{"env":{"ANTHROPIC_BASE_URL":""}}`, AgentSpec{})
	if _, err := r.AgentModels(ctx, "plain-claude"); err != nil {
		t.Fatal(err)
	}
	if log, _ := os.ReadFile(filepath.Join(r.dir, "bin", "log")); string(log) != "[1]\n" {
		t.Errorf("asked %q", log)
	}
}

func TestModelsOfACodexWithAGateway(t *testing.T) {
	g := newGateway(t)
	r := newRig(t)
	provider := `{"base_url":"` + g.URL + `/v1","env_key":"TEAM_KEY","env_http_headers":{"X-Team":"TEAM"},"query_params":{"v":"2"},"auth":null}`
	script := `while read -r line; do case "$line" in
*config/read*) echo '{"id":2,"result":{"config":{"model_provider":"team","model_providers":{"team":` + provider + `}}}}';;
*model/list*) echo '{"id":2,"result":{"data":[{"model":"gpt-big","displayName":"GPT-Big"},{"model":"twin-a","displayName":"Known twin","supportedReasoningEfforts":[{"reasoningEffort":"low"}]}]}}';;
esac; done`
	program := filepath.Join(r.dir, "bin", "asked")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.agents["team"] = AgentSpec{Name: "team", Harness: store.HarnessCodex, Command: []string{program}, Env: map[string]string{"TEAM": "blue"}, Secrets: map[string]string{"TEAM_KEY": "tok"}}
	got, err := r.AgentModels(ctx, "team")
	want := []string{"twin-a", "claude-sonnet-5-6", "other/claude-sonnet-5-6", "team/fast-1", "twin-b"}
	if err != nil || !slices.Equal(idsOf(got), want) || !slices.Equal(got[1].Efforts, []string{"low"}) {
		t.Errorf("%+v, %v", got, err)
	}
	if !slices.Equal(g.asked, []string{"GET /v1/models?v=2 [Bearer tok] [] [blue]"}) {
		t.Errorf("asked %q", g.asked)
	}
}
