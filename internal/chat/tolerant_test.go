package chat

import (
	"encoding/json"
	"fmt"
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
		{"background work beside it", result(`{"stdout":"","stderr":5,"backgroundTaskId":"b1"}`, ``), `{"id":"","kind":"tool","result":{"for":"t1","task":"b1","status":"running"}}` + lostShape, TurnRunning},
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

// kept is a line with what must stay to be seen of it.
type kept struct {
	line string
	must []string
}

// One change to a line that shows something leaves what it showed, or says that something is there
// that cannot be shown. A row without its words is no better than none.
func TestNoSingleChangeLosesALineQuietly(t *testing.T) {
	claude := func(side bool, rest string) string {
		return fmt.Sprintf(`{"timestamp":"2026-01-01T10:00:00Z","cwd":"/w","uuid":"u","isSidechain":%t,`, side) + rest + `}`
	}
	claudeLines := func(side bool) map[string]kept {
		line := func(rest string, must ...string) kept { return kept{claude(side, rest), must} }
		return map[string]kept{
			"an answer":   line(`"type":"assistant","effort":"high","message":{"model":"m","stop_reason":"end_turn","usage":{"input_tokens":5},"content":[{"type":"text","text":"Done."}]}`, "Done."),
			"a call":      line(`"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}`, `"target":"ls"`),
			"a message":   line(`"type":"user","permissionMode":"plan","message":{"role":"user","content":"Fix it"}`, "Fix it"),
			"with blocks": line(`"type":"user","message":{"content":[{"type":"text","text":"Fix it"}]}`, "Fix it"),
			"a result":    line(`"type":"user","toolUseResult":{"stdout":"out","stderr":"err"},"message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":false,"content":"out\\nerr"}]}`, "out", "err"),
			"told":        line(`"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"out"}]}]}`, "out"),
			"beside":      line(`"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"out"},{"type":"text","text":"Fix it"}]}`, "out", "Fix it"),
			"queued":      line(`"type":"attachment","attachment":{"type":"queued_command","humanTurn":true,"origin":{"kind":"human"},"prompt":"And this"}`, "And this"),
			"a command":   line(`"type":"system","subtype":"local_command","content":"<command-name>/context</command-name>"`, "/context"),
		}
	}
	codexLines := func(ordinal string) map[string]kept {
		item := func(body string, must ...string) kept {
			return kept{`{"timestamp":"2026-01-01T10:00:00Z",` + ordinal + `"type":"event_msg","payload":{"type":"item_completed","item":{"id":"1",` + body + `}}}`, must}
		}
		return map[string]kept{
			"an answer":  item(`"type":"AgentMessage","content":[{"type":"Text","text":"Done."}]`, "Done."),
			"a message":  item(`"type":"UserMessage","content":[{"type":"text","text":"Fix it"}]`, "Fix it"),
			"a command":  item(`"type":"CommandExecution","status":"completed","command":["bash","-lc","ls"],"cwd":"/w","parsed_cmd":[{"type":"unknown","cmd":"ls"}],"aggregated_output":"out","exit_code":0,"duration":{"secs":1,"nanos":0}`, "ls", "out"),
			"a failure":  item(`"type":"CommandExecution","command":["ls"],"aggregated_output":"out","exit_code":1`, "out", "failed"),
			"an edit":    item(`"type":"FileChange","status":"completed","changes":{"/w/a":{"type":"add","content":"x"}}`, "/w/a", "+x"),
			"a plan":     item(`"type":"Plan","text":"Do it"`, "Do it"),
			"an MCP":     item(`"type":"McpToolCall","server":"board","tool":"read","arguments":{},"result":{"content":[{"type":"text","text":"out"}]}`, "board: read", `"output":"out"`),
			"a search":   item(`"type":"Extension","kind":"web.search","query":"go","action":{"url":""}`, `"target":"go"`),
			"an agent":   item(`"type":"CollabAgentToolCall","tool":"spawn_agent","prompt":"Look","receiver_thread_ids":["th"]`, "Look", `"task":"th"`),
			"a subagent": item(`"type":"SubAgentActivity","kind":"started","agent_thread_id":"th","agent_path":"look"`, "look", `"task":"th"`),
		}
	}
	// A field under another name is like one that is not there, which nothing here tells from a call
	// that never had it. The row stays, without these words.
	unnoticed := map[string][]string{
		"a result":  {".toolUseResult.stderr renamed"},
		"told":      {".message.content[].content renamed"},
		"beside":    {".message.content[].content renamed"},
		"a command": {".payload.item.aggregated_output renamed"},
		"a failure": {".payload.item.aggregated_output renamed", ".payload.item.exit_code renamed"},
		"an MCP":    {".payload.item.result renamed"},
	}
	// Both agents also write some content as a plain text, which shows as what it says.
	asText := []string{".message.content as text", ".payload.item.result as text", ".payload.item.result.content as text"}
	for name, of := range map[string]struct {
		parse parser
		lines map[string]kept
		// as is the mark by which the line is of another agent than the one it is read for.
		as string
	}{
		"Claude":            {parseClaude, claudeLines(false), ".isSidechain as bool"},
		"Claude's subagent": {parseClaudeSubagent, claudeLines(true), ".isSidechain as bool"},
		"Codex":             {parseCodex, codexLines(""), ""},
		"Codex's subagent":  {parseCodexFrom(3), codexLines(`"ordinal":5,`), ""},
	} {
		for what, k := range of.lines {
			got := shown(t, of.parse, k.line)
			if strings.Contains(got, `"unknown"`) || !holdsAll(got, k.must) {
				t.Fatalf("%s, %s: shows %q before any change", name, what, got)
			}
			for change, line := range changed(t, k.line) {
				got := shown(t, of.parse, line)
				if strings.Contains(got, `"unknown"`) || holdsAll(got, k.must) ||
					change == of.as || slices.Contains(unnoticed[what], change) || slices.Contains(asText, change) {
					continue
				}
				t.Errorf("%s, %s: %s leaves only %q", name, what, change, got)
			}
		}
	}
}

func shown(t *testing.T, parse parser, line string) string {
	t.Helper()
	out := ""
	for _, e := range parse([]byte(line)).entries {
		e.At = nil
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		out += string(b)
	}
	return out
}

func holdsAll(s string, words []string) bool {
	return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(s, word) })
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
