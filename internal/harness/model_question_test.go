package harness

import (
	"reflect"
	"strings"
	"testing"
)

// As Claude Code 2.1.358 draws its question, on a wide and on a narrow screen.
func TestClaudeAsked(t *testing.T) {
	const slower = "Your next response will be slower and use more tokens"
	const cached = "This conversation is cached for the current model. Switching to Fable 5.2 means the full history gets re-read."
	for name, screen := range map[string]string{
		"wide": `▔▔▔▔▔▔▔▔
  Switch model?
  Your next response will be slower and use more tokens

  This conversation is cached for the current model. Switching to Fable 5.2
  means the full history gets re-read.

  ❯ 1. Yes, switch to Fable 5.2
    2. No, go back

  enter to confirm · esc to cancel`,
		"narrow": `▔▔▔▔▔▔▔▔
  Switch model?
  Your next response will be slower
  and use more tokens

  This conversation is cached for the
  current model. Switching to Fable
  5.2 means the full history gets
  re-read.

  ❯ 1. Yes, switch to Fable 5.2
    2. No, go back

  enter to confirm · esc to cancel`,
	} {
		rows := strings.Split(screen, "\n")
		want := &ModelQuestion{Title: "Switch model?", Text: []string{slower, cached}}
		if got := claudeAsked(rows); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Someone moved the cursor in Terminal: it is the same question, and yes is a key further.
	moved := strings.Split("  Switch model?\n\n    1. Yes, switch to Opus\n  ❯ 2. No, go back\n\n  enter to confirm · esc to cancel", "\n")
	if key, _ := claudeModelKey(moved, ModelChoice{}); claudeAsked(moved) == nil || key != "Up" {
		t.Errorf("cursor at no: %+v, key %q", claudeAsked(moved), key)
	}
	for name, screen := range map[string]string{
		"the menu":          "  Select model\n\n  ❯ 1. Opus\n\n  s to use this session only · enter to save",
		"no way to say yes": "  Switch model?\n  It costs more\n\n  ❯ 1. Something else\n\n  enter to confirm",
		"no key named":      "  Switch model?\n\n  ❯ 1. Yes, switch to Opus\n    2. No, go back",
		"no question":       "❯ \n  Switch model? is what it asked before",
	} {
		if got := claudeAsked(strings.Split(screen, "\n")); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
