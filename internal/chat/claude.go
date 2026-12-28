package chat

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	runtime "github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/transcript"
)

// claudeLine holds what a line of a Claude transcript can say to a reader of the conversation.
type claudeLine struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	Content          string          `json:"content"` // of a system line
	Timestamp        string          `json:"timestamp"`
	Cwd              string          `json:"cwd"`
	IsMeta           bool            `json:"isMeta"`
	IsSidechain      bool            `json:"isSidechain"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	DurationMs       int64           `json:"durationMs"`
	ToolUseResult    json.RawMessage `json:"toolUseResult"`
	Effort           string          `json:"effort"`
	PermissionMode   string          `json:"permissionMode"`
	Message          struct {
		Model string `json:"model"`
		Usage struct {
			Input       int64 `json:"input_tokens"`
			CacheRead   int64 `json:"cache_read_input_tokens"`
			CacheWrites int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment struct {
		Type      string          `json:"type"`
		Prompt    json.RawMessage `json:"prompt"`
		HumanTurn bool            `json:"humanTurn"`
		Origin    struct {
			Kind string `json:"kind"`
		} `json:"origin"`
	} `json:"attachment"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
	Source    struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

func parseClaude(raw []byte) parsed { return parseClaudeLine(raw, false) }

// parseClaudeSubagent reads the file that a subagent has for itself. All of its lines are marked
// as beside the conversation, which in that of the main agent is somebody else's.
func parseClaudeSubagent(raw []byte) parsed { return parseClaudeLine(raw, true) }

func parseClaudeLine(raw []byte, isSubagent bool) parsed {
	var l claudeLine
	if json.Unmarshal(raw, &l) != nil || l.IsSidechain != isSubagent {
		return parsed{}
	}
	noteLineType("Claude Code", l.Type, claudeLineTypes)
	var out parsed
	switch l.Type {
	case "assistant":
		out = claudeAnswer(l)
	case "user":
		out = claudeInput(l)
	case "system":
		switch l.Subtype {
		case "turn_duration":
			out = parsed{turn: TurnEnded, entries: []Entry{{Kind: KindFinished, Millis: l.DurationMs}}}
		case "local_command":
			out = claudeMessage([]claudeBlock{{Type: "text", Text: l.Content}})
		case "compact_boundary":
			out.entries = []Entry{{Kind: KindCompacted}}
		}
	case "attachment":
		// What was typed while the agent worked is written only here once it has read it.
		if a := l.Attachment; a.Type == "queued_command" {
			if a.HumanTurn || a.Origin.Kind == "human" {
				out = claudeMessage(claudeBlocks(a.Prompt))
			} else {
				out.entries = claudeTaskNews(a.Prompt)
			}
		}
	}
	out.setup = claudeSetup(l)
	out.at = parseTime(l.Timestamp)
	for i := range out.entries {
		out.entries[i].At = out.at
	}
	out.cwd = l.Cwd
	return out
}

// claudeSynthetic stands for the model where Claude itself wrote the answer, such as an error.
const claudeSynthetic = "<synthetic>"

func claudeSetup(l claudeLine) Setup {
	switch {
	case l.Type == "assistant" && l.Message.Model != "" && l.Message.Model != claudeSynthetic:
		name, usage := runtime.ModelName(l.Message.Model), l.Message.Usage
		s := Setup{Setup: runtime.Setup{Model: name, ModelID: l.Message.Model, Effort: l.Effort}}
		if tokens := usage.Input + usage.CacheRead + usage.CacheWrites; tokens > 0 {
			s.Context = &Context{Tokens: tokens, Model: name}
		}
		return s
	case l.Type == "system" && l.Subtype == "compact_boundary":
		return Setup{Context: &Context{}}
	case l.Type == "system" && l.Subtype == "local_command":
		return Setup{Setup: claudeCommandSetup(l.Content)}
	case l.Type == "user":
		var output string
		if json.Unmarshal(l.Message.Content, &output) == nil {
			if set := claudeCommandSetup(output); set != (runtime.Setup{}) {
				return Setup{Setup: set}
			}
		}
		return Setup{Setup: runtime.Setup{Mode: runtime.ClaudeMode(l.PermissionMode)}}
	}
	return Setup{}
}

