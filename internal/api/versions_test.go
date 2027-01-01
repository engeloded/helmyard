package api

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAgentVersionsNameWhatIsNewerThanTested(t *testing.T) {
	r := newRigWith(t, func(string) string {
		return "agents:\n  claude: {harness: claude}\n  work: {harness: claude, command: [wrapper]}\n  codex: {harness: codex, command: [/opt/codex]}\n  none: {harness: codex, command: [gone]}\n"
	})
	r.server.cfg.Programs = func(name string) (string, error) {
		if name == "gone" {
			return "", errors.New("no")
		}
		if strings.HasPrefix(name, "/") {
			return name, nil
		}
		return "/bin/" + name, nil
	}
	r.server.cfg.Version = "dev"
	r.server.cfg.AgentVersion = func(_ context.Context, program string) string {
		return map[string]string{"/bin/claude": "999.0.0", "/opt/codex": "0.1.0"}[program]
	}
	_, raw := r.call("GET", "/api/agents/versions", "")
	for _, want := range []string{
		// A wrapper starts the claude of this machine.
		`{"harness":"claude","program":"/bin/claude","version":"999.0.0","tested":"`, `"newer":true,"agents":["claude","work"]}`,
		`{"harness":"codex","program":"/opt/codex","version":"0.1.0","tested":"`, `"agents":["codex"]}`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, "none") {
		t.Error(raw)
	}
	if _, raw = r.call("GET", "/api/diagnostics", ""); !strings.Contains(raw, `"versions":[{"harness":"claude"`) {
		t.Error(raw)
	}
}
