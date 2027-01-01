package harness

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestTurnEnd(t *testing.T) {
	const (
		user      = `{"type":"user","timestamp":"2026-05-01T10:00:00Z","message":{"role":"user"}}`
		toolCall  = `{"type":"assistant","timestamp":"2026-05-01T10:01:00Z","message":{"stop_reason":"tool_use"}}`
		claudeEnd = `{"type":"assistant","timestamp":"2026-05-01T10:02:00Z","message":{"stop_reason":"end_turn"}}`
		sidechain = `{"type":"user","isSidechain":true,"timestamp":"2026-05-01T10:03:00Z"}`
		meta      = `{"type":"last-prompt","timestamp":"2026-05-01T10:03:00Z"}`
		apiError  = `{"type":"assistant","isApiErrorMessage":true,"timestamp":"2026-05-01T10:02:00Z","message":{"stop_reason":"end_turn"}}`
		started   = `{"type":"event_msg","timestamp":"2026-05-01T10:00:00Z","payload":{"type":"task_started"}}`
		codexEnd  = `{"type":"event_msg","timestamp":"2026-05-01T10:02:00Z","payload":{"type":"task_complete","last_agent_message":"done"}}`
		noAnswer  = `{"type":"event_msg","timestamp":"2026-05-01T10:02:00Z","payload":{"type":"task_complete","last_agent_message":null}}`
		aborted   = `{"type":"event_msg","timestamp":"2026-05-01T10:02:00Z","payload":{"type":"turn_aborted"}}`
		tokens    = `{"type":"event_msg","timestamp":"2026-05-01T10:03:00Z","payload":{"type":"token_count"}}`
	)
	at := time.Date(2026, 5, 1, 10, 2, 0, 0, time.UTC)
	const (
		stopped = `{"type":"user","timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`
		quoted  = `{"type":"user","timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"why does it say [Request interrupted by user]?"}}`
	)
	const (
		caveat     = `{"type":"user","isMeta":true,"timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"<local-command-caveat>The command below</local-command-caveat>"}}`
		command    = `{"type":"user","timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"<command-name>/clear</command-name>\n<command-args></command-args>"}}`
		printed    = `{"type":"user","timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"<local-command-stdout></local-command-stdout>"}}`
		sysCommand = `{"type":"system","subtype":"local_command","timestamp":"2026-05-01T10:02:00Z","content":"<command-name>/context</command-name>"}`
		sysPrinted = `{"type":"system","subtype":"local_command","timestamp":"2026-05-01T10:02:00Z","content":"<local-command-stdout>42k</local-command-stdout>"}`
		note       = `{"type":"user","isMeta":true,"timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"## Context Usage"}}`
		summary    = `{"type":"user","isCompactSummary":true,"timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"This session is being continued"}}`
	)
	for name, tc := range map[string]struct {
		lines []string
		ended bool
		over  bool // also for the user, who may go on after an interruption
	}{
		"claude finished":                 {[]string{user, toolCall, user, claudeEnd, sidechain, meta}, true, true},
		"claude runs a tool":              {[]string{user, claudeEnd, user, toolCall}, false, false},
		"claude got a new message":        {[]string{user, claudeEnd, user}, false, false},
		"claude stopped on an API error":  {[]string{user, apiError}, false, true},
		"codex finished":                  {[]string{started, codexEnd, tokens}, true, true},
		"codex works again":               {[]string{started, codexEnd, started}, false, false},
		"codex ended without an answer":   {[]string{started, noAnswer}, false, true},
		"codex was interrupted":           {[]string{started, aborted}, false, true},
		"a line is still being written":   {[]string{user, claudeEnd, `{"type":"assist`}, false, false},
		"claude was interrupted":          {[]string{user, toolCall, stopped}, false, true},
		"the user quotes an interruption": {[]string{user, claudeEnd, quoted}, false, false},
		"an empty transcript has no turn": {nil, false, false},
		"claude printed something":        {[]string{user, claudeEnd, caveat, command, printed, note}, true, true},
		"as lines of the system":          {[]string{user, claudeEnd, sysCommand, sysPrinted, note}, true, true},
		"a new conversation":              {[]string{caveat, command, printed}, false, true},
		"claude compacted":                {[]string{user, claudeEnd, summary, caveat, command, printed}, true, true},
		"compacted in a turn":             {[]string{user, toolCall, summary}, false, false},
		"printed while claude works":      {[]string{user, toolCall, sysCommand, sysPrinted}, false, false},
		"a command that starts a turn":    {[]string{user, claudeEnd, command, note}, false, false},
		"a message after a command":       {[]string{user, claudeEnd, command, printed, user}, false, false},
	} {
		got, ended, err := turnEnd(strings.NewReader(strings.Join(tc.lines, "\n")))
		if err != nil || ended != tc.ended || ended && !got.Equal(at) {
			t.Errorf("%s: %v %v %v, want ended=%v", name, got, ended, err, tc.ended)
		}
		path := filepath.Join(t.TempDir(), "t.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, over, err := TurnOver(path); err != nil || over != tc.over || over && !got.Equal(at) {
			t.Errorf("%s: %v %v %v, want over=%v", name, got, over, err, tc.over)
		}
	}
	const (
		wake = `{"type":"assistant","timestamp":"2026-05-01T10:01:00Z","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"ScheduleWakeup","input":{"delaySeconds":3600}}]}}`
		stop = `{"type":"assistant","timestamp":"2026-05-01T10:01:30Z","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"ScheduleWakeup","input":{"stop":true}}]}}`
	)
	for want, lines := range map[time.Time][]string{
		at.Add(59 * time.Minute): {user, wake, user, claudeEnd},
		at:                       {user, wake, user, stop, user, claudeEnd},
	} {
		if got, ended, err := turnEnd(strings.NewReader(strings.Join(lines, "\n"))); err != nil || !ended || !got.Equal(want) {
			t.Errorf("a scheduled wake-up: %v %v %v, want %v", got, ended, err, want)
		}
	}
	failed := []string{user, wake, user, apiError}
	if got, ended, err := turnEnd(strings.NewReader(strings.Join(failed, "\n"))); err != nil || ended || !got.Equal(at.Add(59*time.Minute)) {
		t.Errorf("a wake-up scheduled before the turn failed: %v %v %v", got, ended, err)
	}
	if _, ended, err := turnEnd(iotest.ErrReader(errors.New("disk"))); err == nil || ended {
		t.Errorf("an unreadable transcript reads as ended=%v, %v", ended, err)
	}
	if _, _, err := TurnEnd("/nonexistent"); err == nil {
		t.Error("a missing transcript is no answer")
	}
	if _, over, err := TurnOver("/nonexistent"); err == nil || over {
		t.Error("a missing transcript is over")
	}
}

