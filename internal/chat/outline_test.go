package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const outlineID = "11111111-2222-4333-8444-555555555555"

func claudeSaid(cwd, text string) string {
	content, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"user","cwd":%q,"gitBranch":"main","entrypoint":"cli","message":{"role":"user","content":%s}}`+"\n", cwd, content)
}

func claudeFile(t *testing.T, project, lines string) File {
	t.Helper()
	dir := filepath.Join(t.TempDir(), project)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, outlineID+".jsonl")
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	return File{ID: outlineID, Path: path, Format: runtime.TranscriptFormatClaude}
}

func TestOutlineOfClaude(t *testing.T) {
	filler := strings.Repeat(`{"type":"assistant","message":{"content":[{"type":"text","text":"`+strings.Repeat("x", 1000)+`"}]}}`+"\n", 700)
	const result = `{"type":"user","cwd":"/w/app","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"secret output"}]}}` + "\n"
	for _, c := range []struct {
		name, lines string
		want        Outline
		ok          bool
	}{
		{"empty", "", Outline{}, false},
		{"first and last", claudeSaid("/w/app", "fix\nthe \x1b[31mbuild") + result + claudeSaid("/w/app", "now ship it"),
			Outline{NameKnown: true, First: "fix the [31mbuild", Last: "now ship it", Cwd: "/w/app", Branch: "main"}, true},
		{"one message", claudeSaid("/w/app", "fix it"), Outline{NameKnown: true, First: "fix it", Cwd: "/w/app", Branch: "main"}, true},
		{"a bare command says little", claudeSaid("/w/app", "/model") + claudeSaid("/w/app", "fix it") + claudeSaid("/w/app", "/exit"),
			Outline{NameKnown: true, First: "fix it", Cwd: "/w/app", Branch: "main"}, true},
		{"the folder that names the project", claudeSaid("/elsewhere", "a") + claudeSaid("/w/app", "b"), Outline{NameKnown: true, First: "a", Last: "b", Cwd: "/w/app", Branch: "main"}, true},
		{"the user's title before Claude's", claudeSaid("/w/app", "a") + `{"type":"custom-title","customTitle":"mine"}` + "\n" + `{"type":"ai-title","aiTitle":"its"}` + "\n",
			Outline{Title: "mine", Named: "mine", NameKnown: true, First: "a", Cwd: "/w/app", Branch: "main"}, true},
		{"a long one", claudeSaid("/w/app", "a") + filler + claudeSaid("/w/app", "z"), Outline{First: "a", Last: "z", Cwd: "/w/app", Branch: "main"}, true},
		{"the last one far from the end", claudeSaid("/w/app", "a") + claudeSaid("/w/app", "z") + filler, Outline{First: "a", Last: "z", Cwd: "/w/app", Branch: "main"}, true},
		{"a script's", strings.ReplaceAll(claudeSaid("/w/app", "a"), `"cli"`, `"sdk-cli"`), Outline{}, false},
		{"no folder", `{"type":"user","message":{"content":"a"}}` + "\n", Outline{}, false},
		{"no whole path", claudeSaid("../app", "a"), Outline{}, false},
		{"garbage", "{\n\x00\xff\n", Outline{}, false},
	} {
		got, ok, err := ReadOutline(claudeFile(t, "-w-app", c.lines))
		if err != nil || ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v %v", c.name, got, ok, err)
		}
	}
}

func TestOutlineOfCodex(t *testing.T) {
	meta := func(source string) string {
		return `{"type":"session_meta","payload":{"id":"` + outlineID + `","cwd":"/w/app","source":` + source + `,"thread_source":"user","git":{"branch":"topic"}}}` + "\n"
	}
	said := func(text string) string {
		return `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"` + text + `"}]}}}` + "\n"
	}
	for name, c := range map[string]struct {
		lines string
		want  Outline
		ok    bool
	}{
		"a person's":   {meta(`"cli"`) + said("one") + said("two"), Outline{First: "one", Last: "two", Cwd: "/w/app", Branch: "topic"}, true},
		"an old one":   {meta(`"cli"`) + `{"type":"event_msg","payload":{"type":"user_message","message":"old"}}` + "\n", Outline{First: "old", Cwd: "/w/app", Branch: "topic"}, true},
		"a script's":   {meta(`"exec"`) + said("one"), Outline{}, false},
		"a subagent's": {meta(`{"subagent":"review"}`) + said("one"), Outline{}, false},
		"another id":   {strings.Replace(meta(`"cli"`), "1111", "2222", 1) + said("one"), Outline{}, false},
		"no message":   {meta(`"cli"`), Outline{}, false},
	} {
		file := claudeFile(t, "02", c.lines)
		file.Format = runtime.TranscriptFormatCodex
		if got, ok, err := ReadOutline(file); err != nil || ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v %v", name, got, ok, err)
		}
	}
}

func TestOutlineOfAConversationThatWentBack(t *testing.T) {
	const part = "99999999-2222-4333-8444-555555555555"
	day := filepath.Join(t.TempDir(), "sessions", "2026", "01", "02")
	if err := os.MkdirAll(day, 0o700); err != nil {
		t.Fatal(err)
	}
	said := func(text string) string {
		return `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"` + text + `"}]}}}` + "\n"
	}
	meta := func(base string) string {
		return `{"type":"session_meta","payload":{"id":"` + outlineID + `","cwd":"/w","source":"cli"` + base + `}}` + "\n"
	}
	kept := meta("") + said("one")
	first := filepath.Join(day, "rollout-2026-01-02T00-00-00-"+outlineID+".jsonl")
	later := filepath.Join(day, "rollout-2026-01-02T00-00-01-"+outlineID+"_"+part+".jsonl")
	for _, c := range []struct{ lines, last string }{{"", ""}, {said("instead"), "instead"}} {
		base := fmt.Sprintf(`,"history_base":{"thread_id":%q,"end_byte_offset":%d}`, outlineID, len(kept))
		for path, text := range map[string]string{first: kept + said("taken back"), later: meta(base) + c.lines} {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, ok, err := ReadOutline(File{ID: outlineID, Path: later, Format: runtime.TranscriptFormatCodex})
		if err != nil || !ok || got.First != "one" || got.Last != c.last {
			t.Errorf("%q: %+v %v %v", c.last, got, ok, err)
		}
	}
}

func TestOutlineFollowsNoLink(t *testing.T) {
	file := claudeFile(t, "-w-app", claudeSaid("/w/app", "a"))
	link := file
	link.Path += "x"
	if err := os.Symlink(file.Path, link.Path); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadOutline(link); ok || err == nil {
		t.Error("a link was read")
	}
}
