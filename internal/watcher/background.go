package watcher

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// An agent that ends its turn while work it started still runs is not waiting for the user:
// it is called again when that work ends. The transcript records both ends of that work:
// Claude writes the id of a background command, agent or monitor when it starts, and a task
// notification, a stop or a task status when it ends.
//
// Work counts only while the transcript says it runs, and for at most backgroundCeiling
// after it was last seen running: an end that is never written then delays the alert and
// never drops it. A monitor that runs for good counts as ended. An end notice older than the
// task's latest start is a replay of an earlier run and ends nothing.

// works says whether work that Claude started runs on, or work of its subagents: one that has ended
// is called again by its own, and then calls the session. What an earlier run started ended with it.
func (w *Watcher) works(path string, f *facts, since, now time.Time) bool {
	if f.work.busy(since, now) {
		return true
	}
	folder := filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents")
	entries, err := os.ReadDir(folder)
	if err != nil {
		return false // it has none
	}
	// A file that was not written since has no start that still counts.
	if oldest := now.Add(-backgroundCeiling); since.Before(oldest) {
		since = oldest
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "agent-") || filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(since) {
			continue
		}
		if helper, err := w.facts(filepath.Join(folder, entry.Name()), true); err == nil && helper.work.busy(since, now) {
			return true
		}
	}
	return false
}

// backgroundCeiling is how long a task with no recorded end still counts.
const backgroundCeiling = time.Hour

// backgroundWork maps each started task to when it last started and stops counting.
type backgroundWork struct{ open map[string]openTask }

type openTask struct{ started, until time.Time }

// busy says whether work runs that was started since then, when the agent did.
func (w backgroundWork) busy(since, now time.Time) bool {
	for _, t := range w.open {
		if t.until.After(now) && !t.started.Before(since) {
			return true
		}
	}
	return false
}

func (w backgroundWork) clone() backgroundWork { return backgroundWork{maps.Clone(w.open)} }

func (w *backgroundWork) apply(l line, at time.Time) {
	w.applyToolResult(l.ToolUseResult, at)
	if a := l.Attachment; a != nil && a.Type == "task_status" && a.TaskID != "" {
		if a.Status == "running" {
			w.running(a.TaskID, at)
		} else {
			w.ended(a.TaskID, at)
		}
	}
	// Only a notification that Claude delivers ends a task: the queue entry, the message it
	// becomes, or the queued command. A tool result or the agent's own words may quote one.
	var delivered json.RawMessage
	switch {
	case l.Type == "queue-operation":
		delivered = l.Content
	case l.Type == "user":
		delivered = l.Message.Content
	case l.Attachment != nil && l.Attachment.Type == "queued_command":
		delivered = l.Attachment.Prompt
	}
	var text string
	if json.Unmarshal(delivered, &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "<task-notification>") {
		for _, id := range endedTasks(text) {
			w.ended(id, at)
		}
	}
}

func (w *backgroundWork) applyToolResult(raw json.RawMessage, at time.Time) {
	if len(raw) == 0 || raw[0] != '{' {
		return
	}
	var r struct {
		BackgroundTaskID string  `json:"backgroundTaskId"`
		Status           string  `json:"status"`
		AgentID          string  `json:"agentId"`
		ResumedAgentID   string  `json:"resumedAgentId"`
		TaskID           string  `json:"taskId"`
		TimeoutMs        float64 `json:"timeoutMs"`
		Persistent       bool    `json:"persistent"`
		StoppedTaskID    string  `json:"task_id"`
		StoppedTaskType  string  `json:"task_type"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	switch {
	case r.BackgroundTaskID != "":
		w.running(r.BackgroundTaskID, at)
	case r.Status == "async_launched" && r.AgentID != "":
		w.running(r.AgentID, at)
	case r.ResumedAgentID != "":
		w.running(r.ResumedAgentID, at)
	case r.TaskID != "" && r.TimeoutMs > 0 && !r.Persistent && !at.IsZero():
		// A monitor: it ends by itself at its timeout.
		w.set(r.TaskID, openTask{started: at, until: at.Add(min(time.Duration(r.TimeoutMs)*time.Millisecond, backgroundCeiling))})
	case r.StoppedTaskID != "" && r.StoppedTaskType != "":
		w.ended(r.StoppedTaskID, at)
	}
}

func (w *backgroundWork) set(id string, t openTask) {
	if w.open == nil {
		w.open = map[string]openTask{}
	}
	w.open[id] = t
}

// running notes a task seen running, its latest start. A line without a time says nothing.
func (w *backgroundWork) running(id string, at time.Time) {
	if t, ok := w.open[id]; !at.IsZero() && (!ok || at.After(t.started)) {
		w.set(id, openTask{started: at, until: at.Add(backgroundCeiling)})
	}
}

// ended notes the end of a task. A notice from before the task last started is a copy of an
// earlier run's end.
func (w *backgroundWork) ended(id string, at time.Time) {
	if t, ok := w.open[id]; ok && !at.IsZero() && !at.Before(t.started) {
		delete(w.open, id)
	}
}

var (
	notificationBlock = regexp.MustCompile(`(?s)<task-notification>(.*?)</task-notification>`)
	notificationTask  = regexp.MustCompile(`<task-id>([A-Za-z0-9_-]+)</task-id>`)
	notificationEnd   = regexp.MustCompile(`<status>(?:completed|failed|killed|stopped)</status>`)
)

// endedTasks lists the tasks whose end a delivered text reports.
func endedTasks(text string) []string {
	var ids []string
	for _, block := range notificationBlock.FindAllStringSubmatch(text, -1) {
		id := notificationTask.FindStringSubmatch(block[1])
		if id != nil && notificationEnd.MatchString(block[1]) {
			ids = append(ids, id[1])
		}
	}
	return ids
}
