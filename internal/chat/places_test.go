package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestPlaces(t *testing.T) {
	claude := func(cwd, command string) string {
		return fmt.Sprintf(`{"type":"assistant","cwd":%q,"message":{"content":[{"type":"tool_use","id":"t","name":"Bash","input":{"command":%q}}]}}`, cwd, command) + "\n"
	}
	claudeEdit := func(cwd, path string) string {
		return fmt.Sprintf(`{"type":"user","cwd":%q,"message":{"content":[{"type":"tool_result","tool_use_id":"t","content":""}]},"toolUseResult":{"filePath":%q,"structuredPatch":[{"oldStart":1,"oldLines":0,"newStart":1,"newLines":1,"lines":["+a"]}]}}`, cwd, path) + "\n"
	}
	codex := func(cwd, command string) string {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c","cwd":%q,"command":["bash","-lc",%q],"parsed_cmd":[]}}}`, "file://"+cwd, command) + "\n"
	}
	codexEdit := func(_, path string) string {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"c","status":"completed","changes":{%q:{"type":"add","content":"a\n"}}}}}`, path) + "\n"
	}
	for format, say := range map[runtime.TranscriptFormat]struct{ run, edit func(a, b string) string }{
		runtime.TranscriptFormatClaude: {claude, claudeEdit},
		runtime.TranscriptFormatCodex:  {codex, codexEdit},
	} {
		text := say.run("/homeos", "make; cd /zero;cd /half\ncd /one && git -C '/two words' status\ncd \"/three\"; (cd /four)") +
			say.run("/homeos", "cd /no/$HERE; cd /no*; cd ~/no; cd no; echo abcd /no; git -C /no`x` log; cd \"/no/$X\"") +
			say.edit("/homeos", "/homeos/a.go") +
			say.edit("/homeos", "/other/deep/b.go") +
			say.edit("/homeos", "/homeos/a.go") +
			say.run("/later", "ls")
		path := filepath.Join(t.TempDir(), "x.jsonl")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		file := File{ID: "x", Path: path, Format: format}
		got, err := ReadPlaces(file)
		if err != nil || got.Cut || !slices.Equal(got.Edited, []string{"/homeos", "/other/deep"}) {
			t.Errorf("%s: %+v, %v", format, got, err)
		}
		if len(got.Visited) == 0 || got.Visited[0] != "/later" {
			t.Errorf("%s: not the latest first: %q", format, got.Visited)
		}
		slices.Sort(got.Visited)
		if want := []string{"/four", "/half", "/homeos", "/later", "/one", "/three", "/two words", "/zero"}; !slices.Equal(got.Visited, want) {
			t.Errorf("%s: visited %q, want %q", format, got.Visited, want)
		}
		r, err := open(file, pageLimits)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := r.places(int64(len(say.run("/later", "ls"))) + 5); err != nil || !got.Cut || len(got.Edited) != 0 || !slices.Equal(got.Visited, []string{"/later"}) {
			t.Errorf("%s, only the end: %+v, %v", format, got, err)
		}
		r.f.Close()
	}
}
