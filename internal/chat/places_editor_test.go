package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestPlainFolder(t *testing.T) {
	for in, want := range map[string]string{
		"file:///w/a": "/w/a", "file://localhost/w/a": "/w/a", "file:///w/two%20words": "/w/two words",
		"file:///w/100%25": "/w/100%", "file:///w/%C3%A9": "/w/é", "file:///w/a?b#c": "/w/a?b#c",
		"/w/a%20b": "/w/a%20b", "": "", "file://other/w": "file://other/w", "file:///w/%zz": "file:///w/%zz",
	} {
		if got := plainFolder(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func command(at, cwd string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c","cwd":%q,"command":["bash","-lc","ls"],"parsed_cmd":[]}}}`, at, cwd) + "\n"
}

func codexWrote(at, path string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"f","status":"completed","changes":{%q:{"type":"add","content":"a\n"}}}}}`, at, path) + "\n"
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func TestPlacesRan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.jsonl")
	writeFile(t, path, command("2026-01-01T10:00:00Z", "file:///w/tree")+
		`{"type":"turn_context","payload":{"cwd":"/w/root","model":"m"}}`+"\n"+
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"f","status":"completed","changes":{"/w/root/a":{"type":"update","unified_diff":"","move_path":"/w/moved/a"}}}}}`+"\n")
	got, err := ReadPlaces(File{ID: "x", Path: path, Format: runtime.TranscriptFormatCodex})
	if err != nil || !slices.Equal(got.Ran, []string{"/w/tree"}) || !slices.Equal(got.Edited, []string{"/w/moved"}) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestPlacesOfClaudeSubagents(t *testing.T) {
	dir := t.TempDir()
	made := map[string]string{}
	for _, name := range []string{"main", "early", "late", "nested"} {
		made[name] = t.TempDir()
	}
	edit := func(at, folder string, beside bool) string {
		raw, err := json.Marshal(map[string]any{
			"type": "user", "timestamp": at, "cwd": "/w", "isSidechain": beside,
			"message":       map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": ""}}},
			"toolUseResult": map[string]any{"filePath": folder + "/f", "structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 0, "newStart": 1, "newLines": 1, "lines": []string{"+a"}}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw) + "\n"
	}
	main := filepath.Join(dir, "x.jsonl")
	writeFile(t, main, edit("2026-01-01T12:00:00Z", made["main"], false))
	agents := filepath.Join(dir, "x", "subagents")
	writeFile(t, filepath.Join(agents, "agent-a1.jsonl"), edit("2026-01-01T11:00:00Z", made["early"], true))
	writeFile(t, filepath.Join(agents, "agent-a2.jsonl"), edit("2026-01-01T13:00:00Z", made["late"], true)+edit("2026-01-01T14:00:00Z", "/gone/away", true))
	writeFile(t, filepath.Join(agents, "agent-a3.jsonl"), edit("2026-01-01T12:30:00Z", made["nested"], true))
	file := File{ID: "x", Path: main, Format: runtime.TranscriptFormatClaude}
	got, err := ReadPlaces(file)
	// One that was removed stays: the latest work was there.
	want := []string{"/gone/away", made["late"], made["nested"], made["main"], made["early"]}
	if err != nil || !slices.Equal(got.Edited, want) {
		t.Errorf("%q, want %q, %v", got.Edited, want, err)
	}
	count, size := Beside(file, got.Subagents)
	writeFile(t, filepath.Join(agents, "agent-a4.jsonl"), "{}\n")
	if more, larger := Beside(file, got.Subagents); count != 3 || more != 4 || larger != size+3 {
		t.Errorf("beside: %d %d, then %d %d", count, size, more, larger)
	}
}

func TestPlacesOfCodexSubagents(t *testing.T) {
	sessions := t.TempDir()
	day := filepath.Join(sessions, "2026", "01", "01")
	root, child, grandchild, other := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"
	rollout := func(id string) string { return filepath.Join(day, "rollout-2026-01-01T10-00-00-"+id+".jsonl") }
	spawned := func(id string) string {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"SubAgentActivity","id":"s","kind":"started","agent_thread_id":%q,"agent_path":"/root/a"}}}`, id) + "\n"
	}
	meta := func(owner string) string {
		return fmt.Sprintf(`{"ordinal":0,"type":"session_meta","payload":{"session_id":%q,"parent_thread_id":%q,"subagent_history_start_ordinal":2,"source":{"subagent":{"thread_spawn":{}}}}}`, owner, owner) + "\n"
	}
	at := func(line string, n int) string { return fmt.Sprintf(`{"ordinal":%d,`, n) + line[1:] }
	childTree, grandTree, copied, foreign := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, rollout(root), spawned(child)+spawned(other))
	writeFile(t, rollout(child), meta(root)+at(codexWrote("2026-01-01T13:00:00Z", copied+"/f"), 1)+
		at(codexWrote("2026-01-01T11:00:00Z", childTree+"/f"), 2)+at(spawned(grandchild), 3))
	writeFile(t, rollout(grandchild), meta(root)+at(codexWrote("2026-01-01T12:00:00Z", grandTree+"/f"), 2))
	writeFile(t, rollout(other), meta("55555555-5555-4555-8555-555555555555")+at(codexWrote("2026-01-01T12:00:00Z", foreign+"/f"), 2))
	got, err := ReadPlaces(File{ID: root, Path: rollout(root), Format: runtime.TranscriptFormatCodex})
	if err != nil || !slices.Equal(got.Edited, []string{grandTree, childTree}) || len(got.Subagents) != 2 {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestPlacesReadsOnlyTheNewestSubagents(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "x.jsonl")
	writeFile(t, main, "{}\n")
	for i := range maxPlacesSubagents + 3 {
		path := filepath.Join(dir, "x", "subagents", fmt.Sprintf("agent-a%d.jsonl", i))
		writeFile(t, path, "{}\n")
		if err := os.Chtimes(path, time.Time{}, time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadPlaces(File{ID: "x", Path: main, Format: runtime.TranscriptFormatClaude})
	// Cut is about the conversation alone, which the Changes panel says is very long.
	if err != nil || len(got.Subagents) != maxPlacesSubagents || got.Cut {
		t.Errorf("%d read, cut %v, %v", len(got.Subagents), got.Cut, err)
	}
}

// A subagent's file is read again only once it grew or was written anew.
func TestPlacesReadsOnlyWhatGrew(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "x.jsonl")
	writeFile(t, main, "{}\n")
	agent := filepath.Join(dir, "x", "subagents", "agent-a1.jsonl")
	edit := func(folder string) string {
		return fmt.Sprintf(`{"type":"user","isSidechain":true,"cwd":"/w","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":""}]},"toolUseResult":{"filePath":"%s/f","structuredPatch":[{"oldStart":1,"oldLines":0,"newStart":1,"newLines":1,"lines":["+a"]}]}}`, folder) + "\n"
	}
	wrote := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	read := func(text string, want ...string) {
		t.Helper()
		writeFile(t, agent, text)
		if err := os.Chtimes(agent, time.Time{}, wrote); err != nil {
			t.Fatal(err)
		}
		got, err := ReadPlaces(File{ID: "x", Path: main, Format: runtime.TranscriptFormatClaude})
		if err != nil || !slices.Equal(got.Edited, want) {
			t.Errorf("%q, want %q, %v", got.Edited, want, err)
		}
	}
	read(edit("/one"), "/one")
	read(edit("/two"), "/one") // as long and as old as before
	read(edit("/two")+edit("/three"), "/three", "/two")
}
