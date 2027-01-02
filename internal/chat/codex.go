package chat

import (
	"cmp"
	"encoding/json"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const codexName = "Codex"

type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string    `json:"type"`
		TurnID     string    `json:"turn_id"`
		Item       codexItem `json:"item"`
		DurationMs int64     `json:"duration_ms"`
		Name       string    `json:"name"`
		CallID     string    `json:"call_id"`
		Cwd        string    `json:"cwd"`
		Arguments  any       `json:"arguments"`
		codexSetting
		Settings codexSetting `json:"thread_settings"`
		Info     struct {
			Last struct {
				Total int64 `json:"total_tokens"`
			} `json:"last_token_usage"`
			Window int64 `json:"model_context_window"`
		} `json:"info"`
	} `json:"payload"`
}

// codexSetting is what Codex runs with, as a turn begins or when the user changes it.
type codexSetting struct {
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	Reasons  string `json:"reasoning_effort"`
	Approval string `json:"approval_policy"`
	Reviewer string `json:"approvals_reviewer"`
	Sandbox  struct {
		Type string `json:"type"`
	} `json:"sandbox_policy"`
	Permissions struct {
		Type  string `json:"type"`
		Files struct {
			Entries []struct {
				Access string `json:"access"`
			} `json:"entries"`
		} `json:"file_system"`
	} `json:"permission_profile"`
	Collaboration struct {
		Mode string `json:"mode"`
	} `json:"collaboration_mode"`
}

type codexContent struct {
	Type     string `json:"type"`
	Text     words  `json:"text"`
	Path     string `json:"path"`
	ImageURL string `json:"image_url"`
}

type codexItem struct {
	Type    string         `json:"type"`
	ID      string         `json:"id"`
	Status  string         `json:"status"`
	Text    string         `json:"text"` // of a plan
	Content []codexContent `json:"content"`

	Source           string         `json:"source"`
	Command          []string       `json:"command"`
	Cwd              string         `json:"cwd"`
	ParsedCmd        []codexCommand `json:"parsed_cmd"`
	AggregatedOutput words          `json:"aggregated_output"`
	ExitCode         exitCode       `json:"exit_code"`
	Duration         struct {
		Secs  int64 `json:"secs"`
		Nanos int64 `json:"nanos"`
	} `json:"duration"`

	Changes map[string]codexFileChange `json:"changes"`
	Stderr  string                     `json:"stderr"`

	Server string `json:"server"`
	Tool   string `json:"tool"`
	Path   string `json:"path"`
	Query  string `json:"query"`
	Action struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"action"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"` // of an MCP call that has no result

	Kind          string                     `json:"kind"`
	Prompt        string                     `json:"prompt"`
	Arguments     json.RawMessage            `json:"arguments"`
	AgentThreadID string                     `json:"agent_thread_id"`
	AgentPath     string                     `json:"agent_path"`
	Receivers     []string                   `json:"receiver_thread_ids"`
	AgentsStates  map[string]json.RawMessage `json:"agents_states"`
}

type codexFileChange struct {
	Type        string `json:"type"`
	Content     words  `json:"content"` // of a file that was added or deleted
	UnifiedDiff words  `json:"unified_diff"`
	MovePath    string `json:"move_path"`
}

type codexCommand struct {
	Type  string `json:"type"`
	Cmd   string `json:"cmd"`
	Path  string `json:"path"`
	Query string `json:"query"`
}

