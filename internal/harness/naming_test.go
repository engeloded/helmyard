package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/store"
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
	at := time.Date(2026, 1, 2, 3, 4, 5, 500_000_000, time.UTC)
	want := map[string]CodexName{
		"a": {Text: "first", At: at, First: true},
		"b": {Text: "two ", At: time.Date(2026, 1, 2, 3, 5, 5, 0, time.UTC)},
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("%+v", names)
	}
}

func TestCodexNameOrigin(t *testing.T) {
	asked := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	for what, c := range map[string]struct {
		name  CodexName
		asked time.Time
		want  NameOrigin
	}{
		"made by codex":        {CodexName{"x", asked.Add(time.Second), true}, asked, NameByAgent},
		"at the message":       {CodexName{"x", asked, true}, asked, NameByAgent},
		"too late":             {CodexName{"x", asked.Add(3 * time.Minute), true}, asked, NameByUser},
		"before the message":   {CodexName{"x", asked.Add(-time.Second), true}, asked, NameByUser},
		"before any message":   {CodexName{"x", asked, true}, time.Time{}, NameByUser},
		"a later name of hers": {CodexName{"x", asked.Add(time.Second), false}, asked, NameByUser},
	} {
		if got := c.name.Name(c.asked); got != (Name{"x", c.want}) {
			t.Errorf("%s: %+v", what, got)
		}
	}
}

func TestCodexFirstMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-x.jsonl")
	lines := `{"timestamp":"2026-01-02T03:00:00.000Z","type":"session_meta","payload":{"id":"x"}}
{"timestamp":"2026-01-02T03:00:01.000Z","type":"response_item","payload":{"type":"message","role":"user"}}
{"timestamp":"2026-01-02T03:00:02.000Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage"}}}
{"timestamp":"2026-01-02T03:00:09.000Z","type":"event_msg","payload":{"type":"user_message","message":"again"}}
`
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	at, err := CodexFirstMessage(path)
	if err != nil || !at.Equal(time.Date(2026, 1, 2, 3, 0, 2, 0, time.UTC)) {
		t.Error(at, err)
	}
	if err := os.WriteFile(path, []byte(lines[:strings.Index(lines, "\n")+1]), 0o600); err != nil {
		t.Fatal(err)
	}
	if at, err := CodexFirstMessage(path); err != nil || !at.IsZero() {
		t.Error("no message:", at, err)
	}
}
