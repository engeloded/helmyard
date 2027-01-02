package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const lostBlock = `{"id":"","kind":"unknown","why":"block"}`

// codexItemLine is a line of Codex that says an item is complete.
func codexItemLine(body string) string {
	return `{"type":"event_msg","payload":{"type":"item_completed","item":` + body + `}}`
}

func TestNewsOfOtherAgentsThatIsNotKnownIsSaidToBeThere(t *testing.T) {
	const doneTh = `{"id":"","kind":"tool","result":{"task":"th","status":"done"}}`
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"a renamed tool", codexItemLine(`{"type":"CollabAgentToolCall","id":"s","tool":"start_agent","prompt":"Look","receiver_thread_ids":["th"]}`), lostBlock, ""},
		{"beside one that is done", codexItemLine(`{"type":"CollabAgentToolCall","id":"s","tool":"await","agents_states":{"th":{"completed":"x"}}}`), doneTh + lostBlock, ""},
		{"no tool", codexItemLine(`{"type":"CollabAgentToolCall","id":"s","receiver_thread_ids":["th"]}`), lostShape, ""},
		{"a tool that shows nothing", codexItemLine(`{"type":"CollabAgentToolCall","id":"s","tool":"send_input","receiver_thread_ids":["th"]}`), "", ""},
		{"a new kind of activity", codexItemLine(`{"type":"SubAgentActivity","id":"s","kind":"launched","agent_thread_id":"th"}`), lostBlock, ""},
		{"no kind", codexItemLine(`{"type":"SubAgentActivity","id":"s","agent_thread_id":"th"}`), lostShape, ""},
		{"a kind that shows nothing", codexItemLine(`{"type":"SubAgentActivity","id":"s","kind":"interacted","agent_thread_id":"th"}`), "", ""},
	})
}

func TestWhatAnMCPServerGaveBackDoesNotVanish(t *testing.T) {
	call := func(result string) string {
		return codexItemLine(`{"type":"McpToolCall","id":"m","server":"board","tool":"read","status":"completed","result":` + result + `}`)
	}
	row := func(result string) string {
		return `{"id":"","kind":"tool","tool":{"id":"m","verb":"other","target":"board: read"},"result":{"for":"m","status":"done"` + result + `}}`
	}
	const words = `,"output":"ok","lines":1`
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"a plain text", call(`"ok"`), row(words), TurnRunning},
		{"a text as content", call(`{"content":"ok"}`), row(words), TurnRunning},
		{"a photo", call(`{"content":[{"type":"image","data":"AAAA","mimeType":"image/png"}]}`), row(""), TurnRunning},
		{"a photo of another kind", call(`{"content":[{"type":"image","data":"AAAA","mimeType":"image/tiff"}]}`), row("") + lostShape, TurnRunning},
		{"a block that is not known", call(`{"content":[{"type":"text","text":"ok"},{"type":"hologram"}]}`), row(words) + lostBlock, TurnRunning},
		{"a text that is no text", call(`{"content":[{"type":"text","text":5}]}`), row("") + lostShape, TurnRunning},
		{"only structured content", call(`{"content":[],"structuredContent":{"a":1}}`), row("") + lostShape, TurnRunning},
		{"no content", call(`{"output":"ok"}`), row("") + lostShape, TurnRunning},
		{"a number", call(`5`), row("") + lostShape, TurnRunning},
		{"nothing", call(`{"content":[]}`), row(""), TurnRunning},
		{"no result", call(`null`), row(""), TurnRunning},
	})
	p := parseCodex([]byte(call(`{"content":[{"type":"image","data":"AAAA","mimeType":"image/png"}]}`)))
	if len(p.entries) != 1 || len(p.entries[0].photos) != 1 {
		t.Errorf("the photo is not kept: %+v", p.entries)
	}
}

