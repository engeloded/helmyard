package chat

import (
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// An agent that is killed while it asks writes no result, and one that is started again does
// not ask again.
func TestAskedBeforeTheAgentStartedIsOver(t *testing.T) {
	const line = `{"type":"assistant","timestamp":"2026-03-01T10:00:00.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"AskUserQuestion","input":{"questions":[{"question":"Which?","options":[{"label":"A"},{"label":"B"}]}]}}]}}` + "\n"
	file := transcriptOf(t, runtime.TranscriptFormatClaude, line)
	page, err := Latest(file)
	if err != nil || len(page.Entries) != 1 {
		t.Fatalf("page: %+v, %v", page.Entries, err)
	}
	asked := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		started time.Time
		open    bool
	}{
		"the start is not known": {time.Time{}, true},
		"asked by this process":  {asked.Add(-time.Minute), true},
		"asked before it":        {asked.Add(time.Minute), false},
	} {
		file.Started = tc.started
		got, err := ReadAsked(file, page.Conversation, page.Entries[0].ID)
		if err != nil {
			t.Fatal(name, err)
		}
		if got.Open() != tc.open {
			t.Errorf("%s: open = %t, want %t", name, got.Open(), tc.open)
		}
	}
}
