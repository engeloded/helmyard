package api

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAgentsThatCannotBeUsedAreSaid(t *testing.T) {
	r := newRigWith(t, func(c string) string { return "default_agent: main\n" + c })
	found := map[string]bool{"codex": true, "found-wrapper": true}
	r.server.cfg.Programs = func(name string) (string, error) {
		if found[name] {
			return "/bin/" + name, nil
		}
		return "", errors.New("no")
	}
	// "main" runs "wrapper", which is an alias and no program; it is the default.
	_, raw := r.call("GET", "/api/agents", "")
	for _, want := range []string{`"default":"other"`, `"default_missing":"main"`, `"name":"main","harness":"claude","reason":"wrapper was not found in the PATH of your login shell; use its full path`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	// Nobody who names no agent gets another one instead of the default.
	if status, raw := r.call("POST", "/api/sessions", `{"by_user":true,"cwd":"`+r.dir+`"}`); status != 400 || !strings.Contains(raw, "default agent main") {
		t.Error(status, raw)
	}

	text, err := os.ReadFile(r.server.cfg.ConfigPath)
	r.check(err)
	added := strings.Replace(string(text), "agents:\n", "agents:\n  fresh: {harness: claude, command: [found-wrapper]}\n  lost: {harness: codex, command: [/no/such]}\n", 1)
	writeFile(t, r.server.cfg.ConfigPath, added)
	_, raw = r.call("GET", "/api/agents", "")
	for _, want := range []string{`"name":"fresh","harness":"claude","reason":"restart SessionBay to use it"`, `"name":"lost","harness":"codex","reason":"/no/such was not found or cannot be run`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	_, raw = r.call("GET", "/api/diagnostics", "")
	for _, want := range []string{`"default_missing":"main"`, `"name":"fresh","harness":"claude","pending":true`, `"program_error":"wrapper was not found`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
}

func TestACommandWrittenAsOneNameIsSaidToBeOne(t *testing.T) {
	got := notFound("wrapper --harness claude")
	if !strings.Contains(got, "one program name") || !strings.Contains(got, "command: [wrapper, --harness, claude]") {
		t.Error(got)
	}
}

func TestBuiltInAgentsThatAreNotInstalledStayHidden(t *testing.T) {
	r := newRigWith(t, func(string) string { return "agents:\n  claude: {harness: claude}\n  codex: {harness: codex}\n" })
	r.server.cfg.Programs = func(name string) (string, error) {
		if name == "codex" {
			return "/bin/codex", nil
		}
		return "", errors.New("no")
	}
	_, raw := r.call("GET", "/api/agents", "")
	if strings.Contains(raw, "unavailable") || strings.Contains(raw, "default_missing") {
		t.Error(raw)
	}
}
