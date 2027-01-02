package chat

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"regexp"
	"strings"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/pullurl"
)

type CreatedPullRequest struct {
	URL       string
	Ambiguous bool
}

func (p *CreatedPullRequest) add(url string) {
	if url == "" || p.Ambiguous {
		return
	}
	if p.URL != "" && p.URL != url {
		*p = CreatedPullRequest{Ambiguous: true}
		return
	}
	p.URL = url
}

// Advance when detection changes so saved scans can check the recent transcript again.
const pullScanVersion = 1

// PullScan is a checkpoint in the logical conversation that Chat reads. It holds the URLs and
// hashed call IDs needed to continue matching creation results after reopening a session.
type PullScan struct {
	CreatedPullRequest
	Version    int
	Transcript string
	Offset     int64
	Size       int64
	Discard    bool
	More       bool
	Calls      map[string]pullTool
}

// ReadPullScan searches the bounded tail on the first read, then continues where it stopped.
// Changes to the joined transcript layout, including rewinds, invalidate earlier evidence.
func ReadPullScan(file File, previous PullScan) (PullScan, error) {
	return readPullScan(file, previous, maxPlacesRead)
}

func readPullScan(file File, previous PullScan, window int64) (PullScan, error) {
	f, err := openJoined(file)
	if err != nil {
		return PullScan{}, err
	}
	defer f.Close()
	name := string(file.Format) + ":" + file.ID + ":" + f.name()
	next := previous
	if !next.matches(name, f.size) {
		next = PullScan{Transcript: name, Offset: max(0, f.size-window)}
	}
	recheck := next.Version != pullScanVersion
	next.Version = pullScanVersion
	if next.Ambiguous {
		return next, nil
	}
	if recheck {
		// Recheck the recent tail after a detector change. The same conversation can
		// retain evidence that was already confirmed before that tail.
		next.Offset = min(next.Offset, max(0, f.size-window))
		next.Discard = false
		if next.Offset > 0 {
			var before [1]byte
			if _, err := f.ReadAt(before[:], next.Offset-1); err != nil {
				return PullScan{}, err
			}
			next.Discard = before[0] != '\n'
		}
	}
	if !recheck && next.Size == f.size && !next.More {
		return next, nil
	}

	seen := pullEvidence{CreatedPullRequest: next.CreatedPullRequest, calls: maps.Clone(next.Calls)}
	end := min(f.size, next.Offset+window)
	offset, err := linesFrom(f, next.Offset, end, func(line []byte) {
		if next.Discard {
			next.Discard = false
			return
		}
		seen.line(file.Format, line)
	})
	if err != nil {
		return PullScan{}, err
	}
	if offset == next.Offset && end < f.size {
		// A record longer than the window cannot be read. Discard through its next newline.
		offset, next.Discard = end, true
	}
	next.CreatedPullRequest, next.Calls = seen.CreatedPullRequest, seen.calls
	next.Offset, next.Size, next.More = offset, f.size, end < f.size
	if next.Ambiguous {
		next.Calls, next.More = nil, false
	}
	return next, nil
}

func (s PullScan) matches(name string, size int64) bool {
	return s.Transcript == name && s.Size <= size && 0 <= s.Offset && s.Offset <= size
}

func (p *pullEvidence) line(format harness.TranscriptFormat, line []byte) {
	if p.Ambiguous {
		return
	}
	switch format {
	case harness.TranscriptFormatClaude:
		if bytes.Contains(line, []byte("tool_")) {
			p.claude(line)
		}
	case harness.TranscriptFormatCodex:
		if bytes.Contains(line, []byte("item_completed")) || bytes.Contains(line, []byte("function_call")) {
			p.codex(line)
		}
	}
}

type pullTool int

const (
	pullCLI pullTool = iota + 1
	pullMCP
)

type pullEvidence struct {
	CreatedPullRequest
	calls map[string]pullTool
}

// Keep only pending creation calls and cap that state even for a malformed transcript.
func (p *pullEvidence) called(id string, tool pullTool) {
	if id != "" && tool != 0 && len(p.calls) < 256 {
		if p.calls == nil {
			p.calls = map[string]pullTool{}
		}
		p.calls[callFingerprint(id)] = tool
	}
}

func (p *pullEvidence) result(id string) pullTool {
	if len(p.calls) == 0 {
		return 0
	}
	key := callFingerprint(id)
	tool := p.calls[key]
	delete(p.calls, key)
	if len(p.calls) == 0 {
		p.calls = nil
	}
	return tool
}

func callFingerprint(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (p *pullEvidence) claude(line []byte) {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil || l.IsSidechain || l.IsMeta || l.IsCompactSummary {
		return
	}
	var blocks []claudeBlock
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case l.Type == "assistant" && b.Type == "tool_use":
			t := claudeTool(b, l.Cwd)
			switch {
			case t.Verb == VerbRun && isPullCommand(cmp.Or(t.Input, t.Target)):
				p.called(t.ID, pullCLI)
			case t.Verb == VerbOther && isPullMCP(t.Target):
				p.called(t.ID, pullMCP)
			}
		case l.Type == "user" && b.Type == "tool_result":
			p.claudeResult(l, b, len(blocks) == 1)
		}
	}
}

