package harness

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodexLastModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	const (
		meta = `{"type":"session_meta","payload":{"id":"c","model":"not this"}}` + "\n"
		turn = `{"type":"turn_context","payload":{"model":"first","effort":"high"}}` + "\n"
		said = `{"type":"event_msg","payload":{"type":"agent_message","message":"\"turn_context\"","model":"nor this"}}` + "\n"
		set  = `{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"second"}}}` + "\n"
	)
	for text, want := range map[string]string{
		meta: "", meta + turn + said: "first", meta + turn + set + said: "second", turn + `{"type":"turn_context","payl`: "first",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := CodexLastModel(path); err != nil || got != want {
			t.Errorf("%q: %q, %v, want %q", text, got, err, want)
		}
	}
	if _, err := CodexLastModel(path + "-gone"); err == nil {
		t.Error("a file that is not there")
	}
}
