package chat

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
)

const (
	pr1        = "https://github.com/example/shop/pull/12"
	pr2        = "https://github.com/example/shop/pull/13"
	bashCreate = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"bash","name":"Bash","input":{"command":"gh pr create --title 'A fix' --body 'Two words'"}}]}}` + "\n"
)

func TestCreatedPullRequest(t *testing.T) {
	claude := harness.TranscriptFormatClaude
	codex := harness.TranscriptFormatCodex
	result := func(id, url string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"` + url + `"}]}}` + "\n"
	}
	codexPair := `{"type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call_1","arguments":"{\"cmd\":\"gh pr create\"}"}}` + "\n" +
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"call_1","output":"Chunk ID: 123abc\nWall time: 0.1 seconds\nProcess exited with code 0\nFinal output:\n` + pr1 + `\n"}}` + "\n"
	for _, tc := range []struct {
		name   string
		format harness.TranscriptFormat
		lines  string
		url    string
		many   bool
	}{
		{"claude", claude, bashCreate + result("bash", pr1), pr1, false},
		{"unmatched", claude, bashCreate + result("other", pr1), "", false},
		{"claude mixed result blocks", claude, bashCreate + `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"bash","content":[{"type":"text","text":"Related pull request:"},{"type":"text","text":"` + pr1 + `"}]}]}}` + "\n", "", false},
		{"claude stdout", claude, bashCreate + `{"type":"user","toolUseResult":{"stdout":"` + pr1 + `","stderr":"notice"},"message":{"content":[{"type":"tool_result","tool_use_id":"bash","content":"notice"}]}}` + "\n", pr1, false},
		{"claude background", claude, bashCreate + `{"type":"user","toolUseResult":{"stdout":"` + pr1 + `","backgroundTaskId":"pending"},"message":{"content":[{"type":"tool_result","tool_use_id":"bash","content":"` + pr1 + `"}]}}` + "\n", "", false},
		{"dry run", claude, strings.Replace(bashCreate, "gh pr create", "gh pr create --dry-run", 1) + result("bash", pr1), "", false},
		{"claude error", claude, bashCreate + `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"bash","is_error":true,"content":"` + pr1 + `"}]}}` + "\n", "", false},
		{"claude partial", claude, bashCreate + result("bash", pr1)[:len(result("bash", pr1))-1], "", false},
		{"mentions", claude, `{"type":"assistant","message":{"content":[{"type":"text","text":"` + pr1 + `"}]}}` + "\n" + bashCreate + result("bash", "Look at "+pr1), "", false},
		{"unrelated output", claude, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"bash","name":"Bash","input":{"command":"gh pr view"}}]}}` + "\n" + result("bash", pr1), "", false},
		{"compound command", claude, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"bash","name":"Bash","input":{"command":"gh pr create || echo bad"}}]}}` + "\n" + result("bash", pr1), "", false},
		{"multiple", claude, bashCreate + result("bash", pr1) + replaceCall(bashCreate, "next") + result("next", pr2), "", true},
		{"deduplicated", claude, bashCreate + result("bash", pr1) + replaceCall(bashCreate, "next") + result("next", pr1), pr1, false},
		{"codex pair", codex, codexPair, pr1, false},
		{"codex pair failed", codex, strings.Replace(codexPair, "code 0", "code 1", 1), "", false},
		{"codex notice", codex, strings.Replace(codexPair, pr1, `Creating pull request for topic into main in example/shop\n`+pr1, 1), pr1, false},
		{"codex command", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"command1","command":["bash","-lc","gh pr create"],"status":"completed","exit_code":0,"aggregated_output":"` + pr1 + `\n"}}}` + "\n", pr1, false},
		{"codex user shell", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"command1","source":"user_shell","command":["gh","pr","create"],"status":"completed","exit_code":0,"aggregated_output":"` + pr1 + `"}}}` + "\n", "", false},
		{"codex MCP", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"mcp1","server":"github","tool":"create_pull_request","status":"completed","result":{"structuredContent":{"html_url":"` + pr1 + `"}}}}}` + "\n", pr1, false},
		{"codex MCP text", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"mcp1","server":"github","tool":"create_pull_request","status":"completed","result":{"content":[{"type":"text","text":"{\"html_url\":\"` + pr1 + `\"}"}]}}}}` + "\n", pr1, false},
		{"codex conflicting MCP fields", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"mcp1","server":"github","tool":"create_pull_request","status":"completed","result":{"structuredContent":{"html_url":"` + pr1 + `","display_url":"` + pr2 + `"}}}}}` + "\n", "", true},
		{"codex failed MCP", codex, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"mcp1","server":"github","tool":"create_pull_request","status":"completed","result":{"isError":true,"structuredContent":{"html_url":"` + pr1 + `"}}}}}` + "\n", "", false},
		{"Claude MCP", claude, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"mcp","name":"mcp__github__create_pull_request","input":{}}]}}` + "\n" +
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"mcp","content":[{"type":"text","text":"{\"html_url\":\"` + pr1 + `\",\"body\":\"` + pr2 + `\"}"}]}]}}` + "\n", pr1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadPullScan(transcriptOf(t, tc.format, tc.lines), PullScan{})
			if err != nil || got.URL != tc.url || got.Ambiguous != tc.many {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func replaceCall(line, id string) string {
	return strings.Replace(line, `"id":"bash"`, `"id":"`+id+`"`, 1)
}

func TestCreatedPullRequestAfterRewind(t *testing.T) {
	const user = `{"type":"user","uuid":"first","parentUuid":null,"message":{"content":"open a pull request"}}` + "\n"
	call := strings.Replace(bashCreate, `"type":"assistant"`, `"type":"assistant","uuid":"run","parentUuid":"first"`, 1)
	const result = `{"type":"user","uuid":"out","parentUuid":"run","message":{"content":[{"type":"tool_result","tool_use_id":"bash","content":"` + pr1 + `"}]}}` + "\n"
	file := transcriptOf(t, harness.TranscriptFormatClaude, user+call+result)
	before, err := ReadPullScan(file, PullScan{})
	if err != nil || before.URL != pr1 {
		t.Fatalf("before rewind: %+v, %v", before, err)
	}
	add(t, file, `{"type":"user","uuid":"other","parentUuid":null,"message":{"content":"continue locally"}}`+"\n")
	if got, err := ReadPullScan(file, before); err != nil || got.CreatedPullRequest != (CreatedPullRequest{}) {
		t.Fatalf("after rewind: %+v, %v", got, err)
	}
}

func TestPullScanKeepsEvidenceAcrossGrowth(t *testing.T) {
	const window = 512
	file := transcriptOf(t, harness.TranscriptFormatClaude, bashCreate)
	var scan PullScan
	read := func() PullScan {
		t.Helper()
		next, err := readPullScan(file, scan, window)
		if err != nil {
			t.Fatal(err)
		}
		scan = next
		return scan
	}
	restart := func() {
		t.Helper()
		saved, err := json.Marshal(scan)
		if err != nil {
			t.Fatal(err)
		}
		scan = PullScan{}
		if err := json.Unmarshal(saved, &scan); err != nil {
			t.Fatal(err)
		}
	}

	initial := read()
	if initial.Offset != int64(len(bashCreate)) || initial.URL != "" {
		t.Fatalf("after the call: %+v", initial)
	}
	if again := read(); !reflect.DeepEqual(initial, again) {
		t.Fatalf("unchanged transcript: %+v, want %+v", again, initial)
	}
	restart()
	result := func(id, url string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"` + url + `"}]}}` + "\n"
	}
	add(t, file, result("bash", pr1))
	if got := read(); got.URL != pr1 {
		t.Fatalf("result after reopening: %+v", got)
	}

	ordinary := `{"type":"assistant","message":{"content":[{"type":"text","text":"continuing"}]}}` + "\n"
	add(t, file, strings.Repeat(ordinary, 12))
	if got := read(); !got.More {
		t.Fatalf("growth should take more than one bounded read: %+v", got)
	}
	restart()
	if got := read(); got.URL != pr1 || got.More {
		t.Fatalf("creation should survive growth beyond the window: %+v", got)
	}
	scan.Version = 0
	if got := read(); got.URL != pr1 || got.More {
		t.Fatalf("rechecking the tail should keep older confirmed evidence: %+v", got)
	}
	add(t, file, replaceCall(bashCreate, "next")+result("next", pr2))
	if got := read(); got.URL != "" || !got.Ambiguous {
		t.Fatalf("later distinct creation should be ambiguous: %+v", got)
	}
}

