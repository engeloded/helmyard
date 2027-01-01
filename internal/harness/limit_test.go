package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The lines are as the agents wrote them, without what they say.
const (
	claudeHit = `{"type":"assistant","isSidechain":false,"timestamp":"2026-12-04T06:59:55.986Z","error":"rate_limit","apiError":"usage_limit_reached","isApiErrorMessage":true,"quotaLimits":{"status":"rejected","resetsAt":1796367600,"rateLimitType":"seven_day"},"message":{"role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"redacted"}]}}`
	claudeOn  = `{"type":"assistant","timestamp":"2026-12-04T07:00:58.499Z","message":{"role":"assistant","model":"claude-opus-5-5","content":[{"type":"thinking","thinking":""}]}}`
	// A request that was refused without a word of a quota, whatever the text says.
	claudeRate   = `{"type":"assistant","timestamp":"2026-12-04T06:59:55Z","isApiErrorMessage":true,"error":"rate_limit","apiErrorStatus":429,"message":{"role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"Usage limit reached. It resets at 2026-12-04 09:00:00"}]}}`
	claudePrompt = `{"type":"user","timestamp":"2026-12-04T07:00:56Z","message":{"role":"user","content":"go on"}}`
	codexWindows = `{"type":"event_msg","timestamp":"2026-10-31T07:22:41.129Z","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":10080,"resets_at":1793774124},"secondary":null}}}`
	codexHit     = `{"type":"event_msg","timestamp":"2026-10-31T10:25:06.576Z","payload":{"type":"task_complete","turn_id":"01a1917d","error":{"codex_error_info":"usage_limit_exceeded"}}}`
	codexRate    = `{"type":"event_msg","timestamp":"2026-10-31T10:25:06.576Z","payload":{"type":"task_complete","turn_id":"01a1917d","error":{"codex_error_info":{"response_too_many_failed_attempts":{"http_status_code":429}}}}}`
)

