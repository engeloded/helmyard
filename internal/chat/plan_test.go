package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestProposedByCodex(t *testing.T) {
	event := func(body string) string { return `{"type":"event_msg","payload":{` + body + `}}` + "\n" }
	started := event(`"type":"task_started"`)
	complete := event(`"type":"task_complete","last_agent_message":null`)
	asked := event(`"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"Plan it"}]}`)
	said := event(`"type":"item_completed","item":{"type":"AgentMessage","content":[{"type":"Text","text":"Here it is"}]}`)
	long := strings.Repeat("word ", maxMessage)
	plan := func(text string) string {
		return event(`"type":"item_completed","item":{"type":"Plan","id":"p","text":"` + text + `"}`)
	}
	settings := event(`"type":"thread_settings_applied"`)
	for name, tc := range map[string]struct{ lines, want string }{
		"at the end":            {started + asked + said + plan("One") + complete, "One"},
		"with bookkeeping":      {started + asked + plan("One") + complete + settings, "One"},
		"longer than a page":    {started + asked + plan(long) + complete, strings.TrimSpace(long)},
		"the newer of two":      {started + asked + plan("One") + complete + started + asked + plan("Two") + complete, "Two"},
		"the turn still runs":   {started + asked + plan("One"), ""},
		"the next turn started": {started + asked + plan("One") + complete + started, ""},
		"changes were asked":    {started + asked + plan("One") + complete + started + asked, ""},
		"none in the last turn": {started + asked + plan("One") + complete + started + asked + said + complete, ""},
		"stopped":               {started + asked + plan("One") + event(`"type":"turn_aborted"`), ""},
		"an empty conversation": {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rollout.jsonl")
			if err := os.WriteFile(path, []byte(tc.lines), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := Proposed(File{ID: "c", Path: path, Format: runtime.TranscriptFormatCodex})
			if err != nil || got.Text != tc.want || (got.ID != "") != (tc.want != "") {
				t.Fatalf("got %.40q, %q, %v", got.Text, got.ID, err)
			}
		})
	}
}
