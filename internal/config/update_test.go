package config

import "testing"

// Codex's update check is off unless the file turns it on.
func TestCodexUpdateChoice(t *testing.T) {
	for text, want := range map[string]bool{"": false, "updates: {check: false}\n": false, "updates: {codex: true}\n": true, "updates: {codex: false}\n": false} {
		c, err := Parse([]byte(text), "config.yaml", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		spec, err := c.Resolve(t.Context(), "codex")
		if err != nil || spec.UpdateCheck != want || c.Settings().Updates.Codex != want {
			t.Errorf("%q: %v, %v", text, spec.UpdateCheck, err)
		}
	}
}
