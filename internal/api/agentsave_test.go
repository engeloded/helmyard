package api

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAnAgentThatCannotRunIsNotSaved(t *testing.T) {
	r := newRig(t)
	found := map[string]bool{}
	r.server.cfg.Programs = func(name string) (string, error) {
		if found[name] {
			return "/bin/" + name, nil
		}
		return "", errors.New("no")
	}
	file, _ := r.json("GET", "/api/config", nil, 200)
	before, err := os.ReadFile(r.server.cfg.ConfigPath)
	r.check(err)
	// "main" is broken already, and another change is saved all the same.
	other := strings.Replace(file.Text, "projects:\n", "group_by: [ticket]\nprojects:\n", 1)
	added := strings.Replace(other, "agents:\n", "agents:\n  new: {harness: claude, command: fresh-wrapper --x}\n", 1)
	changed := strings.Replace(other, "models: [big, small]", "models: [big]", 1)
	for text, path := range map[string]string{added: "agents.new.command", changed: "agents.main.command"} {
		check, raw := r.json("POST", "/api/config/validate", map[string]any{"text": text}, 200)
		if check.Valid || len(check.Problems) != 1 || check.Problems[0].Path != path || !strings.Contains(raw, "was not found") {
			t.Error(raw)
		}
		r.json("PUT", "/api/config", map[string]any{"text": text, "revision": file.Revision}, 422)
		if now, err := os.ReadFile(r.server.cfg.ConfigPath); err != nil || string(now) != string(before) {
			t.Error("something was written", err)
		}
		// Written by hand, it is not applied either.
		writeFile(t, r.server.cfg.ConfigPath, text)
		r.json("POST", "/api/config/apply", nil, 409)
		writeFile(t, r.server.cfg.ConfigPath, string(before))
	}
	// A plain agent that is not installed is no mistake.
	plain := strings.Replace(other, "agents:\n", "agents:\n  claude: {harness: claude}\n", 1)
	if check, raw := r.json("POST", "/api/config/validate", map[string]any{"text": plain}, 200); !check.Valid {
		t.Error(raw)
	}
	r.json("PUT", "/api/config", map[string]any{"text": other, "revision": file.Revision}, 200)
	// The program is looked up each time: once it is there, the same text is taken.
	found["fresh-wrapper"] = true
	if check, raw := r.json("POST", "/api/config/validate", map[string]any{"text": added}, 200); !check.Valid {
		t.Error(raw)
	}
	if r.service.restarted != 0 {
		t.Error("restarted")
	}
}
