package newestagents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

// expected is what Chat has to show of a conversation. A line whose shape changed can be left out
// without a word, so it is not enough that nothing is unknown.
type expected struct {
	prompts []string
	words   []string
	// ran is a command and what it printed, and edited the end of the path of a changed file.
	ran, printed, edited string
	mode                 string
	turns                int
}

// problemsOf reads a conversation as Chat does, and says what it cannot show.
func problemsOf(path string, format harness.TranscriptFormat, want expected) (problems []string, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	page, err := chat.Latest(chat.File{ID: "newest", Path: path, Format: format})
	if err != nil {
		return nil, err
	}
	say := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	var prompts, words []string
	turns := 0
	changed := false
	var calls, results []chat.Entry
	for _, e := range page.Entries {
		switch e.Kind {
		case chat.KindUnknown, chat.KindSkipped:
			say("Chat has %q for the line %s", e.Kind, shapeAt(raw, e.ID))
		case chat.KindUser:
			prompts = append(prompts, e.Text)
		case chat.KindText:
			words = append(words, e.Text)
		case chat.KindFinished:
			turns++
		}
		if e.Tool != nil {
			calls = append(calls, e)
		}
		if e.Result != nil {
			results = append(results, e)
			changed = changed || slices.ContainsFunc(e.Result.Changes, func(c chat.Change) bool { return c.Added > 0 })
		}
	}
	if !slices.Equal(prompts, want.prompts) {
		say("the user's messages are %q, not %q", prompts, want.prompts)
	}
	for _, text := range want.words {
		if !slices.Contains(words, text) {
			say("the agent's words %q are missing", text)
		}
	}
	if want.ran != "" && !slices.ContainsFunc(calls, func(call chat.Entry) bool {
		return call.Tool.Verb == chat.VerbRun && strings.Contains(call.Tool.Target+call.Tool.Input, want.ran) &&
			slices.ContainsFunc(results, func(r chat.Entry) bool {
				return r.Result.For == call.Tool.ID && r.Result.Status == chat.StatusDone && strings.Contains(r.Result.Output, want.printed)
			})
	}) {
		say("the command %q with its output is missing", want.ran)
	}
	if want.edited != "" && !(changed && slices.ContainsFunc(calls, func(call chat.Entry) bool {
		return call.Tool.Verb == chat.VerbEdit && strings.HasSuffix(call.Tool.Target, want.edited)
	})) {
		say("the change of %q is missing", want.edited)
	}
	if turns != want.turns || page.Turn != chat.TurnEnded {
		say("%d turns finished and the last is %q, not %d finished", turns, page.Turn, want.turns)
	}
	if _, ended, err := harness.TurnEnd(path); err != nil || !ended {
		say("the end of the turn is not seen: %v", err)
	}
	if s := page.Setup; s == nil || s.Model == "" || s.Context == nil || s.Context.Tokens == 0 {
		say("the model or the size of the conversation is missing")
	} else if s.Mode != want.mode {
		say("the mode is %q, not %q", s.Mode, want.mode)
	}
	return problems, nil
}

// notes collects what Chat logs of types of lines that it does not know, each of which it names once
// for a process.
type notes struct{ bytes.Buffer }

func collectNotes(t *testing.T) *notes {
	n := &notes{}
	log.SetOutput(n)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return n
}