func (p *pullEvidence) claudeResult(l claudeLine, b claudeBlock, onlyResult bool) {
	tool := p.result(b.ToolUseID)
	if tool == 0 || b.IsError {
		return
	}
	var bash claudeOutcome
	if tool == pullCLI && onlyResult && json.Unmarshal(l.ToolUseResult, &bash) == nil && bash.Stdout.found {
		if bash.BackgroundTaskID == "" {
			p.add(pullurl.Canonical(bash.Stdout.text))
		}
		return
	}
	var output []string
	for _, c := range claudeBlocks(b.Content) {
		if c.Type != "text" {
			continue
		}
		if tool == pullMCP {
			p.mcpOutput([]byte(c.Text))
		} else {
			output = append(output, c.Text)
		}
	}
	if tool == pullCLI {
		p.commandOutput(strings.Join(output, "\n"))
	}
}

func (p *pullEvidence) codex(line []byte) {
	var l pullCodexLine
	if json.Unmarshal(line, &l) != nil {
		return
	}
	switch {
	case l.Type == "event_msg" && l.Payload.Type == "item_completed":
		item := l.Payload.Item
		switch {
		case item.Type == "CommandExecution" && item.Status == "completed" && item.ExitCode != nil && *item.ExitCode == 0 && item.Source != "user_shell":
			if isPullCommand(item.script()) {
				p.commandOutput(item.AggregatedOutput.text)
			}
		case item.Type == "McpToolCall" && item.Status == "completed" && isPullMCP(item.Server+": "+item.Tool):
			p.mcpOutput(item.Result)
		}
	case l.Type == "response_item" && l.Payload.Type == "function_call":
		l.Payload.call(p)
	case l.Type == "response_item" && l.Payload.Type == "function_call_output":
		l.Payload.result(p)
	}
}

type pullCodexLine struct {
	Type    string           `json:"type"`
	Payload pullCodexPayload `json:"payload"`
}

type pullCodexPayload struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	CallID    string `json:"call_id"`
	Arguments string `json:"arguments"`
	Output    words  `json:"output"`
	Item      struct {
		codexItem
		ExitCode *int `json:"exit_code"`
	} `json:"item"`
}

func (l pullCodexPayload) call(p *pullEvidence) {
	if isPullMCP(toolName(l.Name)) {
		p.called(l.CallID, pullMCP)
		return
	}
	if l.Name == "exec_command" || l.Name == "functions.exec_command" {
		var args struct {
			Command string `json:"cmd"`
		}
		if json.Unmarshal([]byte(l.Arguments), &args) == nil && isPullCommand(args.Command) {
			p.called(l.CallID, pullCLI)
		}
	}
}

func (l pullCodexPayload) result(p *pullEvidence) {
	switch p.result(l.CallID) {
	case pullCLI:
		if header := commandHeader.FindStringIndex(l.Output.text); header != nil {
			p.commandOutput(l.Output.text[header[1]:])
		}
	case pullMCP:
		p.mcpOutput([]byte(l.Output.text))
	}
}

var commandHeader = regexp.MustCompile(`^(?:Chunk ID: [a-zA-Z0-9]+\r?\n)?(?:Wall time: [^\r\n]*\r?\n)?Process exited with code 0\r?\n(?:Original token count: [0-9]+\r?\n)?(?:Final output|Output):\r?\n`)

// Require a single literal gh command. Quoted title or body arguments may include
// shell punctuation, while chaining, command substitution and redirections have no evidence here.
var simpleCreate = regexp.MustCompile(`^gh[ \t]+pr[ \t]+create(?:[ \t]+(?:[^\s\x60$;&|<>()#"'\\]+|'[^']*'|"[^"\x60$\\]*")+)*$`)

func isPullCommand(command string) bool {
	command = strings.TrimSpace(command)
	return !strings.Contains(command, "--dry-run") && !strings.Contains(command, "--web") && simpleCreate.MatchString(command)
}

func (p *pullEvidence) commandOutput(output string) {
	if url := pullurl.Canonical(output); url != "" {
		p.add(url)
		return
	}
	// gh may print its creation notice to stderr before the URL on stdout.
	notice, url, _ := strings.Cut(strings.TrimSpace(output), "\n")
	if strings.HasPrefix(notice, "Creating pull request for ") {
		p.add(pullurl.Canonical(url))
	}
}

func isPullMCP(name string) bool {
	switch name {
	case "github: create_pull_request", "plugin_github_github: create_pull_request",
		"codex_apps: github_create_pull_request", "codex_apps: github.create_pull_request":
		return true
	}
	return false
}

// mcpOutput reads structured detail or text blocks containing the result object. A PR's title,
// body, and other prose fields may themselves mention other pull requests.
func (p *pullEvidence) mcpOutput(raw []byte) {
	var result struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &result) != nil || result.IsError {
		return
	}
	p.mcpLink(raw)
	p.mcpLink(result.Structured)
	for _, c := range result.Content {
		if c.Type == "text" {
			p.mcpLink([]byte(c.Text))
		}
	}
}

type pullFields struct {
	HTML    string `json:"html_url"`
	Display string `json:"display_url"`
	URL     string `json:"url"`
}

func (p *pullEvidence) mcpLink(raw []byte) {
	var fields struct {
		pullFields
		PullRequest pullFields `json:"pull_request"`
	}
	if json.Unmarshal(raw, &fields) != nil {
		return
	}
	for _, f := range []pullFields{fields.pullFields, fields.PullRequest} {
		for _, url := range []string{f.HTML, f.Display, f.URL} {
			p.add(pullurl.Canonical(url))
		}
	}
}
