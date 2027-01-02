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

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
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
			{"a later edit in the main checkout does not take it back", root, say.edit(one) + say.edit(root), one},
			{"the folder that the latest tool ran in comes first", root, say.edit(one) + say.run(two), two},
			{"only a command", root, say.run(one), one},
			{"back in the main checkout, the edit counts", root, say.edit(one) + say.run(root), one},
			{"what a command's text names does not count", root, say.run(root), root},
			{"an edit of another repository is passed over", root, say.edit(one) + say.edit(other), one},
			{"a command elsewhere is passed over", root, say.edit(one) + say.run(other), one},
			{"a removed worktree is passed over", root, say.edit(one) + say.edit(gone), one},
			{"only a removed one", root, say.edit(gone), root},
			{"work in the session's own worktree keeps its subfolder", sub, say.edit(root), sub},
			{"started in a linked one, an edit in another", one, say.edit(one) + say.edit(two), two},
			{"the recorded folder is the session's own linked one", one, say.edit(two) + say.run(one), one},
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

	// The user's choice wins, until it is taken back or the worktree is gone.
	ask := func(method, body string) (out editorFolderAnswer, status int) {
		t.Helper()
		status, raw := r.call(method, "/api/sessions/late/editor-folder", body)
		if status == 200 {
			r.check(json.Unmarshal([]byte(raw), &out))
		}
		return out, status
	}
	choose := func(folder string) editorFolderAnswer {
		t.Helper()
		out, status := ask("PUT", line(map[string]any{"folder": folder}))
		if status != 200 {
			t.Fatalf("choosing %q: %d", folder, status)
		}
		return out
	}
	for _, folder := range []string{root, two} {
		if out := choose(folder); out.Folder != folder || !out.Chosen {
			t.Errorf("chosen %q: %+v", folder, out)
		}
	}
	out, _ := ask("GET", "")
	var listed []string
	for _, tree := range out.Worktrees {
		listed = append(listed, tree.Folder)
	}
	slices.Sort(listed)
	want := []string{root, two, one}
	slices.Sort(want)
	if out.Folder != two || !out.Chosen || !slices.Equal(listed, want) {
		t.Errorf("after choosing: %+v", out)
	}
	for _, folder := range []string{other, filepath.Join(root, "sub"), gone, "one"} {
		if _, status := ask("PUT", line(map[string]any{"folder": folder})); status != 400 {
			t.Errorf("%q is taken: %d", folder, status)
		}
	}
	git("-C", root, "worktree", "remove", "--force", two)
	if out, _ := ask("GET", ""); out.Folder != one || out.Chosen {
		t.Errorf("the chosen one is gone: %+v", out)
	}
	git("-C", root, "worktree", "add", "-q", "--detach", two)
	if out := choose(""); out.Folder != one || out.Chosen {
		t.Errorf("taken back: %+v", out)
	}
	if status, _ := r.call("PUT", "/api/sessions/nothing/editor-folder", `{"folder":""}`); status != 404 {
		t.Errorf("choosing for an unknown session: %d", status)
	}

	// A worktree in a temporary folder is not taken by itself from a session outside one.
	defer func(were []string) { temporaryFolders = were }(temporaryFolders)
	temporaryFolders = []string{one}
	scratch := filepath.Join(one, "scratch")
	git("-C", root, "worktree", "add", "-q", "--detach", scratch)
	if got, _ := editorFolder(root, "", []string{scratch}, nil); got != root {
		t.Errorf("a temporary one: %q", got)
	}
	if got, chosen := editorFolder(root, scratch, nil, nil); got != scratch || !chosen {
		t.Errorf("a chosen temporary one: %q", got)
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
