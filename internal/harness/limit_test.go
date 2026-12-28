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
	// Another provider behind Claude's program.
	claudeOther  = `{"type":"assistant","timestamp":"2026-12-07T22:26:27.120Z","isApiErrorMessage":true,"error":"rate_limit","message":{"role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"API Error: Request rejected (429) · [1308][Usage limit reached for 5 hour. Your limit will reset at 2026-12-08 06:54:27]"}]}}`
	codexWindows = `{"type":"event_msg","timestamp":"2026-10-31T07:22:41.129Z","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":100.0,"window_minutes":10080,"resets_at":1793774124},"secondary":null}}}`
	codexHit     = `{"type":"event_msg","timestamp":"2026-10-31T10:25:06.576Z","payload":{"type":"task_complete","turn_id":"01a1917d","error":{"codex_error_info":"usage_limit_exceeded"}}}`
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
	}{
		"claude":              {claude, []string{claudeOn, claudeHit, `{"type":"system","timestamp":"2026-12-04T07:00:56Z"}`}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly},
		"claude, tried again": {claude, []string{claudeHit, retry}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly},
		"claude, five hours":  {claude, []string{swap("seven_day", "five_hour").Replace(claudeHit)}, "06:59:55", "2026-12-04T07:00:00Z", LimitFiveHour},
		"claude, works again": {claude, []string{claudeHit, claudeOn}, "", "", ""},
		"claude, a prompt is no work": {claude, []string{claudeHit, `{"type":"user","timestamp":"2026-12-04T07:00:56Z","message":{"role":"user","content":"go on"}}`},
			"06:59:55", "2026-12-04T07:00:00Z", LimitWeekly},
		"claude, a subagent's": {claude, []string{swap(`"isSidechain":false`, `"isSidechain":true`).Replace(claudeHit)}, "", "", ""},
		"claude, only too fast": {claude, []string{`{"type":"assistant","timestamp":"2026-12-04T06:59:55Z","isApiErrorMessage":true,"error":"rate_limit","message":{"model":"<synthetic>","content":[{"type":"text","text":"Too many requests"}]}}`},
			"", "", ""},
		"claude, quoted by the user": {claude, []string{`{"type":"user","timestamp":"2026-12-04T06:59:55Z","message":{"content":"\"isApiErrorMessage\" usage limit reached"}}`}, "", "", ""},
		"another provider":           {claude, []string{claudeOther}, "22:26:27", "", ""},
		"codex":                      {codex, []string{codexWindows, codexHit}, "10:25:06", "2026-11-04T06:35:24Z", LimitWeekly},
		"codex, the later of two": {codex, []string{swap(`null`, `{"used_percent":100,"window_minutes":300,"resets_at":1793700000}`).Replace(codexWindows), codexHit},
			"10:25:06", "2026-11-04T06:35:24Z", LimitWeekly},
		"codex, no window":    {codex, []string{swap("100.0", "99").Replace(codexWindows), codexHit}, "10:25:06", "", ""},
		"codex, works again":  {codex, []string{codexWindows, codexHit, `{"type":"response_item","timestamp":"2026-11-05T00:00:00Z","payload":{"type":"function_call"}}`}, "", "", ""},
		"codex, other error":  {codex, []string{swap("usage_limit_exceeded", "stream_failed").Replace(codexHit)}, "", "", ""},
		"after a long talk":   {claude, []string{strings.Repeat("x", limitTail), claudeHit}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly},
		"a half written line": {claude, []string{claudeHit, `{"type":"assistant","timest`}, "06:59:55", "2026-12-04T07:00:00Z", LimitWeekly},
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
			if got.Since.Format(time.TimeOnly) != c.since || until != c.until || got.Window != c.window {
				t.Errorf("since %s until %q %q", got.Since, until, got.Window)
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
