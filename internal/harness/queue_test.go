package harness

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func texts(queued []Queued) (out []string) {
	for _, q := range Messages(queued) {
		out = append(out, q.Text)
	}
	return out
}

func TestClaudeQueue(t *testing.T) {
	add := func(text string) string {
		return `{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-26T05:46:33.654Z","content":"` + text + `"}`
	}
	const news = `<task-notification>\n<task-id>x</task-id>`
	for _, tc := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"two", []string{add("a"), add("b")}, []string{"a", "b"}},
		{"taken into the turn", []string{add("a"), add("b"), `{"type":"queue-operation","operation":"remove","content":"a","reason":"absorbed_mid_turn"}`}, []string{"b"}},
		{"starts a turn, before news", []string{add(news), add("a"), add("b"), `{"type":"queue-operation","operation":"dequeue"}`}, []string{"b"}},
		{"only news", []string{add(news)}, nil},
		{"news starts a turn", []string{add(news), `{"type":"queue-operation","operation":"dequeue"}`, add("a")}, []string{"a"}},
		{"taken back", []string{add("a"), add("b"), `{"type":"queue-operation","operation":"popAll","content":"a"}`, `{"type":"queue-operation","operation":"popAll","content":"b"}`}, nil},
		{"a long paste", []string{add(`see <pasted_content id=\"d1\">\nx\ny \n</pasted_content id=\"d1\">`)}, []string{"see x\ny "}},
		{"a long paste taken back", []string{add(`<pasted_content id=\"d1\">\nx\n</pasted_content>`), `{"type":"queue-operation","operation":"popAll","content":"<pasted_content id=\"d1\">\nx\n</pasted_content>"}`}, nil},
		{"lost with its process", []string{add("a"), `{"type":"user","promptSource":"typed","message":{"content":"hi"}}`}, nil},
		{"read before the tail began", []string{`{"type":"queue-operation","operation":"dequeue"}`, `{"type":"queue-operation","operation":"remove","content":"z"}`, `{"type":"assistant"}`, `broken`}, nil},
	} {
		var queued []Queued
		for _, line := range tc.lines {
			queued = QueueOf(store.HarnessClaude).FromLine(queued, []byte(line))
		}
		if got := texts(queued); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The screen is one of a real Codex 0.180.0.
func TestCodexQueue(t *testing.T) {
	raw, err := os.ReadFile("testdata/codex_queue_screen.txt")
	if err != nil {
		t.Fatal(err)
	}
	queued := QueueOf(store.HarnessCodex).FromScreen(strings.Split(string(raw), "\n"))
	var whole []string
	for _, q := range queued {
		if q.Whole {
			whole = append(whole, q.Text)
		}
	}
	if len(queued) != 7 || !reflect.DeepEqual(whole, []string{"X1", "X2", "X3", "X4"}) {
		t.Fatalf("%d queued, whole %q", len(queued), whole)
	}
	if queued[1].Text != "M1: say plum and fig" || !strings.HasSuffix(queued[2].Text, "word …") {
		t.Errorf("rows: %q, %q", queued[1].Text, queued[2].Text)
	}
	if got := QueueOf(store.HarnessCodex).FromScreen([]string{"• done", "", "› "}); got != nil {
		t.Errorf("no list: %v", got)
	}
}

// So does the real Codex show messages with empty lines: the first has three paragraphs.
func TestCodexQueueWithEmptyLines(t *testing.T) {
	raw, err := os.ReadFile("testdata/codex_queue_empty_lines.txt")
	if err != nil {
		t.Fatal(err)
	}
	queued := QueueOf(store.HarnessCodex).FromScreen(strings.Split(string(raw), "\n"))
	want := []string{"First paragraph.\n\nSecond paragraph after an empty line. …", "A one-line message", "Top\n\nBottom"}
	if got := texts(queued); !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestClaudeTakenBack(t *testing.T) {
	for line, want := range map[string]string{
		`{"type":"queue-operation","operation":"popAll","content":"<pasted_content id=\"d1\">\nx\n</pasted_content>"}`: "x",
		`{"type":"queue-operation","operation":"remove","content":"a"}`:                                                "",
		`{"type":"user","operation":"popAll"}`:                                                                         "",
		`broken`:                                                                                                       "",
	} {
		if got, ok := QueueOf(store.HarnessClaude).TakenBack([]byte(line)); ok != (want != "") || ok && got != want {
			t.Errorf("%s: %q, %t", line, got, ok)
		}
	}
}
