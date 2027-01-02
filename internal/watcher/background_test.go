package watcher

import "testing"

const bgEndTurn = `{"type":"assistant","timestamp":"2026-12-23T15:51:15Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"Codex is still running."}]}}`

func TestLastMessage(t *testing.T) {
	var f facts
	for _, line := range []string{
		bgEndTurn,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"a helper's"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`,
	} {
		f.apply([]byte(line))
	}
	if f.last != "Codex is still running." {
		t.Fatal(f.last)
	}
	f.apply([]byte(`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":" done "}}`))
	if f.last != "done" {
		t.Fatal(f.last)
	}
}