// claudeCommandSetup is what a command of the user changed, by what Claude answered to it.
func claudeCommandSetup(text string) runtime.Setup {
	if !transcript.ClaudeCommandOutput(text) {
		return runtime.Setup{}
	}
	_, text, _ = strings.Cut(text, ">")
	text, _, _ = strings.Cut(text, "</")
	return runtime.ClaudeCommandSetup(text)
}

func claudeAnswer(l claudeLine) parsed {
	out := parsed{turn: TurnRunning}
	if l.Message.StopReason == "end_turn" || l.Message.StopReason == "stop_sequence" {
		out.turn = TurnEnded
	}
	for _, b := range claudeBlocks(l.Message.Content) {
		switch b.Type {
		case "text":
			if text := strings.TrimSpace(b.Text); text != "" {
				out.entries = append(out.entries, Entry{Kind: KindText, Text: text})
			}
		case "tool_use":
			if plan := claudePlan(b); plan != nil {
				out.entries = append(out.entries, plan...)
				continue
			}
			out.entries = append(out.entries, Entry{Kind: KindTool, Tool: claudeTool(b, l.Cwd)})
		case "thinking", "redacted_thinking":
		default:
			out.entries = append(out.entries, unknownEntry())
		}
	}
	return out
}

func claudeInput(l claudeLine) parsed {
	if l.IsMeta || l.IsCompactSummary {
		return parsed{}
	}
	blocks := claudeBlocks(l.Message.Content)
	if news := claudeTaskNews(l.Message.Content); len(news) > 0 {
		return parsed{turn: TurnRunning, entries: news} // the agent is called again
	}
	var out parsed
	for _, b := range blocks {
		if b.Type == "tool_result" {
			out.turn = TurnRunning
			out.entries = append(out.entries, claudeResult(b, l))
			if said := claudeInstead(b); said != "" {
				out.entries = append(out.entries, Entry{Kind: KindUser, Text: said})
			}
		}
	}
	if out.turn != "" {
		return out
	}
	return claudeMessage(blocks)
}

