package chat

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const (
	claudePrompt  = `{"type":"user","timestamp":"2026-01-02T03:00:00Z","permissionMode":"plan","message":{"content":"Hi"}}`
	claudeReplied = `{"type":"assistant","timestamp":"2026-01-02T03:01:00Z","effort":"high","message":{"model":"claude-opus-5-6","usage":{"input_tokens":4,"cache_read_input_tokens":80000,"cache_creation_input_tokens":3996,"output_tokens":900},"content":[{"type":"text","text":"ok"}]}}`
	claudeSet     = "{\"type\":\"system\",\"subtype\":\"local_command\",\"timestamp\":\"2026-01-02T03:02:00Z\",\"content\":\"<local-command-stdout>Set model to `Haiku 5.5` for this session only with `max` effort</local-command-stdout>\"}"
	claudeEffort  = `{"type":"user","timestamp":"2026-01-02T03:02:00Z","message":{"content":"<local-command-stdout>Set effort level to low (this session only): Quick</local-command-stdout>"}}`
	claudeCompact = `{"type":"system","subtype":"compact_boundary","timestamp":"2026-01-02T03:03:00Z"}`

	codexTurn    = `{"type":"turn_context","timestamp":"2026-01-02T03:00:00Z","payload":{"model":"gpt-6.2-sol","effort":"xhigh","approval_policy":"on-request","sandbox_policy":{"type":"workspace-write"}}}`
	codexTokens  = `{"type":"event_msg","timestamp":"2026-01-02T03:01:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":999999},"last_token_usage":{"total_tokens":84000},"model_context_window":475000}}}`
	codexSet     = `{"type":"event_msg","timestamp":"2026-01-02T03:02:00Z","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-astra","reasoning_effort":"low","approval_policy":"never","permission_profile":{"type":"disabled"}}}}`
	codexCompact = `{"type":"compacted","timestamp":"2026-01-02T03:03:00Z","payload":{}}`
)

func setupOf(t *testing.T, p Page) string {
	t.Helper()
	if p.Setup == nil {
		return "none"
	}
	b, err := json.Marshal(p.Setup)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), `"`, "")
}

func TestSetupOfAConversation(t *testing.T) {
	claude, codex := runtime.TranscriptFormatClaude, runtime.TranscriptFormatCodex
	const later = `{"type":"assistant","isSidechain":true,"timestamp":"2026-01-02T03:04:00Z","message":{"model":"claude-haiku-5-5","usage":{"input_tokens":7},"content":[]}}`
	const failed = `{"type":"assistant","timestamp":"2026-01-02T03:04:00Z","message":{"model":"<synthetic>","usage":{"input_tokens":0},"content":[]}}`
	for _, tc := range []struct {
		name   string
		format runtime.TranscriptFormat
		lines  []string
		want   string
	}{
		{"claude", claude, []string{claudePrompt, claudeReplied}, "{model:Opus 5.6,model_id:claude-opus-5-6,effort:high,mode:plan mode,context:{tokens:84000,limit:0,compacts:false,model:Opus 5.6}}"},
		{"not a subagent, nor an error", claude, []string{claudeReplied, later, failed}, "{model:Opus 5.6,model_id:claude-opus-5-6,effort:high,context:{tokens:84000,limit:0,compacts:false,model:Opus 5.6}}"},
		{"claude changed", claude, []string{claudeReplied, claudeSet}, "{model:Haiku 5.5,window:usual,effort:max,context:{tokens:84000,limit:0,compacts:false,model:Opus 5.6}}"},
		{"only the effort changed", claude, []string{claudeReplied, claudeEffort}, "{model:Opus 5.6,model_id:claude-opus-5-6,effort:low,context:{tokens:84000,limit:0,compacts:false,model:Opus 5.6}}"},
		{"claude summed up", claude, []string{claudeReplied, claudeCompact}, "{model:Opus 5.6,model_id:claude-opus-5-6,effort:high,context:{tokens:0,limit:0,compacts:false,model:Opus 5.6}}"},
		{"codex", codex, []string{codexTurn, codexTokens}, "{model:GPT-6.2 Sol,model_id:gpt-6.2-sol,effort:xhigh,mode:workspace access, asks first,context:{tokens:84000,limit:450000,compacts:true,model:GPT-6.2 Sol}}"},
		{"codex changed", codex, []string{codexTurn, codexTokens, codexSet}, "{model:GPT-6.2 Astra,model_id:gpt-6.2-astra,effort:low,mode:full access, never asks,context:{tokens:84000,limit:450000,compacts:true,model:GPT-6.2 Sol}}"},
		{"codex summed up", codex, []string{codexTurn, codexTokens, codexCompact}, "{model:GPT-6.2 Sol,model_id:gpt-6.2-sol,effort:xhigh,mode:workspace access, asks first,context:{tokens:0,limit:0,compacts:false,model:GPT-6.2 Sol}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := Latest(transcriptOf(t, tc.format, strings.Join(tc.lines, "\n")+"\n"))
			if got := setupOf(t, page); err != nil || got != tc.want {
				t.Errorf("got  %s %v\nwant %s", got, err, tc.want)
			}
		})
	}
}