func TestAnExitCodeOfAnotherTypeIsNoSuccess(t *testing.T) {
	command := func(exit string) string {
		return codexItemLine(`{"type":"CommandExecution","id":"c","command":["x"],"status":"completed","aggregated_output":"a","exit_code":` + exit + `}`)
	}
	row := func(status string) string {
		return `{"id":"","kind":"tool","tool":{"id":"c","verb":"run","target":"x"},"result":{"for":"c","status":"` + status + `","output":"a","lines":1}}`
	}
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"as a text", command(`"1"`), row("failed"), ""},
		{"a success as a text", command(`"0"`), row("done"), ""},
		{"unreadable", command(`{"code":1}`), row("done") + lostShape, ""},
		{"none", command(`null`), row("done"), ""},
	})
}

func TestWhatAClaudeResultCannotShowIsSaidToBeThere(t *testing.T) {
	result := func(outcome, content string) string {
		return `{"type":"user","toolUseResult":` + outcome + `,"message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":` + content + `}]}}`
	}
	row := func(rest string) string {
		return `{"id":"","kind":"tool","result":{"for":"t1","status":"done"` + rest + `}}`
	}
	const words = `,"output":"ok","lines":1`
	checkLines(t, runtime.TranscriptFormatClaude, []lineCase{
		{"a block that is not known", result(`null`, `[{"type":"text","text":"ok"},{"type":"hologram"}]`), row(words) + lostBlock, TurnRunning},
		{"a photo by address", result(`null`, `[{"type":"image","source":{"type":"url"}}]`), row("") + lostShape, TurnRunning},
		{"a tool that was looked up", result(`null`, `[{"type":"tool_reference","tool_name":"x"}]`), row(""), TurnRunning},
		{"an output of another type", result(`{"stdout":5,"stderr":"warn"}`, `"all of it"`), row(`,"output":"all of it","lines":1`), TurnRunning},
		{"and nothing told", result(`{"stdout":5,"stderr":"warn"}`, `[]`), row(`,"output":"warn","lines":1`) + lostShape, TurnRunning},
		{"errors of another type", result(`{"stdout":"ok","stderr":5}`, `[]`), row(words) + lostShape, TurnRunning},
	})
}

func TestWhatTheUserSaidBesideAResultShows(t *testing.T) {
	line := func(text string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"},` + text + `]}}`
	}
	const done = `{"id":"","kind":"tool","result":{"for":"t1","status":"done","output":"ok","lines":1}}`
	checkLines(t, runtime.TranscriptFormatClaude, []lineCase{
		{"words", line(`{"type":"text","text":"Also this"}`), done + `{"id":"","kind":"user","text":"Also this","beside":true}`, TurnRunning},
		{"a reminder for Claude", line(`{"type":"text","text":"<system-reminder>x</system-reminder>"}`), done, TurnRunning},
		{"a stop", line(`{"type":"text","text":"[Request interrupted by user for tool use]"}`), done + `{"id":"","kind":"interrupted"}`, TurnEnded},
		{"a block that is not known", line(`{"type":"hologram"}`), done + lostBlock, TurnRunning},
	})
}

