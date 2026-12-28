package chat

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	runtime "github.com/engeloded/helmyard/internal/harness"
)

func TestWhatChatDoesNotKnowIsSaidToBeThere(t *testing.T) {
	const unknown = `{"id":"","kind":"unknown"}`
	checkLines(t, runtime.TranscriptFormatClaude, []lineCase{
		{"a block of the agent", `{"type":"assistant","message":{"stop_reason":"tool_use","content":[{"type":"hologram"}]}}`, unknown, TurnRunning},
		{"its thoughts", `{"type":"assistant","message":{"stop_reason":"tool_use","content":[{"type":"thinking"},{"type":"redacted_thinking"}]}}`, "", TurnRunning},
		{"a block of the user", `{"type":"user","message":{"content":[{"type":"hologram"}]}}`, unknown, ""},
		{"beside words", `{"type":"user","message":{"content":[{"type":"text","text":"Fix"},{"type":"hologram"}]}}`, `{"id":"","kind":"user","text":"Fix"}` + unknown, TurnRunning},
		{"a line of a new kind", `{"type":"hologram","message":{"content":"x"}}`, "", ""},
	})
	item := func(item string) string {
		return `{"type":"event_msg","payload":{"type":"item_completed","item":` + item + `}}`
	}
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"an item", item(`{"type":"Hologram"}`), unknown, TurnRunning},
		{"an extension", item(`{"type":"Extension","kind":"hologram.show"}`), unknown, TurnRunning},
		{"reasoning", item(`{"type":"Reasoning"}`), "", TurnRunning},
		{"sleeping", item(`{"type":"Extension","kind":"clock.sleep"}`), "", TurnRunning},
		{"a review", item(`{"type":"EnteredReviewMode"}`), "", TurnRunning},
	})
}

func TestANewKindOfLineIsNotedOnceWithoutItsWords(t *testing.T) {
	var noted bytes.Buffer
	log.SetOutput(&noted)
	defer log.SetOutput(os.Stderr)
	for range 3 {
		parseClaude([]byte(`{"type":"new-kind","message":{"content":"the words"}}`))
		parseClaude([]byte(`{"type":"mode"}`))
		parseCodex([]byte(`{"type":"new_codex_kind","payload":{"text":"the words"}}`))
		parseClaude([]byte(`{"type":"not a name: the words"}`))
	}
	got := noted.String()
	if strings.Count(got, "new-kind") != 1 || strings.Count(got, "new_codex_kind") != 1 || strings.Contains(got, "the words") || strings.Contains(got, `mode`) {
		t.Error(got)
	}
}
