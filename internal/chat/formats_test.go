package chat

import (
	"encoding/json"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/letter"
)

// show is what a line gives, without its time.
func show(t *testing.T, format runtime.TranscriptFormat, line string) (string, Turn) {
	t.Helper()
	p := parsers[format]([]byte(line))
	out := ""
	for _, e := range p.entries {
		e.At = nil
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		out += string(b)
	}
	return out, p.turn
}

type lineCase struct {
	name, line, want string
	turn             Turn
}

func checkLines(t *testing.T, format runtime.TranscriptFormat, cases []lineCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, turn := show(t, format, c.line)
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if turn != c.turn {
				t.Errorf("turn = %q, want %q", turn, c.turn)
			}
		})
	}
}

func TestClaudeLines(t *testing.T) {
	tool := func(name, input string) string {
		return `{"type":"assistant","cwd":"/w","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"t1","name":"` + name + `","input":` + input + `}]}}`
	}
	result := func(outcome, block string) string {
		return `{"type":"user","cwd":"/w","toolUseResult":` + outcome + `,"message":{"content":[{"type":"tool_result","tool_use_id":"t1"` + block + `}]}}`
	}
	user := func(text string) string { return asked(text) }
	const news = "<task-notification>\\n<task-id>a7</task-id>\\n<tool-use-id>t1</tool-use-id>\\n<status>completed</status>\\n<summary>s</summary>\\n</task-notification>"
	checkLines(t, runtime.TranscriptFormatClaude, []lineCase{
		{"a message", user("Fix <b>it</b>"), `{"id":"","kind":"user","text":"Fix \u003cb\u003eit\u003c/b\u003e"}`, TurnRunning},
		{"a message with a reminder", user("Fix it<system-reminder>secret</system-reminder>"), `{"id":"","kind":"user","text":"Fix it"}`, TurnRunning},
		{"a pasted text", user("Read:\n<pasted_content id=\"1\">\nabc\n</pasted_content>"), `{"id":"","kind":"user","text":"Read:\nabc"}`, TurnRunning},
		{"only a reminder", user("<system-reminder>x</system-reminder>"), "", ""},
		{"a line for the shell", user("<bash-input>echo hi</bash-input>"), `{"id":"","kind":"user","text":"! echo hi","shell":true}`, TurnRunning},
		{"what a line for the shell printed", user("<bash-stdout>a &lt;b&gt; &amp;lt;\nc</bash-stdout><bash-stderr></bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"done","output":"a \u003cb\u003e \u0026lt;\nc","lines":2}}`, TurnRunning},
		{"a line that printed nothing", user("<bash-stdout>(Bash completed with no output)</bash-stdout><bash-stderr></bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"done"}}`, TurnRunning},
		{"a line that left the folder", user("<bash-stdout>(Bash completed with no output)</bash-stdout><bash-stderr>\nShell cwd was reset to /w</bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"done","output":"Shell cwd was reset to /w","lines":1}}`, TurnRunning},
		{"a line that failed", user("<bash-stdout></bash-stdout><bash-stderr>out\nerr\n</bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"failed","output":"out\nerr","lines":2}}`, TurnRunning},
		{"a line that failed and printed nothing", user("<bash-stdout></bash-stdout><bash-stderr></bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"failed"}}`, TurnRunning},
		{"a line with a long output", user("<bash-stdout><persisted-output>\nOutput too large\n</persisted-output></bash-stdout><bash-stderr></bash-stderr>"), `{"id":"","kind":"shell","result":{"status":"done","output":"Output too large","lines":1}}`, TurnRunning},
		{"a slash command", user("<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args>high</command-args>"),
			`{"id":"","kind":"user","text":"/review high"}`, TurnRunning},
		{"what a local command printed", user("<local-command-stdout>ok</local-command-stdout>"), `{"id":"","kind":"text","text":"ok"}`, TurnEnded},
		{"one that printed nothing", user("<local-command-stdout>(no content)</local-command-stdout><local-command-stderr></local-command-stderr>"), "", TurnEnded},
		{"one with lines and a link", `{"type":"system","subtype":"local_command","content":"<local-command-stdout>One: \u001b]8;;https://a.example\u0007a\u001b]8;;\u0007\u001b[2K\nTwo\n\nThree</local-command-stdout>"}`, `{"id":"","kind":"text","text":"One: a  \nTwo  \n\nThree"}`, TurnEnded},
		{"one that draws", `{"type":"system","subtype":"local_command","content":"<local-command-stdout> \u001b[1mContext usage\u001b[22m\n\u001b[38;5;244m⛀ \u001b[39m  Opus 5.6\n            \u001b[38;5;244m⛁\u001b[39m Skills: 3.4k</local-command-stdout>"}`,
			`{"id":"","kind":"text","text":"` + "```" + `\n Context usage\n⛀   Opus 5.6\n            ⛁ Skills: 3.4k\n` + "```" + `"}`, TurnEnded},
		{"one with colours and an error", `{"type":"user","message":{"content":"<local-command-stdout>\u001b[1mok\u001b[0m</local-command-stdout>\n<local-command-stderr>bad</local-command-stderr>"}}`, `{"id":"","kind":"text","text":"ok\n\nbad"}`, TurnEnded},
		{"a command as a line of the system", `{"type":"system","subtype":"local_command","content":"<command-name>/context</command-name>"}`, `{"id":"","kind":"user","text":"/context"}`, TurnRunning},
		{"what it printed", `{"type":"system","subtype":"local_command","content":"<local-command-stdout>42k</local-command-stdout>"}`, `{"id":"","kind":"text","text":"42k"}`, TurnEnded},
		{"meta", `{"type":"user","isMeta":true,"message":{"content":"x"}}`, "", ""},
		{"the summary", `{"type":"user","isCompactSummary":true,"message":{"content":"x"}}`, "", ""},
		{"a subagent", `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"x"}]}}`, "", ""},
		{"stopped", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`, `{"id":"","kind":"interrupted"}`, TurnEnded},
		{"queued by the user", `{"type":"attachment","attachment":{"type":"queued_command","humanTurn":true,"prompt":"And this"}}`, `{"id":"","kind":"user","text":"And this"}`, TurnRunning},
		{"queued by another agent", `{"type":"attachment","attachment":{"type":"queued_command","origin":{"kind":"peer"},"prompt":"psst"}}`, "", ""},
		{"a last answer", `{"type":"assistant","message":{"stop_reason":"end_turn","content":[{"type":"text","text":" Done. "}]}}`, `{"id":"","kind":"text","text":"Done."}`, TurnEnded},
		{"thinking", `{"type":"assistant","message":{"stop_reason":"tool_use","content":[{"type":"thinking","thinking":"hm"}]}}`, "", TurnRunning},
		{"the end", `{"type":"system","subtype":"turn_duration","durationMs":206000}`, `{"id":"","kind":"finished","ms":206000}`, TurnEnded},
		{"compaction", `{"type":"system","subtype":"compact_boundary"}`, `{"id":"","kind":"compacted"}`, ""},
		{"read", tool("Read", `{"file_path":"/w/a/b.go"}`), `{"id":"","kind":"tool","tool":{"id":"t1","verb":"read","target":"a/b.go"}}`, TurnRunning},
		{"a script", tool("Bash", `{"command":"cd x\nmake"}`), `{"id":"","kind":"tool","tool":{"id":"t1","verb":"run","target":"cd x","input":"cd x\nmake"}}`, TurnRunning},
		{"an agent", tool("Agent", `{"description":"Look around","prompt":"long"}`), `{"id":"","kind":"tool","tool":{"id":"t1","verb":"agent","target":"Look around"}}`, TurnRunning},
		{"an MCP tool", tool("mcp__board__task_read", `{}`), `{"id":"","kind":"tool","tool":{"id":"t1","verb":"other","target":"board: task_read"}}`, TurnRunning},
		{"a question", tool("AskUserQuestion", `{"questions":[{"question":"Which?","multiSelect":true,"options":[{"label":"A","description":"a"},{"label":"B"}]}]}`),
			`{"id":"","kind":"tool","tool":{"id":"t1","verb":"ask","target":"","questions":[{"text":"Which?","multi":true,"options":[{"label":"A","description":"a"},{"label":"B"}]}]}}`, TurnRunning},
		{"a plan", tool("ExitPlanMode", `{"plan":"# Do it\n\n1. Now\n","planFilePath":"/h/p.md"}`), `{"id":"","kind":"plan","text":"# Do it\n\n1. Now"}`, TurnRunning},
		{"leaving plan mode without one", tool("ExitPlanMode", `{}`), `{"id":"","kind":"tool","tool":{"id":"t1","verb":"other","target":"ExitPlanMode"}}`, TurnRunning},
		{"what the user wants changed", result(`"Error"`, `,"is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected. To tell you how to proceed, the user said:\nUse SQLite.\n\nNote: The user's next message may contain a correction or preference."`),
			`{"id":"","kind":"tool","result":{"for":"t1","status":"failed","output":"The user doesn't want to proceed with this tool use. The tool use was rejected. To tell you how to proceed, the user said:\nUse SQLite.\n\nNote: The user's next message may contain a correction or preference.","lines":4}}{"id":"","kind":"user","text":"Use SQLite.","beside":true}`, TurnRunning},
		{"a program that prints the same", result(`"Error"`, `,"is_error":true,"content":"x: the user said:\nno"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"failed","output":"x: the user said:\nno","lines":2}}`, TurnRunning},
		{"its answer", result(`{"answers":{"Which?":"A","How?":["x","y"]}}`, ``),
			`{"id":"","kind":"tool","result":{"for":"t1","status":"done","answers":[{"question":"How?","answer":"x, y"},{"question":"Which?","answer":"A"}]}}`, TurnRunning},
		{"output", result(`{"stdout":"a\nb\n","stderr":"c"}`, `,"content":"a"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"done","output":"a\nb\nc","lines":3}}`, TurnRunning},
		{"a failure", result(`"Error: no"`, `,"is_error":true,"content":"no"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"failed","output":"no","lines":1}}`, TurnRunning},
		{"a file that was read", result(`{"type":"text","file":{"filePath":"/w/a","numLines":212,"content":"private"}}`, `,"content":"private"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"done","lines":212}}`, TurnRunning},
		{"an edit", result(`{"filePath":"/w/a","structuredPatch":[{"oldStart":4,"oldLines":2,"newStart":4,"newLines":2,"lines":[" x","-y","+z"]}]}`, ``),
			`{"id":"","kind":"tool","result":{"for":"t1","status":"done","changes":[{"path":"a","added":1,"removed":1,"diff":"@@ -4,2 +4,2 @@\n x\n-y\n+z\n","lines":3}]}}`, TurnRunning},
		{"an edit that failed", result(`{"filePath":"/w/a","structuredPatch":[{"oldStart":4,"oldLines":1,"newStart":4,"newLines":1,"lines":["-y","+z"]}]}`, `,"is_error":true,"content":"no"`), `{"id":"","kind":"tool","result":{"for":"t1","status":"failed","output":"no","lines":1}}`, TurnRunning},
		{"a new file", result(`{"type":"create","content":"x\ny\n","structuredPatch":[]}`, ``),
			`{"id":"","kind":"tool","result":{"for":"t1","status":"done","changes":[{"kind":"new","added":2,"diff":"@@ -0,0 +1,2 @@\n+x\n+y","lines":2}]}}`, TurnRunning},
		{"an edit that changed nothing", result(`{"filePath":"/w/a","structuredPatch":[]}`, ``), `{"id":"","kind":"tool","result":{"for":"t1","status":"done"}}`, TurnRunning},
		{"a command that changed files", result(`{"stdout":"ok","bashEditDiff":{"files":[{"filePath":"/w/a.go","hunks":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":1,"lines":["-x","+y"]}]},{"filePath":"/w/b.go","created":true,"hunks":[{"oldStart":0,"oldLines":0,"newStart":1,"newLines":1,"lines":["+n"]}]}],"moreFiles":3,"changedFiles":["/w/a.go","/w/b.go","/x/c.go","/w/d.go"],"createdFiles":["/w/b.go"],"deletedFiles":["/w/d.go"]}}`, ``),
			`{"id":"","kind":"tool","result":{"for":"t1","status":"done","output":"ok","lines":1,"changes":[{"path":"a.go","added":1,"removed":1,"diff":"@@ -1,1 +1,1 @@\n-x\n+y\n","lines":2},{"path":"b.go","kind":"new","added":1,"diff":"@@ -0,0 +1,1 @@\n+n\n","lines":1},{"path":"/x/c.go"},{"path":"d.go","kind":"deleted"}],"more_changes":1}}`, TurnRunning},
		{"a command whose changes Claude could not tell", result(`{"stdout":"","bashEditDiff":{"files":[],"moreFiles":0,"unavailable":true}}`, ``), `{"id":"","kind":"tool","result":{"for":"t1","status":"done"}}`, TurnRunning},
		{"an agent in the background", result(`{"status":"async_launched","agentId":"a7","isAsync":true}`, `,"content":"x"`), `{"id":"","kind":"tool","result":{"for":"t1","task":"a7","status":"running"}}`, TurnRunning},
		{"an agent that is done", result(`{"status":"completed","agentId":"a7"}`, `,"content":"x"`), `{"id":"","kind":"tool","result":{"for":"t1","task":"a7","status":"done"}}`, TurnRunning},
		{"news of it", `{"type":"user","message":{"content":"` + news + `"}}`, `{"id":"","kind":"tool","result":{"for":"t1","task":"a7","status":"done"}}`, TurnRunning},
		{"news of it while working", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"` + news + `"}}`, `{"id":"","kind":"tool","result":{"for":"t1","task":"a7","status":"done"}}`, ""},
		{"known bookkeeping", `{"type":"file-history-snapshot"}`, "", ""},
		{"a new type", `{"type":"hologram"}`, "", ""},
		{"a list", `[1]`, `{"id":"","kind":"unknown","why":"shape"}`, ""},
	})
}

func TestCodexLines(t *testing.T) {
	item := func(body string) string {
		return `{"type":"event_msg","payload":{"type":"item_completed","item":{` + body + `}}}`
	}
	run := func(parsed string) string {
		return item(`"type":"CommandExecution","id":"c1","cwd":"/w","status":"completed","command":["/bin/bash","-lc","go test ./..."],"parsed_cmd":[` + parsed + `],"aggregated_output":"ok\n","exit_code":0,"duration":{"secs":8,"nanos":400000000}`)
	}
	const ran = `"result":{"for":"c1","status":"done","output":"ok","lines":1,"ms":8400}}`
	checkLines(t, runtime.TranscriptFormatCodex, []lineCase{
		{"a message", item(`"type":"UserMessage","content":[{"type":"text","text":"Hi"},{"type":"local_image","path":"/x/p.png"}]`), `{"id":"","kind":"user","text":"Hi\n\n[Photo p.png]"}`, TurnRunning},
		{"a photo", item(`"type":"UserMessage","content":[{"type":"image","image_url":"data:image/png;base64,aGk="}]`), `{"id":"","kind":"user"}`, TurnRunning},
		{"a pasted photo", item(`"type":"UserMessage","content":[{"type":"local_image","path":"/tmp/codex-clipboard-ZVsziX.png"},{"type":"text","text":"[Image #1] Hi"}]`), `{"id":"","kind":"user","text":"[Photo 1]\n\nHi"}`, TurnRunning},
		{"a skill", item(`"type":"UserMessage","content":[{"type":"text","text":"$review"},{"type":"skill","name":"review","path":"/x/review/SKILL.md"}]`), `{"id":"","kind":"user","text":"$review"}`, TurnRunning},
		{"photos and their marks", item(`"type":"UserMessage","content":[{"type":"text","text":"[Image #1] [Image #2] Hi"},{"type":"local_image","path":"/x/p.png"}]`), `{"id":"","kind":"user","text":"Hi\n\n[Photo p.png]"}`, TurnRunning},
		{"a mark that the user wrote", item(`"type":"UserMessage","content":[{"type":"text","text":"[Image #1] is what it shows"}]`), `{"id":"","kind":"user","text":"[Image #1] is what it shows"}`, TurnRunning},
		{"an answer", item(`"type":"AgentMessage","content":[{"type":"Text","text":"Hello"}]`), `{"id":"","kind":"text","text":"Hello"}`, TurnRunning},
		{"a plan", item(`"type":"Plan","id":"p1","text":"# Do it\n"`), `{"id":"","kind":"plan","text":"# Do it"}`, TurnRunning},
		{"thinking", item(`"type":"Reasoning"`), "", TurnRunning},
		{"a command", run(`{"type":"unknown","cmd":"go test"}`), `{"id":"","kind":"tool","tool":{"id":"c1","verb":"run","target":"go test ./..."},` + ran, ""},
		{"a read", run(`{"type":"read","path":"/w/a.go"}`), `{"id":"","kind":"tool","tool":{"id":"c1","verb":"read","target":"a.go"},` + ran, ""},
		{"a search", run(`{"type":"search","query":"foo"}`), `{"id":"","kind":"tool","tool":{"id":"c1","verb":"search","target":"foo"},` + ran, ""},
		{"a read and more", run(`{"type":"read","path":"a.go"},{"type":"unknown","cmd":"x"}`), `{"id":"","kind":"tool","tool":{"id":"c1","verb":"run","target":"go test ./..."},` + ran, ""},
		{"a shell line of the user", item(`"type":"CommandExecution","source":"user_shell","id":"c1","command":["/bin/bash","-lc","ls\n nope"],"status":"failed","exit_code":2,"aggregated_output":"no\n"`), `{"id":"","kind":"user","text":"! ls\n nope","shell":true}{"id":"","kind":"shell","result":{"status":"failed","output":"no","lines":1,"exit":2}}`, ""},
		{"a shell line that was stopped", item(`"type":"CommandExecution","source":"user_shell","id":"c1","command":["/bin/bash","-lc","sleep 9"],"status":"failed","exit_code":-1,"aggregated_output":"command aborted by user"`), `{"id":"","kind":"user","text":"! sleep 9","shell":true}{"id":"","kind":"shell","result":{"status":"failed","output":"command aborted by user","lines":1}}`, ""},
		{"a failure", item(`"type":"CommandExecution","id":"c1","command":["false"],"status":"failed","exit_code":1`), `{"id":"","kind":"tool","tool":{"id":"c1","verb":"run","target":"false"},"result":{"for":"c1","status":"failed"}}`, ""},
		{"edits", item(`"type":"FileChange","id":"f1","status":"completed","changes":{"b.go":{"type":"add","content":"x\n"},"a.go":{"type":"update","unified_diff":"@@ -1,1 +1,1 @@\n-x\n+y\n"}}`),
			`{"id":"","kind":"tool","tool":{"id":"f1","verb":"edit","target":"a.go, b.go"},"result":{"for":"f1","status":"done","changes":[{"path":"a.go","added":1,"removed":1,"diff":"@@ -1,1 +1,1 @@\n-x\n+y\n","lines":2},{"path":"b.go","kind":"new","added":1,"diff":"@@ -0,0 +1,1 @@\n+x","lines":1}]}}`, TurnRunning},
		{"a deleted and a moved file", item(`"type":"FileChange","id":"f1","status":"completed","changes":{"b.go":{"type":"delete","content":"x\ny\n"},"a.go":{"type":"update","unified_diff":"","move_path":"c.go"}}`),
			`{"id":"","kind":"tool","tool":{"id":"f1","verb":"edit","target":"a.go, b.go"},"result":{"for":"f1","status":"done","changes":[{"path":"a.go → c.go"},{"path":"b.go","kind":"deleted","removed":2,"diff":"@@ -1,2 +0,0 @@\n-x\n-y","lines":2}]}}`, TurnRunning},
		{"edits that failed", item(`"type":"FileChange","id":"f1","status":"failed","stderr":"no\n","changes":{"a.go":{"type":"add","content":"x\n"}}`),
			`{"id":"","kind":"tool","tool":{"id":"f1","verb":"edit","target":"a.go"},"result":{"for":"f1","status":"failed","output":"no","lines":1}}`, TurnRunning},
		{"a web search", item(`"type":"Extension","kind":"web.search","id":"w1","query":"tmux","action":{"type":"search"},"results":[]`),
			`{"id":"","kind":"tool","tool":{"id":"w1","verb":"search","target":"tmux"},"result":{"for":"w1","status":"done"}}`, TurnRunning},
		{"a web page", item(`"type":"Extension","kind":"web.search","id":"w2","query":"","action":{"type":"openPage","url":"https://example.com/a"}`),
			`{"id":"","kind":"tool","tool":{"id":"w2","verb":"fetch","target":"https://example.com/a"},"result":{"for":"w2","status":"done"}}`, TurnRunning},
		{"a viewed image", item(`"type":"ImageView","id":"i1","path":"/w/a.png"`),
			`{"id":"","kind":"tool","tool":{"id":"i1","verb":"read","target":"/w/a.png"},"result":{"for":"i1","status":"done"}}`, TurnRunning},
		{"a pause", item(`"type":"Extension","kind":"clock.sleep","id":"p1","durationMs":5`), "", TurnRunning},
		{"an MCP tool", item(`"type":"McpToolCall","id":"m1","server":"board","tool":"read","status":"completed","result":{"content":[{"type":"text","text":"ok"}]}`),
			`{"id":"","kind":"tool","tool":{"id":"m1","verb":"other","target":"board: read"},"result":{"for":"m1","status":"done","output":"ok","lines":1}}`, TurnRunning},
		{"an agent", item(`"type":"CollabAgentToolCall","id":"s1","tool":"spawn_agent","prompt":"Look","receiver_thread_ids":["th"],"agents_states":{"th":"running"}`),
			`{"id":"","kind":"tool","tool":{"id":"s1","verb":"agent","target":"Look"},"result":{"for":"s1","task":"th","status":"running"}}`, ""},
		{"an agent that is done", item(`"type":"CollabAgentToolCall","id":"s2","tool":"wait","agents_states":{"th":{"completed":"x"},"ti":"running"}`), `{"id":"","kind":"tool","result":{"task":"th","status":"done"}}`, ""},
		{"an agent by itself", item(`"type":"SubAgentActivity","id":"s3","kind":"started","agent_thread_id":"th","agent_path":"look"`),
			`{"id":"","kind":"tool","tool":{"id":"s3","verb":"agent","target":"look"},"result":{"for":"s3","task":"th","status":"running"}}`, ""},
		{"its end", item(`"type":"SubAgentActivity","id":"s4","kind":"completed","agent_thread_id":"th"`), `{"id":"","kind":"tool","result":{"task":"th","status":"done"}}`, ""},
		{"a call", `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"x"}}`, "", TurnRunning},
		{"its output", `{"type":"response_item","payload":{"type":"custom_tool_call_output","output":"aborted by user"}}`, "", ""},
		{"a question", `{"type":"response_item","payload":{"type":"function_call","name":"request_user_input_async","call_id":"q1","arguments":"{\"questions\":[{\"title\":\"Which?\",\"options\":[\"A\",\"B\"]}]}"}}`,
			`{"id":"","kind":"tool","tool":{"id":"q1","verb":"ask","target":"","questions":[{"text":"Which?","options":[{"label":"A"},{"label":"B"}]}],"async":true}}`, TurnRunning},
		{"an answer in its panel", item(`"type":"UserMessage","content":[{"type":"text","text":"<send_user_message_question_reply>\n[{\"answer\":\"B\",\"question\":\"Which?\",\"questionItemId\":\"[\\\"request_user_input_async\\\",\\\"q1\\\",0]\"}]\n</send_user_message_question_reply>"}]`),
			`{"id":"","kind":"tool","result":{"for":"q1","status":"done","answers":[{"question":"Which?","answer":"B"}]}}`, TurnRunning},
		{"compaction", item(`"type":"ContextCompaction"`), `{"id":"","kind":"compacted"}`, TurnRunning},
		{"a start", `{"type":"event_msg","payload":{"type":"task_started"}}`, "", TurnRunning},
		{"the end", `{"type":"event_msg","payload":{"type":"task_complete","duration_ms":1500}}`, `{"id":"","kind":"finished","ms":1500}`, TurnEnded},
		{"stopped", `{"type":"event_msg","payload":{"type":"turn_aborted"}}`, `{"id":"","kind":"interrupted"}`, TurnEnded},
		{"the same again for the provider", `{"type":"response_item","payload":{"type":"message","content":[{"type":"output_text","text":"Hello"}]}}`, "", ""},
		{"a new type", `{"type":"hologram"}`, "", ""},
	})
}

// What another session wrote is not shown as the user's own words.
func TestAMessageOfAnotherSession(t *testing.T) {
	text := letter.Write("ab12", []letter.Message{{Name: "Helper", Session: "s1", Body: "please look"}})
	inJSON, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := json.Marshal("<pasted_content id=\"1\">\n" + text + "\n</pasted_content>")
	if err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]parsed{
		"claude":          parseClaude([]byte(`{"type":"user","message":{"role":"user","content":` + string(inJSON) + `}}`)),
		"claude, a paste": parseClaude([]byte(`{"type":"user","message":{"role":"user","content":` + string(wrapped) + `}}`)),
		"codex":           parseCodex([]byte(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"1","content":[{"type":"text","text":` + string(inJSON) + `}]}}}`)),
	} {
		if len(line.entries) != 1 || line.entries[0].From != "Helper" || line.entries[0].Text != "please look" || line.entries[0].Kind != KindUser {
			t.Errorf("%s: %+v", name, line.entries)
		}
	}
}