func TestInputAfter(t *testing.T) {
	const (
		before = `{"type":"user","message":{"role":"user","content":"before"}}` + "\n"
		claude = `{"type":"user","message":{"role":"user","content":"one"}}` + "\n"
		parts  = `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"one"},{"type":"text","text":" two"}]}}` + "\n"
		codex  = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"one"}]}}` + "\n"
	)
	for name, tc := range map[string]struct {
		added string
		want  []string
	}{
		"nothing":   {"", nil},
		"claude":    {`{"type":"mode"}` + "\n" + claude + parts, []string{"one", "one two"}},
		"codex":     {codex, []string{"one"}},
		"a paste":   {`{"type":"user","message":{"role":"user","content":"\n<pasted_content id=\"a2\">\none\n</pasted_content>"}}` + "\n", []string{"\n<pasted_content id=\"a2\">\none\n</pasted_content>", "\none"}},
		"a command": {`{"type":"user","message":{"role":"user","content":"<command-name>/goal</command-name>\n<command-message>goal</command-message>\n<command-args>one</command-args>"}}` + "\n", []string{"<command-name>/goal</command-name>\n<command-message>goal</command-message>\n<command-args>one</command-args>", "/goal one"}},
		"a skill":   {`{"type":"user","message":{"role":"user","content":"<command-message>goal</command-message>\n<command-name>/goal</command-name>\n<command-args>one</command-args>"}}` + "\n", []string{"<command-message>goal</command-message>\n<command-name>/goal</command-name>\n<command-args>one</command-args>", "/goal one"}},
		"tags in a paste": {`{"type":"user","message":{"role":"user","content":"<pasted_content id=\"a\">see <pasted_content id=\"b\">x</pasted_content></pasted_content id=\"a\">"}}` + "\n",
			[]string{"<pasted_content id=\"a\">see <pasted_content id=\"b\">x</pasted_content></pasted_content id=\"a\">", `see <pasted_content id="b">x</pasted_content>`}},
		"photos and a paste": {`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Image #1] \n\n<pasted_content id=\"a\">\none\n</pasted_content id=\"a\">\n"},{"type":"image"}]}}` + "\n",
			[]string{"[Image #1] \n\n<pasted_content id=\"a\">\none\n</pasted_content id=\"a\">\n", "[Image #1] \n\none\n"}},
		"tags in a text": {`{"type":"user","message":{"role":"user","content":"see <command-name>/goal</command-name><command-args>x</command-args> there"}}` + "\n",
			[]string{"see <command-name>/goal</command-name><command-args>x</command-args> there"}},
		"a like tag": {`{"type":"user","message":{"role":"user","content":"<pasted_content_example>x</pasted_content_example>"}}` + "\n",
			[]string{"<pasted_content_example>x</pasted_content_example>"}},
		"codex, only tags": {strings.Replace(codex, "one", "<command-name>/goal</command-name><command-args>x</command-args>", 1),
			[]string{"<command-name>/goal</command-name><command-args>x</command-args>"}},
		"half written": {strings.TrimSuffix(claude, "\n"), nil},
		"malformed":    {"{\n", nil},
		"a note":       {strings.Replace(claude, "{", `{"isMeta":true,`, 1), nil},
		"a subagent":   {strings.Replace(claude, "{", `{"isSidechain":true,`, 1), nil},
		"an answer":    {strings.ReplaceAll(codex, `"user"`, `"assistant"`), nil},
		"codex event":  {`{"type":"event_msg","payload":{"type":"task_started"}}` + "\n", nil},
	} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		if err := os.WriteFile(path, []byte(before+tc.added), 0o600); err != nil {
			t.Fatal(err)
		}
		input, err := InputAfter(path, int64(len(before)))
		var got []string
		for _, in := range input {
			got = append(got, in.Text)
		}
		if !slices.Equal(got, tc.want) || err != nil {
			t.Errorf("%s: input = %q, %v", name, got, err)
		}
	}
}