var (
	reminder    = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	pastedMark  = regexp.MustCompile(`</?pasted_content\b[^>]*>\n?`)
	commandName = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	shellLine   = regexp.MustCompile(`(?s)^<bash-input>(.*)</bash-input>\s*$`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

var (
	shellEnd = regexp.MustCompile(`(?s)^<bash-stdout>(.*?)</bash-stdout><bash-stderr>(.*?)</bash-stderr>\s*$`)
	// keptOutput wraps the start of an output that Claude keeps in a file.
	keptOutput = regexp.MustCompile(`</?persisted-output>\n?`)
	unescaped  = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
)

// claudeNoOutput is what Claude writes for a shell line that printed nothing.
const claudeNoOutput = "(Bash completed with no output)"

// claudeShellEnd is what came of a shell line of the user. Of one that failed Claude has all that
// it printed as errors, and nothing at all as output, which no other has. It does not tell the exit
// code, nor that a failure such as that of grep is one.
func claudeShellEnd(text string) []Entry {
	m := shellEnd.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	r := Result{Status: StatusDone}
	if m[1] == "" {
		r.Status = StatusFailed
	}
	out := strings.TrimPrefix(m[1], claudeNoOutput)
	r.Output = strings.Trim(unescaped.Replace(keptOutput.ReplaceAllString(out+"\n"+m[2], "")), "\n")
	r.Lines = countLines(r.Output)
	return []Entry{{Kind: KindShell, Result: &r}}
}

const interruptedMark = "[Request interrupted by user"

// claudeMessage is what the user wrote, without what Claude wrapped it in.
func claudeMessage(blocks []claudeBlock) parsed {
	var texts []string
	var photos []photo
	shell := false
	var unknown []Entry
	for _, b := range blocks {
		switch {
		case b.Type == "image" && b.Source.Type == "base64":
			photos = append(photos, photo{b.Source.MediaType, b.Source.Data})
		case b.Type != "text":
			unknown = []Entry{unknownEntry()}
		case strings.HasPrefix(b.Text, interruptedMark):
			return parsed{turn: TurnEnded, entries: []Entry{{Kind: KindInterrupted}}}
		case transcript.ClaudeCommandOutput(b.Text):
			out := parsed{turn: TurnEnded} // a command that Claude ran by itself
			if said := transcript.ClaudeCommandPrinted(b.Text); said != "" {
				out.entries = []Entry{{Kind: KindText, Text: said}}
			}
			return out
		case strings.HasPrefix(b.Text, "<bash-stdout>"):
			return parsed{turn: TurnRunning, entries: claudeShellEnd(b.Text)} // Claude answers that
		case shellLine.MatchString(b.Text):
			shell = true
			texts = append(texts, "! "+strings.TrimSpace(shellLine.FindStringSubmatch(b.Text)[1]))
		case transcript.ClaudeCommand(b.Text):
			if name := commandName.FindStringSubmatch(b.Text); name != nil {
				text := "/" + strings.TrimPrefix(strings.TrimSpace(name[1]), "/")
				if args := commandArgs.FindStringSubmatch(b.Text); args != nil {
					text += " " + strings.TrimSpace(args[1])
				}
				texts = append(texts, strings.TrimSpace(text))
			}
		default:
			text := pastedMark.ReplaceAllString(reminder.ReplaceAllString(b.Text, ""), "")
			if text = strings.TrimSpace(text); text != "" {
				texts = append(texts, text)
			}
		}
	}
	if len(texts) == 0 && len(photos) == 0 {
		return parsed{entries: unknown}
	}
	e := input(strings.Join(texts, "\n\n"), photos)
	e.Shell = shell
	return parsed{turn: TurnRunning, entries: append([]Entry{e}, unknown...)}
}

// claudeBlocks reads content, which is a plain text or a list of blocks.
func claudeBlocks(raw json.RawMessage) []claudeBlock {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []claudeBlock{{Type: "text", Text: text}}
	}
	var blocks []claudeBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	return blocks
}

var (
	notification = regexp.MustCompile(`(?s)<task-notification>(.*?)</task-notification>`)
	newsTask     = regexp.MustCompile(`<task-id>([^<]+)</task-id>`)
	newsCall     = regexp.MustCompile(`<tool-use-id>([^<]+)</tool-use-id>`)
	newsStatus   = regexp.MustCompile(`<status>(completed|failed|killed|stopped)</status>`)
)

// claudeTaskNews tells which background tasks ended. Only a text that starts so is one: the
// user or the agent may quote it.
func claudeTaskNews(raw json.RawMessage) []Entry {
	var text string
	if !bytes.Contains(raw, []byte("task-notification")) || json.Unmarshal(raw, &text) != nil ||
		!strings.HasPrefix(strings.TrimSpace(text), "<task-notification>") {
		return nil
	}
	var out []Entry
	for _, block := range notification.FindAllStringSubmatch(text, -1) {
		status := newsStatus.FindStringSubmatch(block[1])
		if status == nil {
			continue
		}
		result := Result{For: firstMatch(newsCall, block[1]), Task: firstMatch(newsTask, block[1]), Status: StatusFailed}
		if status[1] == "completed" {
			result.Status = StatusDone
		}
		out = append(out, Entry{Kind: KindTool, Result: &result})
	}
	return out
}

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// claudePlan reads the call that asks for the approval of a plan, nil for another.
func claudePlan(b claudeBlock) []Entry {
	var in struct {
		Plan string `json:"plan"`
	}
	if b.Name != "ExitPlanMode" || json.Unmarshal(b.Input, &in) != nil {
		return nil
	}
	return planEntries(in.Plan)
}

// claudeRefused starts the result of a tool that the user said no to.
const claudeRefused = "The user doesn't want to proceed with this tool use."

// claudeInstead is what the user wrote in a dialog in place of a yes, "" for nothing.
func claudeInstead(b claudeBlock) string {
	if !b.IsError {
		return ""
	}
	for _, c := range claudeBlocks(b.Content) {
		if !strings.HasPrefix(c.Text, claudeRefused) {
			continue
		}
		if _, said, ok := strings.Cut(c.Text, "the user said:\n"); ok {
			said, _, _ = strings.Cut(said, "\n\nNote: The user's next message may contain")
			return strings.TrimSpace(said)
		}
	}
	return ""
}

func claudeTool(b claudeBlock, cwd string) *Tool {
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Command      string `json:"command"`
		Pattern      string `json:"pattern"`
		Query        string `json:"query"`
		URL          string `json:"url"`
		Description  string `json:"description"`
		Skill        string `json:"skill"`
		Questions    []struct {
			Question    string `json:"question"`
			Header      string `json:"header"`
			MultiSelect bool   `json:"multiSelect"`
			Options     []Option
		} `json:"questions"`
	}
	// An input of another shape leaves the target empty.
	_ = json.Unmarshal(b.Input, &in)
	path := inFolder(cmp.Or(in.FilePath, in.NotebookPath), cwd)
	switch b.Name {
	case "Read":
		return newTool(b.ID, VerbRead, path)
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		return newTool(b.ID, VerbEdit, path)
	case "Bash":
		return newTool(b.ID, VerbRun, in.Command)
	case "Grep", "Glob":
		return newTool(b.ID, VerbSearch, in.Pattern)
	case "WebSearch":
		return newTool(b.ID, VerbSearch, in.Query)
	case "WebFetch":
		return newTool(b.ID, VerbFetch, in.URL)
	case "Agent", "Task":
		return newTool(b.ID, VerbAgent, in.Description)
	case "AskUserQuestion":
		t := newTool(b.ID, VerbAsk, "")
		for _, q := range in.Questions {
			t.Questions = append(t.Questions, Question{Text: q.Question, Header: q.Header, Multi: q.MultiSelect, Options: q.Options[:min(len(q.Options), maxOptions)]})
		}
		return t
	case "Skill":
		return newTool(b.ID, VerbOther, "Skill "+in.Skill)
	}
	return newTool(b.ID, VerbOther, toolName(b.Name))
}

