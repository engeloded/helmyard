package harness

import (
	"path/filepath"
	"testing"
)

func TestCodexLastFolder(t *testing.T) {
	path, text := filepath.Join(t.TempDir(), "rollout.jsonl"), ""
	for _, step := range []struct{ line, want string }{
		{"", ""},
		{`{"type":"session_meta","payload":{"cwd":"/first"}}`, "/first"},
		{`{"type":"turn_context","payload":{"cwd":"/turn"}}`, "/turn"},
		{`{"type":"response_item","payload":{"cwd":"/said","type":"message"}}`, "/turn"},
		{`{"type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"cwd":"/set"}}}`, "/set"},
		{`{"type":"turn_context","payload":{"cwd":"/unfini`, "/set"},
	} {
		text += step.line + "\n"
		putFile(t, path, text)
		if got, err := CodexLastFolder(path); err != nil || got != step.want {
			t.Fatalf("after %s: %q, %v; want %q", step.line, got, err, step.want)
		}
	}
	if _, err := CodexLastFolder(path + "-gone"); err == nil {
		t.Fatal("no error for a file that is not there")
	}
}