func parseCodex(raw []byte) parsed {
	var l codexLine
	switch ok, _ := decode(raw, &l); {
	case !ok:
		return parsed{entries: []Entry{unknownEntry(UnknownNotJSON)}}
	case !isObject(raw):
		return parsed{entries: []Entry{unknownEntry(UnknownShape)}}
	}
	noteLineType(codexName, l.Type, codexLineTypes)
	l.Payload.Cwd, l.Payload.Item.Cwd = plainFolder(l.Payload.Cwd), plainFolder(l.Payload.Item.Cwd)
	var out parsed
	switch {
	// The other lines of this type say again, in the form of Codex's provider, what an event says.
	case l.Type == "response_item" && (l.Payload.Type == "function_call" || l.Payload.Type == "custom_tool_call"):
		out.turn = TurnRunning
		if l.Payload.Name == "request_user_input_async" {
			out.entries = []Entry{{Kind: KindTool, Tool: codexQuestions(l)}}
		}
	case l.Type == "response_item" && l.Payload.Type == "custom_tool_call_output":
		out.codexToolOutput = l.Payload.CallID != ""
	case l.Type == "event_msg":
		switch l.Payload.Type {
		case "task_started":
			out.turn = TurnRunning
		case "task_complete":
			out = parsed{turn: TurnEnded, entries: []Entry{{Kind: KindFinished, Millis: l.Payload.DurationMs}}}
		case "turn_aborted":
			out = parsed{turn: TurnEnded, entries: []Entry{{Kind: KindInterrupted}}}
		case "item_completed":
			out.entries = codexItemEntries(l.Payload.Item)
			if l.Payload.Item.Type == "UserMessage" && l.Payload.TurnID != "" &&
				slices.ContainsFunc(l.Payload.Item.Content, func(c codexContent) bool { return c.Type == "local_image" }) {
				out.codexPhotos = &codexPhotoEntry{turn: l.Payload.TurnID, item: l.Payload.Item}
			}
			// A command goes on when the user stops the agent, and other agents do too.
			if !slices.Contains([]string{"CommandExecution", "SubAgentActivity", "CollabAgentToolCall"}, l.Payload.Item.Type) {
				out.turn = TurnRunning
			}
		case "": // each event says which it is
			out.entries = []Entry{unknownEntry(UnknownShape)}
		// These come before an item is complete, or say it in the form of Codex's provider.
		case "item_started", "item_updated", "raw_response_item":
		default:
			// Many events are for Codex itself. What is said and done comes as an item.
			if !slices.Contains(codexEventTypes, l.Payload.Type) {
				noteType(codexName, "events", l.Payload.Type)
			}
			if l.Payload.Item.Type != "" {
				out.entries = []Entry{unknownEntry(UnknownType)}
			}
		}
	case !slices.Contains(codexLineTypes, l.Type) && seemsSaid(raw):
		out.entries = []Entry{unknownEntry(UnknownType)}
	}
	out.setup = codexSetup(l)
	out.at = parseTime(l.Timestamp)
	for i := range out.entries {
		out.entries[i].At = out.at
	}
	out.cwd = cmp.Or(l.Payload.Item.Cwd, l.Payload.Cwd)
	return out
}

// plainFolder is the path of a folder that Codex names as a file: address, as it does for a
// command. A path, and an address of another machine, stay as they are. url.Parse would cut a
// name at a "?" or "#".
func plainFolder(s string) string {
	rest, isAddress := strings.CutPrefix(s, "file://")
	if !isAddress {
		return s
	}
	rest = strings.TrimPrefix(rest, "localhost")
	if path, err := url.PathUnescape(rest); err == nil && strings.HasPrefix(path, "/") {
		return path
	}
	return s
}

func codexSetup(l codexLine) Setup {
	switch p := l.Payload; {
	case l.Type == "turn_context":
		return p.setup()
	case l.Type == "event_msg" && p.Type == "thread_settings_applied":
		return p.Settings.setup()
	case l.Type == "event_msg" && p.Type == "token_count" && p.Info.Last.Total > 0:
		context := Context{Tokens: p.Info.Last.Total}
		if p.Info.Window > 0 {
			context.ContextLimit = runtime.CodexContextLimit(p.Info.Window)
		}
		return Setup{Context: &context}
	case l.Type == "compacted", l.Type == "event_msg" && p.Item.Type == "ContextCompaction":
		return Setup{Context: &Context{}}
	}
	return Setup{}
}

func (c codexSetting) setup() Setup {
	if c.Model == "" {
		return Setup{}
	}
	mode := runtime.CodexMode(c.sandbox(), c.Approval, c.Reviewer)
	permissions := mode
	if c.Collaboration.Mode == "plan" {
		mode = "plan mode"
	}
	return Setup{Setup: runtime.Setup{Permissions: permissions, Model: runtime.ModelName(c.Model), ModelID: c.Model, Effort: cmp.Or(c.Effort, c.Reasons), Mode: mode}, window: windowUnsaid}
}

// sandbox is the policy that a turn names, or the one that the permissions come to.
func (c codexSetting) sandbox() string {
	switch {
	case c.Sandbox.Type != "":
		return c.Sandbox.Type
	case c.Permissions.Type == "disabled":
		return "danger-full-access"
	case c.Permissions.Type != "managed":
		return ""
	}
	for _, e := range c.Permissions.Files.Entries {
		if e.Access == "write" {
			return "workspace-write"
		}
	}
	return "read-only"
}