func TestCodexAppPullRequestRechecksSavedScan(t *testing.T) {
	const created = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"created","server":"codex_apps","tool":"github.create_pull_request","status":"completed","result":{"isError":false,"structuredContent":{"display_url":"` + pr1 + `","url":"` + pr1 + `","body":"See ` + pr2 + `."}}}}}` + "\n"
	const changed = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"updated","server":"codex_apps","tool":"github.update_pull_request","status":"completed","result":{"isError":false,"structuredContent":{"display_url":"` + pr2 + `"}}}}}` + "\n"
	failed := strings.NewReplacer(pr1, pr2, `"isError":false`, `"isError":true`).Replace(created)
	file := transcriptOf(t, harness.TranscriptFormatCodex, created+changed+failed)
	prior, err := ReadPullScan(file, PullScan{})
	if err != nil {
		t.Fatal(err)
	}
	// An earlier detector reached the same offset without recognizing the creation tool.
	prior.Version = 0
	prior.CreatedPullRequest = CreatedPullRequest{}
	got, err := ReadPullScan(file, prior)
	if err != nil || got.URL != pr1 || got.Ambiguous || got.Offset != prior.Offset {
		t.Fatalf("rechecking the saved scan: %+v, %v", got, err)
	}
}

func TestPullScanUpgradeKeepsAmbiguityBoundToTranscript(t *testing.T) {
	const first = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","server":"github","tool":"create_pull_request","status":"completed","result":{"structuredContent":{"url":"` + pr1 + `"}}}}}` + "\n"
	file := transcriptOf(t, harness.TranscriptFormatCodex, first+strings.ReplaceAll(first, pr1, pr2))
	scan, err := ReadPullScan(file, PullScan{})
	if err != nil || !scan.Ambiguous {
		t.Fatalf("expected two distinct creations: %+v, %v", scan, err)
	}
	scan.Version = 0
	scan, err = ReadPullScan(file, scan)
	if err != nil || !scan.Ambiguous {
		t.Fatalf("upgrading should preserve current ambiguity: %+v, %v", scan, err)
	}
	if err := os.Truncate(file.Path, int64(len(first))); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPullScan(file, scan)
	if err != nil || got.Ambiguous || got.URL != pr1 {
		t.Fatalf("truncation should invalidate the old ambiguity: %+v, %v", got, err)
	}
}
