package conversations

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	namedID   = "11111111-1111-1111-1111-111111111111"
	unnamedID = "22222222-2222-2222-2222-222222222222"
	absentID  = "33333333-3333-3333-3333-333333333333"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNamesOfClaude(t *testing.T) {
	dir := t.TempDir()
	message := `{"type":"user","cwd":"/w","message":{"role":"user","content":"hello"}}` + "\n"
	title := func(name string) string { return fmt.Sprintf(`{"type":"custom-title","customTitle":%q}`, name) + "\n" }
	path := func(id string) string { return filepath.Join(dir, "projects", "-w", id+".jsonl") }
	put(t, path(namedID), message+title("old")+title("new  name"))
	put(t, path(unnamedID), message+`{"type":"ai-title","aiTitle":"made up"}`+"\n")
	x := New()
	got, err := x.Names(store.HarnessClaude, dir, []string{namedID, unnamedID, absentID})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]harness.Name{namedID: {Text: "new  name", Origin: harness.NameByUser}, unnamedID: {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// The part in the middle of a long file is read after its end, whose title stays the latest.
func TestTheTitleOfTheEndStays(t *testing.T) {
	dir := t.TempDir()
	message := `{"type":"user","cwd":"/w","message":{"role":"user","content":"hello"}}` + "\n"
	filler := strings.Repeat(`{"type":"assistant","message":{"content":"`+strings.Repeat("x", 1000)+`"}}`+"\n", 400)
	put(t, filepath.Join(dir, "projects", "-w", namedID+".jsonl"),
		message+filler+`{"type":"custom-title","customTitle":"old"}`+"\n"+filler+`{"type":"custom-title","customTitle":"new"}`+"\n")
	got, err := New().Names(store.HarnessClaude, dir, []string{namedID})
	if err != nil || got[namedID].Text != "new" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestNamesOfCodex(t *testing.T) {
	dir := t.TempDir()
	rollout := `{"timestamp":"2026-01-02T03:00:00.000Z","type":"session_meta","payload":{"id":"` + namedID + `"}}
{"timestamp":"2026-01-02T03:00:01.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage"}}}
`
	put(t, filepath.Join(dir, "sessions", "2026", "01", "02", "rollout-1-"+namedID+".jsonl"), rollout)
	index := harness.CodexIndex(dir)
	put(t, index, `{"id":"`+namedID+`","thread_name":"Made by Codex","updated_at":"2026-01-02T03:00:03Z"}`+"\n")
	x := New()
	ask := func() map[string]harness.Name {
		got, err := x.Names(store.HarnessCodex, dir, []string{namedID, unnamedID})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := map[string]harness.Name{namedID: {Text: "Made by Codex", Origin: harness.NameUnattributed}, unnamedID: {}}
	if got := ask(); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	f, err := os.OpenFile(index, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, `{"id":%q,"thread_name":"Mine","updated_at":"2026-01-02T03:00:04Z"}`+"\n", namedID)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if got := ask()[namedID]; got != (harness.Name{Text: "Mine", Origin: harness.NameUnattributed}) {
		t.Errorf("%+v", got)
	}
}

// A title seen before a gap can be older than one written in the skipped part.
func TestClaudeNameBeforeAnUnreadGapIsUnknown(t *testing.T) {
	dir := t.TempDir()
	message := `{"type":"user","cwd":"/w","message":{"role":"user","content":"hello"}}` + "\n"
	body := strings.Repeat(`{"type":"assistant","message":{"content":"`+strings.Repeat("x", 1000)+`"}}`+"\n", 2500)
	path := filepath.Join(dir, "projects", "-w", namedID+".jsonl")
	put(t, path, message+`{"type":"custom-title","customTitle":"old"}`+"\n"+body+`{"type":"custom-title","customTitle":"new"}`+"\n"+body+message)
	got, err := New().Names(store.HarnessClaude, dir, []string{namedID})
	if err != nil {
		t.Fatal(err)
	}
	if name, known := got[namedID]; known {
		t.Errorf("treated an old title as current: %+v", name)
	}
}
