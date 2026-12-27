package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const (
	codexTalk  = "01a2b272-8103-7951-81d3-c0a920abe46a"
	codexPart1 = "01a2b274-9981-77d2-86f7-6a42c36d6422"
	codexPart2 = "01a2b278-f62f-7c31-ad9a-fda0a54d0c16"
	codexOther = "01a2b27d-65c9-7bf3-aa21-2b817a57f784"
)

func putRollout(t *testing.T, root, day, name, text string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(day), "rollout-"+name+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodexRolloutIsTheLastPart(t *testing.T) {
	root := t.TempDir()
	want := func(step, id, path string) {
		t.Helper()
		if got, err := CodexRollout(root, id); err != nil || got != path {
			t.Errorf("%s: %q, %v, want %q", step, got, err, path)
		}
	}
	want("nothing there", codexTalk, "")
	first := putRollout(t, root, "2026/12/26", "2026-12-26T15-02-58-"+codexTalk, "")
	want("one file", codexTalk, first)
	same := putRollout(t, root, "2026/12/26", "2026-12-26T15-02-58-"+codexTalk+"_"+codexPart1, "")
	want("a part of the same second", codexTalk, same)
	last := putRollout(t, root, "2026/12/27", "2026-12-27T00-10-01-"+codexTalk+"_"+codexPart2, "")
	putRollout(t, root, "2026/12/27", "2026-12-27T00-20-01-"+codexOther, "")
	want("a part of the next day", codexTalk, last)
	want("a part is no conversation", codexPart2, "")
	want("no id", "*", "")
	for path, back := range map[string]bool{first: true, same: true, last: false, "/x/notes.jsonl": false} {
		if got, err := CodexWentBack(path); err != nil || got != back {
			t.Errorf("CodexWentBack(%s) = %v, %v", filepath.Base(path), got, err)
		}
	}
	putRollout(t, root, "2026/12/28", "2026-12-28T00-20-01-"+codexTalk, "")
	want("two first files", codexTalk, "")
}

func TestCodexBase(t *testing.T) {
	root := t.TempDir()
	meta := func(id string, end int) string {
		return fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"history_base":{"thread_id":%q,"end_byte_offset":%d}}}`+"\n", codexTalk, id, end)
	}
	first := putRollout(t, root, "2026/12/26", "2026-12-26T15-02-58-"+codexTalk, `{"type":"session_meta","payload":{}}`+"\n")
	part := putRollout(t, root, "2026/12/26", "2026-12-26T15-05-15-"+codexTalk+"_"+codexPart1, meta(codexTalk, 10))
	next := putRollout(t, root, "2026/12/26", "2026-12-26T15-10-01-"+codexTalk+"_"+codexPart2, meta(codexPart1, 20))
	gone := putRollout(t, root, "2026/12/26", "2026-12-26T15-12-39-"+codexOther, meta("01a2b27e-dbce-7532-9e09-1300b75c2e5b", 5))
	for _, tc := range []struct {
		path string
		base CodexBase
		ok   bool
	}{{first, CodexBase{}, false}, {part, CodexBase{first, 10}, true}, {next, CodexBase{part, 20}, true}, {gone, CodexBase{}, true}} {
		if base, ok, err := CodexBaseOf(tc.path); err != nil || base != tc.base || ok != tc.ok {
			t.Errorf("%s: %v, %v, %v", filepath.Base(tc.path), base, ok, err)
		}
	}
	// Chat asks each second, and there can be thousands of rollouts to look through.
	looks := 0
	lookForCodexBase = func(root, id string) (string, error) { looks++; return findCodexBase(root, id) }
	t.Cleanup(func() { lookForCodexBase = findCodexBase })
	for _, path := range []string{first, part, next, gone} {
		if _, _, err := CodexBaseOf(path); err != nil {
			t.Error(err)
		}
	}
	if looks > 0 {
		t.Errorf("looked %d times again for what it had found", looks)
	}
	moved := putRollout(t, root, "2026/12/27", "2026-12-26T15-05-15-"+codexTalk+"_"+codexPart1, meta(codexTalk, 10))
	if err := os.Remove(part); err != nil {
		t.Fatal(err)
	}
	if base, _, err := CodexBaseOf(next); err != nil || base.Path != moved || looks != 1 {
		t.Errorf("after it moved: %v, %v, %d looks", base, err, looks)
	}
	for name, text := range map[string]string{"too short": meta(codexTalk, 1000), "no id": meta("../x", 1)} {
		if _, _, err := CodexBaseOf(putRollout(t, root, "2026/12/26", "2026-12-26T16-00-00-"+codexOther, text)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