func codexEntries(item codexItem) []Entry {
	switch item.Type {
	case "UserMessage", "AgentMessage":
		return codexMessage(item, nil)
	case "Plan":
		if plan := planEntries(item.Text); plan != nil {
			return plan
		}
		return []Entry{unknownEntry(UnknownShape)}
	case "ContextCompaction":
		return []Entry{{Kind: KindCompacted}}
	case "CommandExecution":
		if item.Source == "user_shell" {
			return codexShellLine(item)
		}
		return item.withLost(Entry{Kind: KindTool, Tool: codexRun(item), Result: codexOutput(item, item.AggregatedOutput.text)})
	case "FileChange":
		return codexEdits(item)
	case "McpToolCall":
		return codexMCP(item)
	case "ImageView":
		return []Entry{{Kind: KindTool, Tool: newTool(item.ID, VerbRead, item.Path), Result: codexOutput(item, "")}}
	case "Extension":
		switch item.Kind {
		case "web.search":
		case "clock.sleep":
			return nil
		default:
			return []Entry{unknownBlock(codexName, item.Kind)}
		}
		tool := newTool(item.ID, VerbSearch, item.Query)
		if item.Action.URL != "" {
			tool = newTool(item.ID, VerbFetch, item.Action.URL)
		}
		return []Entry{{Kind: KindTool, Tool: tool, Result: codexOutput(item, "")}}
	case "CollabAgentToolCall", "SubAgentActivity":
		return codexAgents(item)
	// These say nothing to a reader, or what they say is in an item of its own.
	case "Reasoning", "EnteredReviewMode", "ExitedReviewMode", "FunctionCallOutput", "HookPrompt", "Sleep":
		return nil
	}
	return []Entry{unknownBlock(codexName, item.Type)}
}

// isWithoutTarget says that the item has nothing to work on by its nature: Codex writes a web
// action that it has no name for with an empty query.
func (item codexItem) isWithoutTarget() bool {
	return item.Type == "Extension" && item.Kind == "web.search" && item.Query == "" && item.Action.Type == "other"
}

// codexItemEntries are those of an item, and says where one lacks what it works on.
func codexItemEntries(item codexItem) []Entry {
	if item.isWithoutTarget() {
		return codexEntries(item)
	}
	return withTargets(codexEntries(item))
}

// withLost adds to a command that its output or its exit code is there but cannot be read.
func (item codexItem) withLost(entries ...Entry) []Entry {
	if item.AggregatedOutput.odd || item.ExitCode.odd {
		return append(entries, unknownEntry(UnknownShape))
	}
	return entries
}

func codexMessage(item codexItem, local []photo) []Entry {
	e := Entry{Kind: KindText}
	if item.Type == "UserMessage" {
		e.Kind = KindUser
	}
	var texts []string
	var unknown []Entry
	if item.Content == nil {
		unknown = []Entry{unknownEntry(UnknownShape)}
	}
	files := 0
	for _, c := range item.Content {
		if mediaType, data, ok := strings.Cut(strings.TrimPrefix(c.ImageURL, "data:"), ";base64,"); ok {
			e.photos = append(e.photos, photo{mediaType, data})
		} else if c.Type == "local_image" {
			files++
			if files <= len(local) && local[files-1].mediaType != "" {
				e.photos = append(e.photos, local[files-1])
				continue
			}
			name := filepath.Base(c.Path)
			if c.Path == "" || strings.HasPrefix(name, "codex-clipboard-") { // it was pasted, and has no name of its own
				name = strconv.Itoa(files)
			}
			texts = append(texts, "[Photo "+name+"]")
		} else if text := strings.TrimSpace(c.Text.text); text != "" {
			texts = append(texts, text)
		} else if !c.Text.found && c.Type != "skill" && c.Type != "mention" { // the text names those
			if unknown = []Entry{unknownEntry(UnknownShape)}; !strings.HasSuffix(strings.ToLower(c.Type), "text") {
				unknown = []Entry{unknownBlock(codexName, c.Type)}
			}
		}
	}
	for i := range texts {
		texts[i] = withoutMarks(texts[i], len(e.photos)+files)
	}
	texts = slices.DeleteFunc(texts, func(text string) bool { return text == "" })
	if answers := codexAnswers(strings.Join(texts, "\n")); answers != nil {
		return answers
	}
	if e.Text = strings.Join(texts, "\n\n"); e.Text == "" && len(e.photos) == 0 {
		return unknown
	}
	if e.Kind == KindUser {
		e = input(e.Text, e.photos)
	}
	return append([]Entry{e}, unknown...)
}