// Only the first entry of a line is a message that the agent can go back to.
func TestWordsBesideAResultAreNotEdited(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.jsonl")
	line := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"},{"type":"text","text":"Also this"}]}}` +
		"\n" + `{"type":"user","message":{"content":"Later"}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	file := File{ID: "c", Path: path, Format: runtime.TranscriptFormatClaude}
	page, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Entries {
		if e.Text != "Also this" {
			continue
		}
		if got, err := MessagesFrom(file, page.Conversation, e.ID); err == nil {
			t.Errorf("messages from it: %+v", got)
		}
		return
	}
	t.Fatalf("not shown: %+v", page.Entries)
}

func TestANewEventWithoutAnItemIsNotedOnce(t *testing.T) {
	got := whatIsLogged(t, func() {
		for range 2 {
			parseCodex([]byte(`{"type":"event_msg","payload":{"type":"brand_new_event","text":"the words"}}`))
			parseCodex([]byte(`{"type":"event_msg","payload":{"type":"token_count"}}`))
			parseCodex([]byte(`{"type":"event_msg","payload":{"type":"agent_message","message":"the words"}}`))
		}
	})
	if strings.Count(got, "brand_new_event") != 1 || strings.Contains(got, "token_count") ||
		strings.Contains(got, "agent_message") || strings.Contains(got, "the words") {
		t.Error(got)
	}
}

// A rollout of a subagent starts with a copy of its starter's lines, which the ordinal tells apart.
func TestALineOfASubagentWithoutItsPlaceIsSaidToBeThere(t *testing.T) {
	line := func(ordinal string) []byte {
		return []byte(`{"type":"event_msg"` + ordinal + `,"payload":{"type":"item_completed","item":{"type":"AgentMessage","content":[{"type":"text","text":"Done."}]}}}`)
	}
	parse := parseCodexFrom(3)
	for ordinal, want := range map[string]Kind{`,"ordinal":5`: KindText, ``: KindUnknown, `,"ordinal":"5"`: KindUnknown, `,"ordinal":2`: ""} {
		got := Kind("")
		for _, e := range parse(line(ordinal)).entries {
			got += e.Kind
		}
		if got != want {
			t.Errorf("%q: %q, want %q", ordinal, got, want)
		}
	}
	if p := parse([]byte(`{"type":"session_meta","payload":{}}`)); len(p.entries) != 0 {
		t.Errorf("a line with nothing to show: %+v", p.entries)
	}
}

func TestWhyAnMCPCallFailedShows(t *testing.T) {
	call := func(rest string) string {
		return codexItemLine(`{"type":"McpToolCall","id":"m","server":"board","tool":"read","status":"failed","result":null` + rest + `}`)
	}
	row := func(rest string) string {
		return `{"id":"","kind":"tool","tool":{"id":"m","verb":"other","target":"board: read"},"result":{"for":"m","status":"failed"` + rest + `}}`
	}
	const words = `,"output":"no board","lines":1`
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"a message", call(`,"error":{"message":"no board"}`), row(words), TurnRunning},
		{"a plain text", call(`,"error":"no board"`), row(words), TurnRunning},
		{"another shape", call(`,"error":{"reason":"no board"}`), row("") + lostShape, TurnRunning},
		{"no reason", call(``), row("") + lostShape, TurnRunning},
	})
}

func TestAWebSearchWithoutAQueryForAnotherActionIsNotLost(t *testing.T) {
	search := func(action string) string {
		return codexItemLine(`{"type":"Extension","kind":"web.search","id":"w","query":"","action":` + action + `}`)
	}
	const row = `{"id":"","kind":"tool","tool":{"id":"w","verb":"search","target":""},"result":{"for":"w","status":"done"}}`
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"another action", search(`{"type":"other"}`), row, TurnRunning},
		{"a search", search(`{"type":"search"}`), row + lostShape, TurnRunning},
	})
}

func TestWhatClaudeSaysBesideAResultIsNotATask(t *testing.T) {
	line := func(text string) []byte {
		return []byte(`{"type":"user","isSidechain":true,"message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"},{"type":"text","text":"` + text + `"}]}}`)
	}
	for _, text := range []string{`<fork-boilerplate>\nYou are a fork.\n</fork-boilerplate>\nLook`, `Tool loaded.`} {
		for _, parse := range []parser{parseClaude, parseClaudeSubagent} {
			for _, e := range parse(line(text)).entries {
				if e.Kind != KindTool {
					t.Errorf("%q: shows %s %q", text, e.Kind, e.Text)
				}
			}
		}
	}
}

func TestAnEndOfARawResponseIsForCodexItself(t *testing.T) {
	got := whatIsLogged(t, func() {
		parseCodex([]byte(`{"type":"event_msg","payload":{"type":"raw_response_completed"}}`))
	})
	if strings.Contains(got, "raw_response_completed") {
		t.Error(got)
	}
}