// toolName is the name of a tool, that of an MCP server's with the server.
func toolName(name string) string {
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if server, tool, ok := strings.Cut(rest, "__"); ok {
			return server + ": " + tool
		}
	}
	return name
}

type claudeHunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// claudeOutcome holds the fields of toolUseResult that any tool shown here gives.
type claudeOutcome struct {
	Stdout           *string         `json:"stdout"`
	Stderr           string          `json:"stderr"`
	BackgroundTaskID string          `json:"backgroundTaskId"`
	Status           string          `json:"status"`
	AgentID          string          `json:"agentId"`
	Content          json.RawMessage `json:"content"`
	Type             string          `json:"type"`
	FilePath         string          `json:"filePath"`
	StructuredPatch  []claudeHunk    `json:"structuredPatch"`
	File             *struct {
		NumLines int `json:"numLines"`
	} `json:"file"`
	Answers      map[string]json.RawMessage `json:"answers"`
	BashEditDiff struct {
		Files []struct {
			FilePath string       `json:"filePath"`
			Hunks    []claudeHunk `json:"hunks"`
			Created  bool         `json:"created"`
			Deleted  bool         `json:"deleted"`
		} `json:"files"`
		// Claude keeps the diffs of a few files, and the names of more.
		ChangedFiles []string `json:"changedFiles"`
		CreatedFiles []string `json:"createdFiles"`
		DeletedFiles []string `json:"deletedFiles"`
		MoreFiles    int      `json:"moreFiles"`
	} `json:"bashEditDiff"`
}