// What Claude ran by itself is no turn: it neither holds a message to an agent that did nothing
// yet, nor hides that the last turn failed.
func TestTakesMessage(t *testing.T) {
	user := func(text string) string {
		return `{"type":"user","timestamp":"2026-05-01T10:02:00Z","message":{"role":"user","content":"` + text + `"}}`
	}
	const (
		caveat    = `{"type":"user","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>The command below</local-command-caveat>"}}`
		snapshot  = `{"type":"file-history-snapshot","messageId":"a"}`
		answer    = `{"type":"assistant","timestamp":"2026-05-01T10:02:00Z","message":{"stop_reason":"end_turn"}}`
		failed    = `{"type":"assistant","isApiErrorMessage":true,"message":{"stop_reason":"end_turn"}}`
		sysModel  = `{"type":"system","subtype":"local_command","content":"<command-name>/model</command-name>"}`
		sysOutput = `{"type":"system","subtype":"local_command","content":"<local-command-stdout>Set model</local-command-stdout>"}`
		aborted   = `{"type":"event_msg","payload":{"type":"turn_aborted"}}`
		started   = `{"type":"event_msg","payload":{"type":"task_started"}}`
		message   = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage"}}}`
		shell     = `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","source":"user_shell"}}}`
		compacted = `{"type":"compacted","payload":{"message":""}}`
		done      = `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":null}}`
		broken    = `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":null,"error":{"message":"x"}}}`
		answered  = `{"type":"event_msg","timestamp":"2026-05-01T10:02:00Z","payload":{"type":"task_complete","last_agent_message":"ok"}}`
	)
	model, printed := user(`<command-name>/model</command-name>\n<command-args></command-args>`), user("<local-command-stdout>Set model</local-command-stdout>")
	stopped := user("[Request interrupted by user]")
	for name, tc := range map[string]struct {
		lines []string
		takes bool
	}{
		"only commands":                   {[]string{snapshot, caveat, model, printed, caveat, model, printed}, true},
		"only commands of the system":     {[]string{sysModel, sysOutput}, true},
		"a command that is not over":      {[]string{caveat, model}, false},
		"a message after commands":        {[]string{caveat, model, printed, user("work")}, false},
		"answered":                        {[]string{user("work"), answer, caveat, model, printed}, true},
		"failed":                          {[]string{user("work"), failed}, false},
		"a command after a failed turn":   {[]string{user("work"), failed, caveat, model, printed}, false},
		"a command after an interruption": {[]string{user("work"), stopped, caveat, model, printed}, false},
		"failed after commands":           {[]string{caveat, model, printed, user("work"), failed}, false},
		"codex interrupted":               {[]string{aborted}, false},
		"codex ran a line":                {[]string{started, shell, done}, true},
		"codex compacted":                 {[]string{started, compacted, done}, true},
		"codex ran a line after a turn":   {[]string{started, message, answered, started, shell, done}, true},
		"codex ran a line after a failed": {[]string{started, message, broken, started, shell, done}, false},
		"codex ran a line in a turn":      {[]string{started, message, shell, done}, false},
		"codex could not compact":         {[]string{started, broken}, false},
		"codex was cut off before a line": {[]string{started, message, started, shell, done}, false},
		"codex runs a line":               {[]string{started, shell}, false},
	} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if takes, _, err := TakesMessage(path); err != nil || takes != tc.takes {
			t.Errorf("%s: %v %v, want %v", name, takes, err, tc.takes)
		}
	}
	if takes, _, err := TakesMessage("/nonexistent"); err == nil || takes {
		t.Error("a missing transcript takes a message")
	}
}
