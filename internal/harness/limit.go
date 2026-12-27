package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"time"
)

// LimitWindow is the span that a usage limit counts, "" when the agent did not say.
type LimitWindow string

const (
	LimitFiveHour LimitWindow = "five_hour"
	LimitWeekly   LimitWindow = "weekly"
)

// Limit is a usage limit that stopped an agent.
type Limit struct {
	Window LimitWindow `json:"window,omitempty"`
	// Until is when the limit resets, nil when the agent did not say.
	Until *time.Time `json:"until,omitempty"`
	Since time.Time  `json:"since"`
}

// limitTail is how much of a transcript's end is read. An agent that is stopped writes hardly
// anything more, so what stopped it stands there.
const limitTail = 256 << 10

// ReadLimit returns the limit that an agent's transcript ends with, nil when there is none or
// when the agent has worked since.
func ReadLimit(path string, format TranscriptFormat) (*Limit, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	from := max(0, size-limitTail)
	tail := make([]byte, size-from)
	n, err := f.ReadAt(tail, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	tail = tail[:n]
	if from > 0 {
		_, tail, _ = bytes.Cut(tail, []byte("\n")) // the rest of a line
	}
	sign, apply := []byte(`"isApiErrorMessage"`), (*limitReading).claude
	if format == TranscriptFormatCodex {
		sign, apply = []byte(`"usage_limit_exceeded"`), (*limitReading).codex
	}
	if !bytes.Contains(tail, sign) {
		return nil, nil
	}
	var r limitReading
	for line := range bytes.Lines(tail) {
		var l limitLine
		// A field of another shape stays empty; the rest of the line still counts.
		var shape *json.UnmarshalTypeError
		if err := json.Unmarshal(line, &l); err != nil && !errors.As(err, &shape) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			continue
		}
		apply(&r, l, at.UTC())
	}
	return r.limit, nil
}

type limitLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	// Claude's.
	IsAPIError bool   `json:"isApiErrorMessage"`
	Error      string `json:"error"`
	APIError   string `json:"apiError"`
	Quota      struct {
		Status        string  `json:"status"`
		ResetsAt      float64 `json:"resetsAt"`
		RateLimitType string  `json:"rateLimitType"`
	} `json:"quotaLimits"`
	Message struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// Codex's.
	Payload struct {
		Type       string          `json:"type"`
		Role       string          `json:"role"`
		Error      json.RawMessage `json:"error"`
		RateLimits *codexLimits    `json:"rate_limits"`
	} `json:"payload"`
}

type codexLimits struct {
	ID        string       `json:"limit_id"`
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

type codexWindow struct {
	Used     float64 `json:"used_percent"`
	Minutes  int     `json:"window_minutes"`
	ResetsAt int64   `json:"resets_at"`
}

type limitReading struct {
	limit   *Limit
	windows codexLimits // as Codex last wrote them
}

// hit notes a limit. One that is hit again, by a try before the reset, is still the same stop.
func (r *limitReading) hit(at time.Time, window LimitWindow, resetsAt int64) {
	next := &Limit{Window: window, Since: at}
	if reset := time.Unix(resetsAt, 0).UTC(); resetsAt > 0 && reset.After(at) {
		next.Until = &reset
	}
	if r.limit != nil {
		next.Since = r.limit.Since
		if next.Until == nil {
			next.Window, next.Until = r.limit.Window, r.limit.Until
		}
	}
	r.limit = next
}

// spentText is how a provider says it that fills in none of Claude's own fields. A rate limit
// alone is not enough: a request that came too soon after others has it too.
var spentText = regexp.MustCompile(`(?i)usage limit reached|limit exhausted|hit your [^."]*limit`)

func (r *limitReading) claude(l limitLine, at time.Time) {
	if l.Type != "assistant" || l.IsSidechain {
		return
	}
	if !l.IsAPIError {
		if l.Message.Model != "<synthetic>" {
			r.limit = nil // the model answered
		}
		return
	}
	spent := l.APIError == "usage_limit_reached" || l.Error == "rate_limit" &&
		(l.Quota.Status == "rejected" || l.Quota.ResetsAt > 0 || spentText.Match(l.Message.Content))
	if !spent {
		return
	}
	var window LimitWindow
	switch l.Quota.RateLimitType {
	case "five_hour":
		window = LimitFiveHour
	case "seven_day":
		window = LimitWeekly
	}
	r.hit(at, window, int64(l.Quota.ResetsAt))
}

func (r *limitReading) codex(l limitLine, at time.Time) {
	p := l.Payload
	switch {
	case l.Type == "response_item":
		if p.Type == "message" && p.Role == "assistant" || p.Type == "function_call" || p.Type == "custom_tool_call" {
			r.limit = nil
		}
	case l.Type != "event_msg":
	case p.Type == "agent_message":
		r.limit = nil
	case p.Type == "token_count" && p.RateLimits != nil && (p.RateLimits.ID == "" || p.RateLimits.ID == "codex"):
		r.windows = *p.RateLimits
	case p.Type == "task_complete":
		var failure struct {
			Info string `json:"codex_error_info"`
		}
		if json.Unmarshal(p.Error, &failure) == nil && failure.Info == "usage_limit_exceeded" {
			window, resetsAt := r.windows.spent()
			r.hit(at, window, resetsAt)
		}
	}
}

// spent is the window that is used up, the one that lasts longest of two.
func (c codexLimits) spent() (window LimitWindow, resetsAt int64) {
	for _, w := range []*codexWindow{c.Primary, c.Secondary} {
		if w == nil || w.Used < 100 || w.ResetsAt <= resetsAt {
			continue
		}
		window, resetsAt = "", w.ResetsAt
		switch w.Minutes {
		case 300:
			window = LimitFiveHour
		case 10080:
			window = LimitWeekly
		}
	}
	return window, resetsAt
}
