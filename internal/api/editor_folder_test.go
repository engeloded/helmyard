package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// The editor opens the worktree that the session works in, and no other repository.
func TestEditorFolder(t *testing.T) {
	r := newRig(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %s", args, out)
		}
	}
	root, other := filepath.Join(home, "app"), filepath.Join(home, "dotfiles")
	git("init", "-q", root)
	git("init", "-q", other)
	r.check(os.MkdirAll(filepath.Join(root, "sub"), 0o700))
	writeFile(t, filepath.Join(root, "sub", "a"), "x")
	git("-C", root, "add", ".")
	git("-C", root, "commit", "-q", "-m", "x")
	one, two, gone := filepath.Join(home, "one"), filepath.Join(root, ".claude", "worktrees", "two"), filepath.Join(home, "app-gone")
	for _, tree := range []string{one, two, gone} {
		git("-C", root, "worktree", "add", "-q", "--detach", tree)
	}
	git("-C", root, "worktree", "remove", gone)

	line := func(v any) string {
		raw, err := json.Marshal(v)
		r.check(err)
		return string(raw) + "\n"
	}
	type say struct{ edit, run func(folder string) string }
	agents := map[harness.TranscriptFormat]say{
		harness.TranscriptFormatClaude: {
			edit: func(folder string) string {
				return line(map[string]any{"type": "user", "cwd": root, "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": ""}}},
					"toolUseResult": map[string]any{"filePath": folder + "/f", "structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 0, "newStart": 1, "newLines": 1, "lines": []string{"+a"}}}}})
			},
			run: func(folder string) string {
				return line(map[string]any{"type": "assistant", "cwd": folder, "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": "t", "name": "Bash", "input": map[string]any{"command": "cd " + two}}}}})
			},
		},
		harness.TranscriptFormatCodex: {
			edit: func(folder string) string {
				return line(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{"type": "FileChange", "id": "f", "status": "completed",
					"changes": map[string]any{folder + "/f": map[string]any{"type": "add", "content": "a\n"}}}}})
			},
			run: func(folder string) string {
				return line(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{"type": "CommandExecution", "id": "c", "cwd": "file://" + folder, "command": []string{"bash", "-lc", "cd " + two}, "parsed_cmd": []any{}}}})
			},
		},
	}
	sub := filepath.Join(root, "sub")
	r.sup.files = map[string]chat.File{}
	n := 0
	for format, say := range agents {
		for _, c := range []struct{ what, cwd, talk, want string }{
			{"nothing said", sub, "", sub},
			{"an edit in a worktree", root, say.edit(one), one},
			{"the latest edit", root, say.edit(one) + say.edit(two), two},
			{"an edit before any command", root, say.edit(one) + say.run(two), one},
			{"only a command", root, say.run(one), one},
			{"an edit of another repository is passed over", root, say.edit(one) + say.edit(other), one},
			{"a command elsewhere is passed over", root, say.run(one) + say.run(other), one},
			{"edits only elsewhere", root, say.edit(other) + say.run(two), two},
			{"the worktree is gone, an older one is not", root, say.edit(one) + say.edit(gone), root},
			{"work in the session's own worktree keeps its subfolder", sub, say.edit(root), sub},
			{"started outside a repository", home, say.edit(one), home},
		} {
			n++
			id := "s" + string(rune('A'+n))
			r.add(id, func(s *store.Session) { s.Cwd = c.cwd })
			path := filepath.Join(home, id+".jsonl")
			writeFile(t, path, c.talk)
			r.sup.files[id] = chat.File{ID: id, Path: path, Format: format}
			var got struct{ Folder string }
			r.readInto("/api/sessions/"+id+"/editor-folder", &got)
			if got.Folder != c.want {
				t.Errorf("%s, %s: %q, want %q", format, c.what, got.Folder, c.want)
			}
		}
	}
	if status, _ := r.call("GET", "/api/sessions/nothing/editor-folder", ""); status != 404 {
		t.Errorf("an unknown session: %d", status)
	}

	// A subagent can write while the conversation does not grow.
	now := time.Now()
	r.server.now = func() time.Time { return now }
	r.add("late", func(s *store.Session) { s.Cwd = root })
	path := filepath.Join(home, "late.jsonl")
	writeFile(t, path, "{}\n")
	r.sup.files["late"] = chat.File{ID: "late", Path: path, Format: harness.TranscriptFormatClaude}
	var got struct{ Folder string }
	r.readInto("/api/sessions/late/editor-folder", &got)
	r.check(os.MkdirAll(filepath.Join(home, "late", "subagents"), 0o700))
	writeFile(t, filepath.Join(home, "late", "subagents", "agent-a1.jsonl"),
		line(map[string]any{"type": "user", "isSidechain": true, "cwd": root, "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": ""}}},
			"toolUseResult": map[string]any{"filePath": one + "/f", "structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 0, "newStart": 1, "newLines": 1, "lines": []string{"+a"}}}}}))
	now = now.Add(foldersStand)
	r.readInto("/api/sessions/late/editor-folder", &got)
	if got.Folder != one {
		t.Errorf("after a subagent: %q, want %q", got.Folder, one)
	}

	// A subagent's latest work in a removed worktree counts like the agent's own.
	r.add("removed", func(s *store.Session) { s.Cwd = root })
	path = filepath.Join(home, "removed.jsonl")
	writeFile(t, path, agents[harness.TranscriptFormatClaude].edit(one))
	r.sup.files["removed"] = chat.File{ID: "removed", Path: path, Format: harness.TranscriptFormatClaude}
	r.check(os.MkdirAll(filepath.Join(home, "removed", "subagents"), 0o700))
	writeFile(t, filepath.Join(home, "removed", "subagents", "agent-a1.jsonl"),
		line(map[string]any{"type": "user", "isSidechain": true, "cwd": root, "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": ""}}},
			"toolUseResult": map[string]any{"filePath": filepath.Join(root, ".claude", "worktrees", "removed", "f"), "structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 0, "newStart": 1, "newLines": 1, "lines": []string{"+a"}}}}}))
	r.readInto("/api/sessions/removed/editor-folder", &got)
	if got.Folder != root {
		t.Errorf("a subagent's removed worktree: %q, want %q", got.Folder, root)
	}
}

// Two that ask about a session at once have its conversation read once.
func TestFoldersAreLookedForOnceAtATime(t *testing.T) {
	var w workFolders
	var looked atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	now := time.Now()
	find := func(foundFolders) foundFolders {
		if looked.Add(1) == 1 {
			close(entered)
		}
		<-release
		return foundFolders{folders: []string{"/w"}}
	}
	var wg sync.WaitGroup
	got := make([]foundFolders, 5)
	ask := func(i int) { wg.Go(func() { got[i] = w.of("a", now, find) }) }
	ask(0)
	<-entered
	for i := 1; i < len(got); i++ {
		ask(i)
	}
	// Another session does not wait for this one.
	w.of("b", now, func(foundFolders) foundFolders { return foundFolders{} })
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	for _, found := range got {
		if !slices.Equal(found.folders, []string{"/w"}) {
			t.Errorf("%+v", found)
		}
	}
	if looked.Load() != 1 {
		t.Errorf("looked %d times", looked.Load())
	}
}