func claudeResult(b claudeBlock, l claudeLine) Entry {
	r := Result{For: b.ToolUseID, Status: StatusDone}
	if b.IsError {
		r.Status = StatusFailed
	}
	var out claudeOutcome
	structured := len(l.ToolUseResult) > 0 && l.ToolUseResult[0] == '{' && json.Unmarshal(l.ToolUseResult, &out) == nil
	entry := Entry{Kind: KindTool, Result: &r}
	switch {
	case structured && out.Stdout != nil:
		r.Output = strings.TrimRight(joinOutput(*out.Stdout, out.Stderr), "\n")
		r.Lines = countLines(r.Output)
		r.Changes, r.MoreChanges = claudeChanges(out, l.Cwd)
		if out.BackgroundTaskID != "" {
			r.Task, r.Status = out.BackgroundTaskID, StatusRunning
		}
	case structured && out.File != nil:
		r.Lines = out.File.NumLines
	case structured && out.StructuredPatch != nil && !b.IsError:
		change := newChange(inFolder(out.FilePath, l.Cwd), "", claudeDiff(out.StructuredPatch))
		var content string
		if out.Type == "create" && json.Unmarshal(out.Content, &content) == nil {
			change = newChange(change.Path, ChangeNew, newFileDiff(content))
		}
		if change.Lines > 0 || change.Kind == ChangeNew {
			r.Changes = []Change{change}
		}
	case structured && out.Answers != nil:
		r.Answers = claudeAnswers(out.Answers)
	case structured && out.AgentID != "":
		if r.Task = out.AgentID; out.Status == "async_launched" {
			r.Status = StatusRunning
		}
	default:
		var texts []string
		for _, c := range claudeBlocks(b.Content) {
			switch {
			case c.Type == "text":
				texts = append(texts, c.Text)
			case c.Type == "image" && c.Source.Type == "base64":
				entry.photos = append(entry.photos, photo{c.Source.MediaType, c.Source.Data})
			}
		}
		r.Output = strings.TrimSpace(reminder.ReplaceAllString(strings.Join(texts, "\n"), ""))
		r.Lines = countLines(r.Output)
	}
	return entry
}

// claudeChanges is what a command did to files, and how many more it changed than are named.
func claudeChanges(out claudeOutcome, cwd string) ([]Change, int) {
	diff := out.BashEditDiff
	kindOf := func(path string, created, deleted bool) ChangeKind {
		switch {
		case created || slices.Contains(diff.CreatedFiles, path):
			return ChangeNew
		case deleted || slices.Contains(diff.DeletedFiles, path):
			return ChangeDeleted
		}
		return ""
	}
	var changes []Change
	shown := map[string]bool{}
	for _, f := range diff.Files {
		shown[f.FilePath] = true
		changes = append(changes, newChange(inFolder(f.FilePath, cwd), kindOf(f.FilePath, f.Created, f.Deleted), claudeDiff(f.Hunks)))
	}
	all := len(changes) + diff.MoreFiles
	for _, path := range diff.ChangedFiles {
		if len(changes) >= maxChanges {
			break
		}
		if !shown[path] {
			changes = append(changes, newChange(inFolder(path, cwd), kindOf(path, false, false), ""))
		}
	}
	return changes, max(0, all-len(changes))
}

func joinOutput(stdout, stderr string) string {
	if stdout == "" || stderr == "" {
		return stdout + stderr
	}
	return strings.TrimRight(stdout, "\n") + "\n" + stderr
}

// claudeAnswers sorts by question, since the transcript keeps them without an order. An answer
// is a text, or a list of them.
func claudeAnswers(answers map[string]json.RawMessage) []Answer {
	out := []Answer{}
	for question, raw := range answers {
		var text string
		var several []string
		if json.Unmarshal(raw, &text) != nil && json.Unmarshal(raw, &several) == nil {
			text = strings.Join(several, ", ")
		}
		out = append(out, Answer{Question: question, Answer: text})
	}
	slices.SortFunc(out, func(a, b Answer) int { return strings.Compare(a.Question, b.Question) })
	return out
}

func hunkHeader(oldStart, oldLines, newStart, newLines int) string {
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldStart, oldLines, newStart, newLines)
}

func claudeDiff(hunks []claudeHunk) string {
	var b strings.Builder
	for _, h := range hunks {
		b.WriteString(hunkHeader(h.OldStart, h.OldLines, h.NewStart, h.NewLines))
		for _, line := range h.Lines {
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}