func codexRun(item codexItem) *Tool {
	verb, targets := VerbRun, []string{}
	for i, c := range item.ParsedCmd {
		of, target := VerbRun, ""
		switch c.Type {
		case "read":
			of, target = VerbRead, inFolder(c.Path, item.Cwd)
		case "search":
			of, target = VerbSearch, cmp.Or(c.Query, c.Path)
		}
		if i > 0 && of != verb {
			of = VerbRun
		}
		if verb = of; verb == VerbRun {
			break
		}
		targets = append(targets, target)
	}
	if verb != VerbRun {
		return newTool(item.ID, verb, strings.Join(slices.Compact(targets), ", "))
	}
	return newTool(item.ID, VerbRun, item.script())
}

// script is what ran. Codex runs one as `bash -lc <script>`.
func (item codexItem) script() string {
	if n := len(item.Command); n == 3 && strings.HasPrefix(item.Command[1], "-") && strings.HasSuffix(item.Command[1], "c") {
		return item.Command[2]
	}
	return strings.Join(item.Command, " ")
}

// codexShellLine is a shell line of the user with what came of it, which Codex writes down as one.
func codexShellLine(item codexItem) []Entry {
	r := codexOutput(item, item.AggregatedOutput.text)
	r.For, r.Exit = "", max(0, item.ExitCode.code) // a line that was stopped has -1
	return item.withLost(Entry{Kind: KindUser, Text: "! " + strings.TrimSpace(item.script()), Shell: true}, Entry{Kind: KindShell, Result: r})
}

func codexOutput(item codexItem, output string) *Result {
	r := &Result{For: item.ID, Status: StatusDone, Output: strings.TrimRight(output, "\n")}
	r.Lines = countLines(r.Output)
	r.Millis = (time.Duration(item.Duration.Secs)*time.Second + time.Duration(item.Duration.Nanos)).Milliseconds()
	if item.ExitCode.code != 0 || slices.Contains([]string{"failed", "declined"}, strings.ToLower(item.Status)) {
		r.Status = StatusFailed
	}
	return r
}

// codexEdits reads a change of files. One that failed changed nothing.
func codexEdits(item codexItem) []Entry {
	paths := slices.Sorted(maps.Keys(item.Changes))
	r := codexOutput(item, item.Stderr)
	var lost []Entry
	if r.Status == StatusDone {
		r.Output, r.Lines = "", 0
		for _, path := range paths[:min(len(paths), maxChanges)] {
			if !item.Changes[path].isWhole() {
				lost = []Entry{unknownEntry(UnknownShape)}
			}
			r.Changes = append(r.Changes, codexChange(path, item.Changes[path]))
		}
		r.MoreChanges = len(paths) - len(r.Changes)
	}
	return append([]Entry{{Kind: KindTool, Tool: newTool(item.ID, VerbEdit, strings.Join(paths, ", ")), Result: r}}, lost...)
}

// isWhole says that a change has what its type has to say.
func (c codexFileChange) isWhole() bool {
	switch c.Type {
	case "add", "delete":
		return c.Content.found
	}
	return c.UnifiedDiff.found
}

func codexChange(path string, change codexFileChange) Change {
	switch change.Type {
	case "add":
		return newChange(path, ChangeNew, newFileDiff(change.Content.text))
	case "delete":
		return newChange(path, ChangeDeleted, deletedFileDiff(change.Content.text))
	}
	if change.MovePath != "" {
		path += " → " + change.MovePath
	}
	return newChange(path, "", change.UnifiedDiff.text)
}

