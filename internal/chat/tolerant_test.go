package chat

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const (
	lostShape = `{"id":"","kind":"unknown","why":"shape"}`
	lostType  = `{"id":"","kind":"unknown","why":"type"}`
	lostJSON  = `{"id":"","kind":"unknown","why":"not-json"}`
)

func TestAFieldOfAnotherTypeKeepsTheRestOfAClaudeLine(t *testing.T) {
	const words = `{"id":"","kind":"text","text":"Done."}`
	result := func(outcome, block string) string {
		return `{"type":"user","cwd":"/w","toolUseResult":` + outcome + `,"message":{"content":[{"type":"tool_result","tool_use_id":"t1"` + block + `}]}}`
	}
	checkLines(t, runtime.TranscriptFormatClaude, []lineCase{
		{"a number with a point", `{"type":"assistant","durationMs":1.5,"message":{"stop_reason":"end_turn","content":[{"type":"text","text":"Done."}]}}`, words, TurnEnded},
		{"the use of tokens", `{"type":"assistant","message":{"stop_reason":"end_turn","usage":"few","content":[{"type":"text","text":"Done."}]}}`, words, TurnEnded},
		{"the mark of a subagent", `{"type":"assistant","isSidechain":{},"message":{"stop_reason":"end_turn","content":[{"type":"text","text":"Done."}]}}`, words, TurnEnded},
		{"a subagent's all the same", `{"type":"assistant","isSidechain":true,"durationMs":"1","message":{"content":[{"type":"text","text":"Done."}]}}`, "", ""},
		{"a mark that can hide it", `{"type":"user","isMeta":"yes","message":{"content":"private"}}`, lostShape, ""},
		{"a block beside words", `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"Done."},{"type":"text","text":{"parts":[]}}]}}`, words + lostShape, TurnEnded},
		{"a text that is empty", `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":""}]}}`, "", TurnEnded},
		{"no blocks", `{"type":"assistant","message":{"stop_reason":"end_turn","content":[]}}`, "", TurnEnded},
		{"other content", `{"type":"assistant","message":{"content":{"parts":["x"]}}}`, lostShape, TurnRunning},
		{"content that is missing", `{"type":"user","message":{"body":"x"}}`, lostShape, ""},
		{"a message that is a text", `{"type":"user","message":"x"}`, lostShape, ""},
		{"what was typed meanwhile", `{"type":"attachment","attachment":{"type":"queued_command","humanTurn":"yes","prompt":"And this"}}`, lostShape, ""},
		{"that with another name", `{"type":"attachment","attachment":{"type":"waiting_command","humanTurn":true,"prompt":"And this"}}`, lostType, ""},
		{"an attachment for Claude itself", `{"type":"attachment","attachment":{"type":"hologram","prompt":"x"}}`, "", ""},
		{"a command with another name", `{"type":"system","subtype":"hologram","content":"<command-name>/context</command-name>"}`, lostType, ""},
		{"a system line for Claude itself", `{"type":"system","subtype":"hologram","content":"x"}`, "", ""},
		{"a type that is no text", `{"type":7,"message":{"content":"x"}}`, lostType, ""},
		{"a new type that is hidden", `{"type":"hologram","isMeta":true,"message":{"content":"x"}}`, "", ""},
		{"half a line", `{"type":"assistant","mess`, lostJSON, ""},
		{"an output that is a number", result(`{"stdout":5}`, `,"content":"ok"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"done","output":"ok","lines":1}}`, TurnRunning},
		{"background work beside it", result(`{"stdout":"","stderr":5,"backgroundTaskId":"b1"}`, ``), `{"id":"","kind":"tool","result":{"for":"t1","task":"b1","status":"running"}}`, TurnRunning},
		{"half a diff", result(`{"filePath":"/w/a","structuredPatch":[{"oldStart":"4","lines":["-y"]}]}`, `,"content":"Updated"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"done","output":"Updated","lines":1}}`, TurnRunning},
		{"a result that cannot be read", result(`"x"`, `,"content":{"parts":[]}`), `{"id":"","kind":"tool","result":{"for":"t1","status":"done"}}` + lostShape, TurnRunning},
	})
}

func TestASubagentsLinesShowWithoutTheirMark(t *testing.T) {
	line := func(mark string) string {
		return `{"type":"assistant"` + mark + `,"message":{"content":[{"type":"text","text":"Done."}]}}`
	}
	for mark, want := range map[string]int{`,"isSidechain":true`: 1, ``: 1, `,"isSidechain":"yes"`: 1, `,"isSidechain":false`: 0} {
		if got := len(parseClaudeSubagent([]byte(line(mark))).entries); got != want {
			t.Errorf("%q: %d entries, want %d", mark, got, want)
		}
	}
}

func TestAFieldOfAnotherTypeKeepsTheRestOfACodexLine(t *testing.T) {
	item := func(body string) string {
		return `{"type":"event_msg","payload":{"type":"item_completed","item":` + body + `}}`
	}
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"a duration", item(`{"type":"CommandExecution","id":"1","command":["ls"],"aggregated_output":"a","duration":"1s"}`),
			`{"id":"","kind":"tool","tool":{"id":"1","verb":"run","target":"ls"},"result":{"for":"1","status":"done","output":"a","lines":1}}`, ""},
		{"an output", item(`{"type":"CommandExecution","id":"1","command":["ls"],"aggregated_output":["a"]}`),
			`{"id":"","kind":"tool","tool":{"id":"1","verb":"run","target":"ls"},"result":{"for":"1","status":"done"}}` + lostShape, ""},
		{"content", item(`{"type":"AgentMessage","content":"x"}`), lostShape, TurnRunning},
		{"no content", item(`{"type":"AgentMessage","content":[]}`), "", TurnRunning},
		{"a part beside words", item(`{"type":"UserMessage","content":[{"type":"text","text":"Fix"},{"type":"hologram"}]}`),
			`{"id":"","kind":"user","text":"Fix"}{"id":"","kind":"unknown","why":"block"}`, TurnRunning},
		{"a skill that the text names", item(`{"type":"UserMessage","content":[{"type":"text","text":"$fix"},{"type":"skill","name":"fix"}]}`), `{"id":"","kind":"user","text":"$fix"}`, TurnRunning},
		{"a plan", item(`{"type":"Plan","text":["x"]}`), lostShape, TurnRunning},
		{"an item under another event", `{"type":"event_msg","payload":{"type":"item_done","item":{"type":"AgentMessage"}}}`, lostType, ""},
		{"an item that only began", `{"type":"event_msg","payload":{"type":"item_started","item":{"type":"AgentMessage"}}}`, "", ""},
		{"an event without a type", `{"type":"event_msg","payload":{"kind":"x"}}`, lostShape, ""},
		{"an event for Codex itself", `{"type":"event_msg","payload":{"type":"hologram","text":"x"}}`, "", ""},
		{"a line of a new type that has words", `{"type":"hologram","payload":{"text":"x"}}`, lostType, ""},
		{"a line of a new type without", `{"type":"hologram","payload":{"count":3}}`, "", ""},
		{"half a line", `{"type":"event_msg","payl`, lostJSON, ""},
		{"a list", `[1]`, lostShape, ""},
	})
}

