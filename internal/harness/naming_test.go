package harness

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestClaudeProcessName(t *testing.T) {
	for source, want := range map[string]NameOrigin{"user": NameByUser, "hook": NameByHook, "collision": NameAdjusted, "derived": 0, "": 0, "new": 0} {
		var p ClaudeProcess
		raw, _ := json.Marshal(map[string]string{"name": "My work", "nameSource": source})
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		expected := Name{Text: "My work", Origin: want}
		if want == 0 {
			expected = Name{}
		}
		if got := p.Name(); got != expected {
			t.Errorf("%q: %+v", source, got)
		}
	}
	if got := (ClaudeProcess{NameSource: "user"}).Name(); got != (Name{}) {
		t.Errorf("without a name: %+v", got)
	}
}

func TestSameName(t *testing.T) {
	for _, pair := range [][2]string{{"a b", "a\tb"}, {"a b", "a\u200bb"}, {"a b", "a\u202eb"}, {" x ", "x"}} {
		if !SameName(pair[0], pair[1]) {
			t.Errorf("%q differs", pair)
		}
	}
	for _, pair := range [][2]string{{"a", "b"}, {"ab", "a b"}, {"A", "a"}, {"a  b", "a b"}} {
		if SameName(pair[0], pair[1]) {
			t.Errorf("%q is the same", pair)
		}
	}
}

func TestNamingOf(t *testing.T) {
	claude, codex, shell := NamingOf(store.HarnessClaude), NamingOf(store.HarnessCodex), NamingOf(store.HarnessShell)
	if claude.Set != nil || !claude.WithMessage || claude.AtStart == nil {
		t.Error("claude")
	}
	if codex.Set == nil || codex.WithMessage || codex.AtStart != nil {
		t.Error("codex")
	}
	if shell.Set != nil || shell.WithMessage || shell.AtStart != nil {
		t.Error("shell")
	}
	if got := claude.AtStart("-dash"); !reflect.DeepEqual(got, []string{"--name=-dash"}) {
		t.Errorf("%q", got)
	}
}

func TestCodexSetName(t *testing.T) {
	for _, name := range []string{`"quoted" $(x)`, "-dash /exit", strings.Repeat("🙂", 200)} {
		q := NamingOf(store.HarnessCodex).Set("thread-1", name)
		lines := strings.Split(strings.TrimSpace(q.Input), "\n")
		var sent struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				Name     string `json:"name"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &sent); err != nil {
			t.Fatal(err)
		}
		if sent.ID != 2 || sent.Method != "thread/name/set" || sent.Params.ThreadID != "thread-1" || sent.Params.Name != name {
			t.Errorf("%+v", sent)
		}
		if !reflect.DeepEqual(q.Argv, []string{"codex", "app-server"}) {
			t.Error(q.Argv)
		}
	}
	read := NamingOf(store.HarnessCodex).Set("t", "secret name").Read
	if _, found, err := read([]byte(`{"id":1,"result":{}}`)); found || err != nil {
		t.Error("the answer to another question")
	}
	if _, found, err := read([]byte(`{"id":2,"result":{}}`)); !found || err != nil {
		t.Error("no answer")
	}
	if _, _, err := read([]byte(`{"id":2,"error":{"code":-32600,"message":"bad name secret name"}}`)); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
}

func TestCodexNames(t *testing.T) {
	dir := t.TempDir()
	if names, err := CodexNames(dir); err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
	index := `{"id":"a","thread_name":"first","updated_at":"2026-01-02T03:04:05.5Z"}
{"id":"b","thread_name":"one","updated_at":"2026-01-02T03:04:05Z"}
{"id":"b","thread_name":"two ","updated_at":"2026-01-02T03:05:05Z"}
{"id":"c","thread_name":"cu`
	if err := os.WriteFile(CodexIndex(dir), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := CodexNames(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Name{
		"a": {Text: "first", Origin: NameUnattributed},
		"b": {Text: "two ", Origin: NameUnattributed},
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("%+v", names)
	}
}