// Started again, an agent can run with something else. Its conversation is as long as it was.
func TestSetupFromBeforeTheAgentStarted(t *testing.T) {
	file := transcriptOf(t, runtime.TranscriptFormatClaude, claudePrompt+"\n"+claudeReplied+"\n")
	file.Started = time.Date(2026, 1, 2, 3, 1, 30, 0, time.UTC)
	page, err := Latest(file)
	if got := setupOf(t, page); err != nil || got != "{context:{tokens:84000,limit:0,compacts:false,model:Opus 5.6}}" {
		t.Errorf("%s %v", got, err)
	}
	add(t, file, claudeSet+"\n")
	page, err = After(file, page.Newer)
	if got := setupOf(t, page); err != nil || got != "{model:Haiku 5.5,window:usual,effort:max}" {
		t.Errorf("after: %s %v", got, err)
	}
}

func TestSetupFromBeforeThePage(t *testing.T) {
	lines, _ := numbered(0, 40)
	file := transcriptOf(t, runtime.TranscriptFormatClaude, claudePrompt+"\n"+claudeReplied+"\n"+lines)
	lim := pageLimits
	lim.entries, lim.chunk = 5, 64
	page, err := read(file, lim, (*reading).latest)
	if err != nil || len(page.Entries) != 5 || !page.Setup.complete() {
		t.Fatalf("%d entries, %s, %v", len(page.Entries), setupOf(t, page), err)
	}
	older, err := read(file, lim, func(r *reading) (Page, error) { return r.before(page.Older) })
	if err != nil || older.Setup != nil {
		t.Errorf("an older page: %s %v", setupOf(t, older), err)
	}
	if page, err = After(file, page.Newer); err != nil || page.Setup != nil {
		t.Errorf("nothing new: %s %v", setupOf(t, page), err)
	}
}

// The id in the transcript is the same for both windows of a model.
func TestWindowOfTheModel(t *testing.T) {
	const (
		reply  = `{"type":"assistant","timestamp":"2026-01-02T03:05:00Z","effort":"high","message":{"model":"claude-sonnet-4-6","usage":{"input_tokens":4},"content":[{"type":"text","text":"ok"}]}}`
		larger = "{\"type\":\"system\",\"subtype\":\"local_command\",\"timestamp\":\"2026-01-02T03:04:00Z\",\"content\":\"<local-command-stdout>Set model to `Sonnet 4.6 (1M context)` for this session only</local-command-stdout>\"}"
	)
	launched := runtime.Setup{Model: "Sonnet 4.6", Window: runtime.WindowLarger}
	for name, tc := range map[string]struct {
		lines    []string
		started  int // the minute
		launched runtime.Setup
		want     runtime.Window
	}{
		"chosen":                             {[]string{claudePrompt, larger, reply}, 0, runtime.Setup{}, runtime.WindowLarger},
		"chosen, then another by itself":     {[]string{larger, claudeSet, reply}, 0, launched, ""},
		"launched with it":                   {[]string{claudePrompt, reply}, 0, launched, runtime.WindowLarger},
		"launched with another":              {[]string{claudePrompt, reply}, 0, runtime.Setup{Model: "Opus 4.6", Window: runtime.WindowLarger}, ""},
		"nobody says":                        {[]string{claudePrompt, reply}, 0, runtime.Setup{}, ""},
		"chosen before it was started again": {[]string{claudePrompt, larger, strings.Replace(reply, "03:05", "03:09", 1)}, 6, runtime.Setup{}, ""},
		"started again with it":              {[]string{claudeReplied, claudeSet, reply}, 4, launched, runtime.WindowLarger},
	} {
		file := transcriptOf(t, runtime.TranscriptFormatClaude, strings.Join(tc.lines, "\n")+"\n")
		file.Started, file.Launched = time.Date(2026, 1, 2, 3, tc.started, 0, 0, time.UTC), tc.launched
		for _, lim := range []limits{pageLimits, {entries: 1, send: pageLimits.send, read: pageLimits.read, chunk: 64}} {
			if page, err := read(file, lim, (*reading).latest); err != nil || page.Setup.Model != "Sonnet 4.6" || page.Setup.Window != tc.want {
				t.Errorf("%s: %s, %v", name, setupOf(t, page), err)
			}
		}
	}
}
