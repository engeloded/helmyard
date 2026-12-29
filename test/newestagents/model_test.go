package newestagents

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// step is a call of a tool that the made-up model asks for. Its id is in every later request of the
// conversation, which is how the model knows how far it is: a request that is sent again gets the
// same answer.
type step struct {
	id, tool string
	// input is an object, or the text that a "custom" tool of Codex takes.
	input any
}

const (
	madeUpThought = "A made-up thought."
	madeUpWords   = "Made-up words before a call."
	madeUpAnswer  = "The made-up answer."
)

// model answers like the API of Claude's or Codex's model, with made-up text.
type model struct {
	*httptest.Server
	mu sync.Mutex
	// steps are the calls that it asks for, one a request, given the names of the tools it was
	// offered. After them it gives its answer.
	steps    func(tools []string) []step
	reports  [][]byte // what the agent reported while it wrote
	problems []string
}

const reportPath = "/report"

func startModel(t *testing.T, steps func(tools []string) []step) *model {
	m := &model{steps: steps}
	m.Server = httptest.NewServer(m)
	t.Cleanup(m.Close)
	return m
}

func (m *model) seen() (reports [][]byte, problems []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.reports), slices.Clone(m.problems)
}

func (m *model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "cut off", http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch path := r.URL.Path; {
	case path == reportPath:
		m.reports = append(m.reports, body)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/messages"):
		m.answer(w, body, claudeEvents)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/responses"):
		m.answer(w, body, codexEvents)
	default: // the agents do without anything else that they ask for
		http.Error(w, "{}", http.StatusNotFound)
	}
}