func (n *notes) problems() (out []string) {
	for line := range strings.Lines(n.String()) {
		if strings.Contains(line, "which Chat does not know") {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

// shapeAt is the shape of the line that an entry stands for: its names and types, from which test
// data is made up, and none of its text.
func shapeAt(raw []byte, entry string) string {
	at, _, _ := strings.Cut(entry, ".")
	offset, err := strconv.Atoi(at)
	if err != nil || offset < 0 || offset >= len(raw) {
		return "at " + entry
	}
	line, _, _ := bytes.Cut(raw[offset:], []byte("\n"))
	var value any
	if json.Unmarshal(line, &value) != nil {
		return "that is not JSON"
	}
	shape, err := json.Marshal(shapeOf("", value))
	if err != nil {
		return err.Error()
	}
	return string(shape)
}

func shapeOf(key string, value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, inner := range v {
			out[k] = shapeOf(k, inner)
		}
		return out
	case []any:
		out := []any{}
		for _, inner := range v[:min(len(v), 5)] {
			out = append(out, shapeOf("", inner))
		}
		return out
	case string:
		if slices.Contains([]string{"type", "subtype", "kind", "status"}, key) && len(v) <= 40 {
			return v
		}
		return "string"
	case nil:
		return nil
	}
	return strings.TrimSuffix(fmt.Sprintf("%T", value), "64")
}

func TestAConversationThatChatCannotReadIsNoticed(t *testing.T) {
	const (
		prompt   = `{"type":"user","timestamp":"2026-01-01T12:00:00Z","permissionMode":"default","message":{"content":"Do it"}}` + "\n"
		call     = `{"type":"assistant","timestamp":"2026-01-01T12:00:01Z","message":{"model":"claude-opus-5-6","stop_reason":"tool_use","usage":{"input_tokens":9},"content":[{"type":"tool_use","id":"c1","name":"Bash","input":{"command":"echo hi"}}]}}` + "\n"
		result   = `{"type":"user","timestamp":"2026-01-01T12:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"hi"}]}}` + "\n"
		answer   = `{"type":"assistant","timestamp":"2026-01-01T12:00:03Z","message":{"model":"claude-opus-5-6","stop_reason":"end_turn","usage":{"input_tokens":9},"content":[{"type":"text","text":"Done"}]}}` + "\n"
		finished = `{"type":"system","subtype":"turn_duration","timestamp":"2026-01-01T12:00:04Z","durationMs":5}` + "\n"
		odd      = `{"type":"assistant","timestamp":"2026-01-01T12:00:02Z","message":{"stop_reason":"tool_use","content":[{"type":"hologram","text":"secret","size":1}]}}` + "\n"
	)
	want := expected{prompts: []string{"Do it"}, words: []string{"Done"}, ran: "echo hi", printed: "hi", mode: harness.ClaudeMode("default"), turns: 1}
	for _, c := range []struct {
		name, text string
		says       string // "" for no problem
	}{
		{"all is known", prompt + call + result + answer + finished, ""},
		{"an unknown block", prompt + call + result + odd + answer + finished, `{"size":"float","text":"string","type":"hologram"}`},
		{"no output", prompt + call + answer + finished, "echo hi"},
		{"other words", prompt + call + result + strings.Replace(answer, "Done", "Gone", 1) + finished, `"Done" are missing`},
		{"no end", prompt + call + result + answer, "0 turns finished"},
		{"no message of the user", call + result + answer + finished, "the user's messages"},
		{"no model", prompt + strings.ReplaceAll(call+result+answer, `"model"`, `"engine"`) + finished, "the model"},
		{"another mode", strings.Replace(prompt, "default", "plan", 1) + call + result + answer + finished, "the mode is"},
	} {
		path := filepath.Join(t.TempDir(), "c.jsonl")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		problems, err := problemsOf(path, harness.TranscriptFormatClaude, want)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(problems, "\n")
		if (got == "") != (c.says == "") || !strings.Contains(got, c.says) || strings.Contains(got, "secret") {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	want.edited = "made-up.txt"
	path := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(path, []byte(prompt+call+result+answer+finished), 0o600); err != nil {
		t.Fatal(err)
	}
	if problems, err := problemsOf(path, harness.TranscriptFormatClaude, want); err != nil || len(problems) != 1 {
		t.Error("a missing change:", problems, err)
	}
}

func TestANewTypeOfLineIsNoticed(t *testing.T) {
	n := collectNotes(t)
	kind := fmt.Sprintf("newest-%d", time.Now().UnixNano()) // Chat names each once for a process, and this can run again in it
	path := filepath.Join(t.TempDir(), "c.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"`+kind+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := problemsOf(path, harness.TranscriptFormatClaude, expected{}); err != nil {
		t.Fatal(err)
	}
	if got := n.problems(); len(got) != 1 || !strings.Contains(got[0], kind) {
		t.Error(got)
	}
}