func TestReadLimit(t *testing.T) {
	swap := strings.NewReplacer
	claude, codex := TranscriptFormatClaude, TranscriptFormatCodex
	retry := swap("06:59:55", "07:10:00").Replace(claudeHit)
	for name, c := range map[string]struct {
		format       TranscriptFormat
		lines        []string
		since, until string
		window       LimitWindow
		rate         bool
	}{
		"claude":              {claude, []string{claudeOn, claudeHit, `{"type":"system","timestamp":"2026-12-04T07:00:56Z"}`}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"claude, tried again": {claude, []string{claudeHit, retry}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"claude, five hours":  {claude, []string{swap("seven_day", "five_hour").Replace(claudeHit)}, "06:59:55", "2026-12-04T07:00:00Z", LimitFiveHour, false},
		"claude, works again": {claude, []string{claudeHit, claudeOn}, "", "", "", false},
		"claude, a prompt is no work": {claude, []string{claudeHit, claudePrompt},
			"06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"claude, a subagent's":       {claude, []string{swap(`"isSidechain":false`, `"isSidechain":true`).Replace(claudeHit)}, "", "", "", false},
		"claude, quoted by the user": {claude, []string{`{"type":"user","timestamp":"2026-12-04T06:59:55Z","message":{"content":"\"isApiErrorMessage\" usage limit reached"}}`}, "", "", "", false},
		"codex":                      {codex, []string{codexWindows, codexHit}, "10:25:06", "2026-11-04T06:35:24Z", LimitWeekly, false},
		"codex, the later of two": {codex, []string{swap(`null`, `{"used_percent":100,"window_minutes":300,"resets_at":1793700000}`).Replace(codexWindows), codexHit},
			"10:25:06", "2026-11-04T06:35:24Z", LimitWeekly, false},
		"codex, no window":                          {codex, []string{swap("100.0", "99").Replace(codexWindows), codexHit}, "10:25:06", "", "", false},
		"codex, works again":                        {codex, []string{codexWindows, codexHit, `{"type":"response_item","timestamp":"2026-11-05T00:00:00Z","payload":{"type":"function_call"}}`}, "", "", "", false},
		"claude, a rate limit":                      {claude, []string{claudeRate}, "06:59:55", "", "", true},
		"claude, a rate limit, tried again":         {claude, []string{claudeRate, swap("06:59:55", "07:03:00").Replace(claudeRate)}, "06:59:55", "", "", true},
		"claude, a rate limit, answered":            {claude, []string{claudeRate, claudePrompt}, "", "", "", false},
		"claude, a rate limit, a subagent's prompt": {claude, []string{claudeRate, swap(`"type":"user",`, `"type":"user","isSidechain":true,`).Replace(claudePrompt)}, "06:59:55", "", "", true},
		"claude, a rate limit, works again":         {claude, []string{claudeRate, claudeOn}, "", "", "", false},
		"claude, a rate limit, then a command": {claude, []string{claudeRate,
			`{"type":"user","isMeta":true,"timestamp":"2026-12-04T07:01:00Z","message":{"role":"user","content":"<local-command-caveat>Below</local-command-caveat>"}}`,
			`{"type":"user","timestamp":"2026-12-04T07:01:00Z","message":{"role":"user","content":"<command-name>/effort</command-name>\n<command-args>low</command-args>"}}`,
			`{"type":"user","timestamp":"2026-12-04T07:01:00Z","message":{"role":"user","content":"<local-command-stdout>Set</local-command-stdout>"}}`}, "06:59:55", "", "", true},
		"claude, a rate limit, asked and refused again":      {claude, []string{claudeRate, claudePrompt, swap("06:59:55", "07:01:00").Replace(claudeRate)}, "06:59:55", "", "", true},
		"claude, a rate limit, asked long after and refused": {claude, []string{claudeRate, claudePrompt, swap("06:59:55", "08:00:00").Replace(claudeRate)}, "08:00:00", "", "", true},
		"claude, a rate limit, refused over and over": {claude, []string{claudeRate, claudePrompt, swap("06:59:55", "07:03:00").Replace(claudeRate), claudePrompt, swap("06:59:55", "07:06:00").Replace(claudeRate)},
			"06:59:55", "", "", true},
		"claude, a rate limit, asked and interrupted":             {claude, []string{claudeRate, claudePrompt, swap("go on", "[Request interrupted by user]").Replace(claudePrompt)}, "", "", "", false},
		"claude, a rate limit, then another error":                {claude, []string{claudeRate, claudePrompt, swap("rate_limit", "server_error").Replace(claudeRate)}, "", "", "", false},
		"claude, a rate limit after a usage limit without a time": {claude, []string{swap("1796367600", "0").Replace(claudeHit), swap("06:59:55", "07:10:00").Replace(claudeRate)}, "07:10:00", "", "", true},
		"claude, a rate limit within a usage limit":               {claude, []string{claudeHit, claudePrompt, swap("06:59:55", "06:59:58").Replace(claudeRate)}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"claude, a rate limit after a usage limit":                {claude, []string{claudeHit, swap("06:59:55", "07:10:00").Replace(claudeRate)}, "07:10:00", "", "", true},
		"claude, a usage limit after a rate limit":                {claude, []string{swap("06:59:55", "06:50:00").Replace(claudeRate), claudeHit}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"claude, a quota that is not used up":                     {claude, []string{swap(`"apiError":"usage_limit_reached",`, "", "rejected", "allowed").Replace(claudeHit)}, "06:59:55", "", "", true},
		"claude, another error":                                   {claude, []string{swap("rate_limit", "server_error").Replace(claudeRate)}, "", "", "", false},
		"claude, a reset in milliseconds":                         {claude, []string{swap("1796367600", "1796367600000").Replace(claudeHit)}, "06:59:55", "", LimitWeekly, false},
		"claude, a reset beyond all numbers":                      {claude, []string{swap("1796367600", "1e300").Replace(claudeHit)}, "06:59:55", "", LimitWeekly, false},
		"codex, a rate limit":                                     {codex, []string{codexWindows, codexRate}, "10:25:06", "", "", true},
		"codex, a rate limit, answered":                           {codex, []string{codexRate, `{"type":"event_msg","timestamp":"2026-10-31T10:26:00Z","payload":{"type":"task_started"}}`}, "", "", "", false},
		"codex, a usage limit, asked again":                       {codex, []string{codexWindows, codexHit, `{"type":"event_msg","timestamp":"2026-10-31T10:26:00Z","payload":{"type":"task_started"}}`}, "10:25:06", "2026-11-04T06:35:24Z", LimitWeekly, false},
		"codex, another status":                                   {codex, []string{swap("429", "401").Replace(codexRate)}, "", "", "", false},
		"codex, a reset in milliseconds":                          {codex, []string{swap("1793774124", "1793774124000").Replace(codexWindows), codexHit}, "10:25:06", "", LimitWeekly, false},
		"codex, other error":                                      {codex, []string{swap("usage_limit_exceeded", "stream_failed").Replace(codexHit)}, "", "", "", false},
		"after a long talk":                                       {claude, []string{strings.Repeat("x", limitTail), claudeHit}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
		"a half written line":                                     {claude, []string{claudeHit, `{"type":"assistant","timest`}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly, false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadLimit(path, c.format)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || c.since == "" {
				if got != nil || c.since != "" {
					t.Fatalf("%+v", got)
				}
				return
			}
			until := ""
			if got.Until != nil {
				until = got.Until.Format(time.RFC3339)
			}
			if got.Since.Format(time.TimeOnly) != c.since || until != c.until || got.Window != c.window || got.Rate != c.rate {
				t.Errorf("since %s until %q %q, rate %v", got.Since, until, got.Window, got.Rate)
			}
		})
	}
	if _, err := ReadLimit(filepath.Join(t.TempDir(), "none"), claude); err == nil {
		t.Error("no file")
	}
}

func TestReadQuota(t *testing.T) {
	both := `{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":42.4,"window_minutes":300,"resets_at":1793700000},"secondary":{"used_percent":17,"window_minutes":10080,"resets_at":1793774124}}}}`
	other := strings.Replace(codexWindows, `"limit_id":"codex"`, `"limit_id":"codex_other"`, 1)
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"both windows":        {[]string{codexWindows, both}, `[{"window":"five_hour","used_percent":42.4,"until":"2026-11-03T10:00:00Z"},{"window":"weekly","used_percent":17,"until":"2026-11-04T06:35:24Z"}]`},
		"another limit's":     {[]string{codexWindows, other}, `[{"window":"weekly","used_percent":100,"until":"2026-11-04T06:35:24Z"}]`},
		"no reset, no length": {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":3}}}}`}, `[{"used_percent":3}]`},
		"a reset in ms":       {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":3,"resets_at":1793774124000}}}}`}, `[{"used_percent":3}]`},
		"no percentage":       {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"window_minutes":300}}}}`}, `null`},
		"a null percentage":   {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":null}}}}`}, `null`},
		"a text percentage":   {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":"42"}}}}`}, `null`},
		"a negative one":      {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":-1}}}}`}, `null`},
		"none used":           {[]string{`{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":0}}}}`}, `[{"used_percent":0}]`},
		"nothing said":        {[]string{codexHit, `{"type":"event_msg","timestamp":"2026-10-31T08:00:00Z","payload":{"type":"token_count","rate_limits":null}}`}, `null`},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadQuota(path)
			if err != nil {
				t.Fatal(err)
			}
			if raw, _ := json.Marshal(got); string(raw) != c.want {
				t.Errorf("%s", raw)
			}
		})
	}
	if _, err := ReadQuota(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("no file")
	}
}