func (m *model) answer(w http.ResponseWriter, body []byte, events func(model string, next *step, text string) []map[string]any) {
	var ask struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &ask); err != nil {
		m.problems = append(m.problems, "a request to the model is not JSON")
		http.Error(w, "{}", http.StatusBadRequest)
		return
	}
	text, next := `{"title":"Made up"}`, (*step)(nil) // without tools it is asked for a title
	if tools := toolsIn(body); len(tools) > 0 {
		text = madeUpAnswer
		steps := m.steps(tools)
		if at := slices.IndexFunc(steps, func(s step) bool { return !strings.Contains(string(body), s.id) }); at >= 0 {
			next, text = &steps[at], madeUpWords
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range events(ask.Model, next, text) {
		data, err := json.Marshal(event)
		if err != nil {
			m.problems = append(m.problems, err.Error())
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
	}
}

// toolsIn are the names of the tools that a request offers. Codex has them among the messages for
// some models, and in groups.
func toolsIn(body []byte) (names []string) {
	type tool struct {
		Name  string `json:"name"`
		Tools []tool `json:"tools"`
	}
	var ask struct {
		Tools []tool          `json:"tools"`
		Input json.RawMessage `json:"input"`
	}
	_ = json.Unmarshal(body, &ask) // it was read before
	var items []tool
	_ = json.Unmarshal(ask.Input, &items) // Claude has none
	var add func(tools []tool)
	add = func(tools []tool) {
		for _, t := range tools {
			if len(t.Tools) == 0 && t.Name != "" {
				names = append(names, t.Name)
			}
			add(t.Tools)
		}
	}
	add(ask.Tools)
	for _, item := range items {
		add(item.Tools)
	}
	return names
}

type object = map[string]any

func claudeEvents(model string, next *step, text string) []map[string]any {
	stop := "end_turn"
	events := []object{{"type": "message_start", "message": object{"id": "msg_" + idOf(next), "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": object{"input_tokens": 1000, "output_tokens": 1}}}}
	block := func(start object, deltas ...object) {
		index := (len(events) - 1) / 3 // each block has three events
		events = append(events, object{"type": "content_block_start", "index": index, "content_block": start})
		for _, delta := range deltas {
			events = append(events, object{"type": "content_block_delta", "index": index, "delta": delta})
		}
		events = append(events, object{"type": "content_block_stop", "index": index})
	}
	block(object{"type": "text", "text": ""}, object{"type": "text_delta", "text": text})
	if next != nil {
		stop = "tool_use"
		input, _ := json.Marshal(next.input) // of texts
		block(object{"type": "tool_use", "id": next.id, "name": next.tool, "input": object{}}, object{"type": "input_json_delta", "partial_json": string(input)})
	}
	return append(events, object{"type": "message_delta", "delta": object{"stop_reason": stop, "stop_sequence": nil}, "usage": object{"output_tokens": 20}},
		object{"type": "message_stop"})
}

func codexEvents(_ string, next *step, text string) []map[string]any {
	id := idOf(next)
	items := []object{
		{"type": "reasoning", "id": "rs_" + id, "summary": []object{{"type": "summary_text", "text": madeUpThought}}, "encrypted_content": nil},
		{"type": "message", "id": "msg_" + id, "role": "assistant", "content": []object{{"type": "output_text", "text": text}}},
	}
	if next != nil {
		call := object{"type": "custom_tool_call", "id": "ctc_" + id, "call_id": next.id, "name": next.tool, "input": next.input}
		if _, isText := next.input.(string); !isText {
			arguments, _ := json.Marshal(next.input) // of texts
			call = object{"type": "function_call", "id": "fc_" + id, "call_id": next.id, "name": next.tool, "arguments": string(arguments)}
		}
		items = append(items, call)
	}
	events := []object{{"type": "response.created", "response": object{"id": "resp_" + id}}}
	for i, item := range items {
		events = append(events, object{"type": "response.output_item.done", "output_index": i, "item": item})
	}
	return append(events, object{"type": "response.completed", "response": object{"id": "resp_" + id,
		"usage": object{"input_tokens": 1000, "input_tokens_details": nil, "output_tokens": 20, "output_tokens_details": nil, "total_tokens": 1020}}})
}

// idOf keeps the answers apart. The id of the step itself must not be in one.
func idOf(next *step) string {
	if next == nil {
		return "last"
	}
	return "before_" + strings.ReplaceAll(next.id, "_", "")
}

func TestTheModelAsksForEachStepOnce(t *testing.T) {
	m := startModel(t, func(tools []string) []step {
		return []step{{"call_1", tools[0], object{"command": "one"}}, {"call_2", tools[1], "two"}}
	})
	ask := func(path, body string) string {
		t.Helper()
		answer, err := http.Post(m.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		text, err := io.ReadAll(answer.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	for _, c := range []struct{ name, path, body, want, not string }{
		{"Claude's first", "/v1/messages", `{"tools":[{"name":"Bash"},{"name":"Read"}]}`, `"name":"Bash"`, madeUpAnswer},
		{"the second", "/v1/messages", `{"tools":[{"name":"Bash"},{"name":"Read"}],"messages":["call_1"]}`, `"name":"Read"`, `"name":"Bash"`},
		{"the answer", "/v1/messages", `{"tools":[{"name":"Bash"},{"name":"Read"}],"messages":["call_1","call_2"]}`, madeUpAnswer, "tool_use"},
		{"a title", "/v1/messages", `{"tools":[],"messages":[]}`, "Made up", madeUpAnswer},
		{"Codex's first", "/v1/responses", `{"tools":[{"name":"shell"},{"name":"exec"}]}`, `"function_call"`, "custom_tool_call"},
		{"its tools in groups", "/v1/responses", `{"input":[{"type":"additional_tools","tools":[{"name":"all","tools":[{"name":"shell"},{"name":"exec"}]}]},{"id":"call_1"}]}`,
			`"custom_tool_call"`, "function_call"},
	} {
		if got := ask(c.path, c.body); !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	ask(reportPath, "words")
	ask("/v1/messages", "no JSON")
	if reports, problems := m.seen(); len(reports) != 1 || len(problems) != 1 {
		t.Errorf("reports %q, problems %q", reports, problems)
	}
}