// codexAgents reads what is said about other agents: that one was started, or has ended.
func codexAgents(item codexItem) []Entry {
	// Without the id of the other agent, nothing can be told of it.
	started := func(thread, target string) []Entry {
		if thread == "" {
			return []Entry{unknownEntry(UnknownShape)}
		}
		return []Entry{{Kind: KindTool, Tool: newTool(item.ID, VerbAgent, target),
			Result: &Result{For: item.ID, Task: thread, Status: StatusRunning}}}
	}
	ended := func(thread string) Entry {
		return Entry{Kind: KindTool, Result: &Result{Task: thread, Status: StatusDone}}
	}
	switch {
	case item.Type == "SubAgentActivity" && item.Kind == "started":
		return started(item.AgentThreadID, item.AgentPath)
	case item.Type == "SubAgentActivity" && item.Kind == "completed" && item.AgentThreadID == "":
		return []Entry{unknownEntry(UnknownShape)}
	case item.Type == "SubAgentActivity" && item.Kind == "completed":
		return []Entry{ended(item.AgentThreadID)}
	case item.Type == "SubAgentActivity" && (item.Kind == "interacted" || item.Kind == "interrupted"):
		return nil
	case item.Type == "SubAgentActivity":
		return []Entry{unknownAgentNews("SubAgentActivity.", item.Kind)}
	case item.Tool == "spawn_agent" && item.Receivers == nil: // one that failed has an empty list
		return []Entry{unknownEntry(UnknownShape)}
	case item.Tool == "spawn_agent" && len(item.Receivers) == 0:
		return []Entry{{Kind: KindTool, Tool: newTool(item.ID, VerbAgent, item.Prompt), Result: &Result{For: item.ID, Status: StatusFailed}}}
	case item.Tool == "spawn_agent":
		return started(item.Receivers[0], item.Prompt)
	case item.Tool == "close_agent" && len(item.Receivers) > 0:
		return []Entry{ended(item.Receivers[0])}
	}
	var out []Entry
	for _, thread := range slices.Sorted(maps.Keys(item.AgentsStates)) {
		var state map[string]json.RawMessage // a plain word while it runs
		if json.Unmarshal(item.AgentsStates[thread], &state) == nil && state["completed"] != nil {
			out = append(out, ended(thread))
		}
	}
	if !slices.Contains(codexAgentTools, item.Tool) {
		out = append(out, unknownAgentNews("", item.Tool))
	}
	return out
}

// The tools with which a Codex agent deals with others. Those that are not read above start and
// end none.
var codexAgentTools = strings.Fields(`spawn_agent send_input resume_agent wait wait_agent close_agent
	send_message followup_task interrupt_agent stop_agent list_agents`)

// unknownAgentNews stands for news of other agents by a name that Chat does not know.
func unknownAgentNews(of, name string) Entry {
	if name == "" {
		return unknownEntry(UnknownShape)
	}
	return unknownBlock(codexName, of+name)
}

// codexAnswers reads the message that Codex makes of answers given in its own panel, nil when it
// is another.
func codexAnswers(text string) []Entry {
	body, starts := strings.CutPrefix(text, "<send_user_message_question_reply>")
	body, ends := strings.CutSuffix(body, "</send_user_message_question_reply>")
	if !starts || !ends {
		return nil
	}
	var replies []struct {
		Answer   string `json:"answer"`
		Question string `json:"question"`
		ItemID   string `json:"questionItemId"` // a list: the tool, the call, the question's place
	}
	if json.Unmarshal([]byte(body), &replies) != nil {
		return nil
	}
	var out []Entry
	for _, r := range replies {
		var item []any
		if json.Unmarshal([]byte(r.ItemID), &item) != nil || len(item) < 2 {
			return nil
		}
		call, _ := item[1].(string)
		out = append(out, Entry{Kind: KindTool, Result: &Result{For: call, Status: StatusDone, Answers: []Answer{{Question: r.Question, Answer: r.Answer}}}})
	}
	return out
}

func codexQuestions(l codexLine) *Tool {
	t := newTool(l.Payload.CallID, VerbAsk, "")
	t.Async = true
	var in struct {
		Questions []struct {
			Title   string   `json:"title"`
			Options []string `json:"options"`
		} `json:"questions"`
	}
	text, _ := l.Payload.Arguments.(string)
	decode([]byte(text), &in)
	for _, q := range in.Questions {
		question := Question{Text: q.Title}
		for _, o := range q.Options[:min(len(q.Options), maxOptions)] {
			question.Options = append(question.Options, Option{Label: o})
		}
		t.Questions = append(t.Questions, question)
	}
	return t
}
