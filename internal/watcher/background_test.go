package watcher

import (
	"strings"
	"testing"
	"time"
)

// Lines in the shapes Claude Code writes them.
const (
	bgEndTurn       = `{"type":"assistant","timestamp":"2026-12-23T15:51:15Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"Codex is still running."}]}}`
	bgBashStarted   = `{"type":"user","timestamp":"2026-12-23T15:48:24Z","message":{"role":"user","content":[{"type":"tool_result","content":"Command running in background with ID: bxo1g8edq."}]},"toolUseResult":{"stdout":"","backgroundTaskId":"bxo1g8edq"}}`
	bgBashMoved     = `{"type":"user","timestamp":"2026-12-23T15:48:24Z","toolUseResult":{"backgroundTaskId":"bp37olzwx","backgroundedToDeliverMessage":true}}`
	bgBashDoneQueue = `{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-23T15:54:25Z","content":"<task-notification>\n<task-id>bxo1g8edq</task-id>\n<status>completed</status>\n<summary>done</summary>\n</task-notification>"}`
	bgBashDoneUser  = `{"type":"user","timestamp":"2026-12-23T15:54:25Z","message":{"role":"user","content":"<task-notification>\n<task-id>bxo1g8edq</task-id>\n<status>failed</status>\n</task-notification>"}}`
	bgBashStopped   = `{"type":"user","timestamp":"2026-12-23T15:49:03Z","toolUseResult":{"message":"Successfully stopped task: bxo1g8edq","task_id":"bxo1g8edq","task_type":"local_bash"}}`
	bgAgentLaunched = `{"type":"user","timestamp":"2026-12-23T15:40:00Z","toolUseResult":{"isAsync":true,"status":"async_launched","agentId":"a48342d502b80a53b"}}`
	bgAgentDone     = `{"type":"user","timestamp":"2026-12-23T15:51:14Z","message":{"role":"user","content":"<task-notification>\n<task-id>a48342d502b80a53b</task-id>\n<status>completed</status>\n</task-notification>"}}`
	bgAgentResumed  = `{"type":"user","timestamp":"2026-12-23T15:57:21Z","toolUseResult":{"success":true,"resumedAgentId":"a48342d502b80a53b"}}`
	bgMonitor       = `{"type":"user","timestamp":"2026-12-23T15:00:00Z","toolUseResult":{"taskId":"bdujk8uzt","timeoutMs":1800000,"persistent":false}}`
	bgMonitorPerm   = `{"type":"user","timestamp":"2026-12-23T15:00:00Z","toolUseResult":{"taskId":"bperm","timeoutMs":1800000,"persistent":true}}`
	bgCompactRun    = `{"type":"attachment","timestamp":"2026-12-23T15:30:00Z","attachment":{"type":"task_status","taskId":"bdcizaf92","taskType":"local_bash","status":"running"}}`
	bgCompactDone   = `{"type":"attachment","timestamp":"2026-12-23T15:40:00Z","attachment":{"type":"task_status","taskId":"bdcizaf92","taskType":"local_bash","status":"completed"}}`
	bgSidechain     = `{"type":"user","isSidechain":true,"timestamp":"2026-12-23T15:48:24Z","toolUseResult":{"backgroundTaskId":"bside"}}`
	bgQuoted        = `{"type":"assistant","timestamp":"2026-12-23T15:52:00Z","message":{"content":[{"type":"text","text":"<task-notification><task-id>bxo1g8edq</task-id><status>completed</status></task-notification>"}]}}`
	bgResumedLater  = `{"type":"user","timestamp":"2026-12-23T15:52:00Z","toolUseResult":{"success":true,"resumedAgentId":"a48342d502b80a53b"}}`
	bgReplayedDone  = `{"type":"attachment","timestamp":"2026-12-23T15:51:50Z","attachment":{"type":"queued_command","prompt":"<task-notification>\n<task-id>a48342d502b80a53b</task-id>\n<status>completed</status>\n</task-notification>"}}`
	bgQuotedResult  = `{"type":"user","timestamp":"2026-12-23T15:53:00Z","message":{"role":"user","content":[{"type":"tool_result","content":"<task-notification>\n<task-id>a48342d502b80a53b</task-id>\n<status>completed</status>\n</task-notification>"}]}}`
)

var bgNow = time.Date(2026, 12, 23, 16, 0, 0, 0, time.UTC)

func TestBackgroundBusy(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		now   time.Time
		busy  bool
	}{
		{"nothing started", []string{bgEndTurn}, bgNow, false},
		{"background command runs", []string{bgBashStarted, bgEndTurn}, bgNow, true},
		{"command moved to the background", []string{bgBashMoved}, bgNow, true},
		{"notice queued", []string{bgBashStarted, bgBashDoneQueue}, bgNow, false},
		{"notice delivered", []string{bgBashStarted, bgBashDoneUser}, bgNow, false},
		{"command stopped", []string{bgBashStarted, bgBashStopped}, bgNow, false},
		{"background agent runs", []string{bgAgentLaunched}, bgNow, true},
		{"background agent done", []string{bgAgentLaunched, bgAgentDone}, bgNow, false},
		{"agent resumed by a message", []string{bgAgentLaunched, bgAgentDone, bgAgentResumed}, bgNow, true},
		{"no recorded end stops counting", []string{bgBashStarted}, bgNow.Add(2 * time.Hour), false},
		{"seen running after compaction counts from then", []string{bgBashStarted, strings.NewReplacer("15:30:00", "16:30:00", "bdcizaf92", "bxo1g8edq").Replace(bgCompactRun)}, bgNow.Add(70 * time.Minute), true},
		{"a long monitor counts to the ceiling", []string{strings.Replace(bgMonitor, "1800000", "86400000", 1)}, bgNow.Add(2 * time.Hour), false},
		{"monitor before its timeout", []string{bgMonitor}, bgNow.Add(-40 * time.Minute), true},
		{"monitor past its timeout", []string{bgMonitor}, bgNow, false},
		{"monitor that runs for good", []string{bgMonitorPerm}, bgNow, false},
		{"task still running after compaction", []string{bgCompactRun}, bgNow, true},
		{"task done after compaction", []string{bgCompactRun, bgCompactDone}, bgNow, false},
		{"a subagent's own task", []string{bgSidechain}, bgNow, false},
		{"quoting a notice ends nothing", []string{bgBashStarted, bgQuoted}, bgNow, true},
		{"a replayed end ends nothing", []string{bgAgentLaunched, bgAgentDone, bgResumedLater, bgReplayedDone}, bgNow, true},
		{"a tool result quoting a notice", []string{bgAgentLaunched, bgAgentDone, bgResumedLater, bgQuotedResult}, bgNow, true},
	} {
		var f facts
		for _, line := range tc.lines {
			f.apply([]byte(line))
		}
		if got := f.work.busy(time.Time{}, tc.now); got != tc.busy {
			t.Errorf("%s: busy = %v", tc.name, got)
		}
	}
}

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