// changed gives the line with each of its fields once under another name and once with each value
// of another type, by what was done to it.
func changed(t *testing.T, line string) map[string]string {
	t.Helper()
	var root any
	if err := json.Unmarshal([]byte(line), &root); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	keep := func(what string) {
		raw, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		out[what] = string(raw)
	}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch node := node.(type) {
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(node)) {
				was, at := node[key], path+"."+key
				delete(node, key)
				node["new_"+key] = was
				keep(at + " renamed")
				delete(node, "new_"+key)
				for name, value := range map[string]any{"number": 1.5, "text": "zz", "object": map[string]any{"a": 1}, "list": []any{1}, "bool": true} {
					if jsonType(value) != jsonType(was) {
						node[key] = value
						keep(at + " as " + name)
					}
				}
				node[key] = was
				walk(was, at)
			}
		case []any:
			for _, part := range node {
				walk(part, path+"[]")
			}
		}
	}
	walk(root, "")
	return out
}

func jsonType(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "list"
	case string:
		return "text"
	case bool:
		return "bool"
	}
	return "number"
}

// One change to a line that shows something leaves something to see, whatever the change is.
func TestNoSingleChangeLosesALineQuietly(t *testing.T) {
	claude := func(rest string) string {
		return `{"timestamp":"2026-01-01T10:00:00Z","cwd":"/w","uuid":"u","isSidechain":false,` + rest + `}`
	}
	item := func(body string) string {
		return `{"timestamp":"2026-01-01T10:00:00Z","type":"event_msg","payload":{"type":"item_completed","item":{"id":"1",` + body + `}}}`
	}
	lines := map[runtime.TranscriptFormat]map[string]string{
		runtime.TranscriptFormatClaude: {
			"an answer":   claude(`"type":"assistant","effort":"high","message":{"model":"m","stop_reason":"end_turn","usage":{"input_tokens":5},"content":[{"type":"text","text":"Done."}]}`),
			"a call":      claude(`"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}`),
			"a message":   claude(`"type":"user","permissionMode":"plan","message":{"role":"user","content":"Fix it"}`),
			"with blocks": claude(`"type":"user","message":{"content":[{"type":"text","text":"Fix it"}]}`),
			"a result":    claude(`"type":"user","toolUseResult":{"stdout":"a","stderr":""},"message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":false,"content":"a"}]}`),
			"queued":      claude(`"type":"attachment","attachment":{"type":"queued_command","humanTurn":true,"origin":{"kind":"human"},"prompt":"And this"}`),
			"a command":   claude(`"type":"system","subtype":"local_command","content":"<command-name>/context</command-name>"`),
		},
		runtime.TranscriptFormatCodex: {
			"an answer": item(`"type":"AgentMessage","content":[{"type":"Text","text":"Done."}]`),
			"a message": item(`"type":"UserMessage","content":[{"type":"text","text":"Fix it"}]`),
			"a command": item(`"type":"CommandExecution","status":"completed","command":["bash","-lc","ls"],"cwd":"/w","parsed_cmd":[{"type":"unknown","cmd":"ls"}],"aggregated_output":"a","exit_code":0,"duration":{"secs":1,"nanos":0}`),
			"an edit":   item(`"type":"FileChange","status":"completed","changes":{"/w/a":{"type":"add","content":"x"}}`),
			"a plan":    item(`"type":"Plan","text":"Do it"`),
			"an MCP":    item(`"type":"McpToolCall","server":"board","tool":"read","arguments":{},"result":{"content":[{"text":"x"}]}`),
			"a search":  item(`"type":"Extension","kind":"web.search","query":"go","action":{"url":""}`),
		},
	}
	// This one says that the line is of another agent.
	leftOut := []string{".isSidechain as bool"}
	for format, cases := range lines {
		for name, line := range cases {
			if got, _ := show(t, format, line); got == "" || strings.Contains(got, `"unknown"`) {
				t.Fatalf("%s, %s: shows %q before any change", format, name, got)
			}
			for what, line := range changed(t, line) {
				if got, _ := show(t, format, line); got == "" && !slices.Contains(leftOut, what) {
					t.Errorf("%s, %s: %s leaves nothing to see", format, name, what)
				}
			}
		}
	}
}

func TestTheNameOfANewBlockIsNotedWithoutItsWords(t *testing.T) {
	got := whatIsLogged(t, func() {
		parseClaude([]byte(`{"type":"assistant","message":{"content":[{"type":"new-block","text":"the words"}]}}`))
		parseCodex([]byte(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"NewItem","text":"the words"}}}`))
		parseClaude([]byte(`the words`))
		parseClaude([]byte(`{"type":"assistant","message":{"content":[{"type":"the words"}]}}`))
	})
	if strings.Count(got, "new-block") != 1 || strings.Count(got, "NewItem") != 1 || strings.Contains(got, "the words") {
		t.Error(got)
	}
}
