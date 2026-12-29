package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

// LimitWindow is the span that a usage limit counts, "" when the agent did not say.
type LimitWindow string

const (
	LimitFiveHour LimitWindow = "five_hour"
	LimitWeekly   LimitWindow = "weekly"
)

// Limit is a usage limit or a rate limit that stopped an agent.
type Limit struct {
	// Rate says that requests were refused and the agent named no usage limit, so that nothing
	// tells when it can go on.
	Rate   bool        `json:"rate,omitempty"`
	Window LimitWindow `json:"window,omitempty"`
	// Until is when the limit resets, nil when the agent did not say.
	Until *time.Time `json:"until,omitempty"`
	Since time.Time  `json:"since"`
}

// limitTail is how much of a transcript's end is read. An agent that is stopped writes hardly
// anything more, so what stopped it stands there.
const limitTail = 256 << 10

// RateSettle is how long a rate limit has to last before anyone is told: many are over in a moment.
// Refusals that follow each other faster are one stop.
const RateSettle = 5 * time.Minute

// ReadLimit returns the limit that an agent's transcript ends with, nil when there is none or
// when the agent has worked since.
func ReadLimit(path string, format TranscriptFormat) (*Limit, error) {
	tail, err := readTail(path)
	if err != nil {
		return nil, err
	}
	sign, apply := []byte(`"isApiErrorMessage"`), (*limitReading).claude
	if format == TranscriptFormatCodex {
		sign, apply = []byte(`"codex_error_info"`), (*limitReading).codex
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
		r.line = line
		apply(&r, l, at.UTC())
	}
	if r.limit != nil && r.limit.Rate {
		if answered, err := r.answered(tail); err != nil || answered {
			return nil, err
		}
	}
	return r.limit, nil
}

// readTail is the end of a transcript, from the start of a line.
func readTail(path string) ([]byte, error) {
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
	return tail, nil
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
	Used     percent `json:"used_percent"`
	Minutes  int     `json:"window_minutes"`
	ResetsAt int64   `json:"resets_at"`
}

// percent is a share that Codex wrote. Anything but a number from 0 up counts as not said.
type percent struct {
	value float64
	said  bool
}

func (p *percent) UnmarshalJSON(raw []byte) error {
	var value *float64
	if json.Unmarshal(raw, &value) == nil && value != nil && *value >= 0 {
		*p = percent{*value, true}
	}
	return nil
}

// latestReset is in the year 2106, in seconds. A time beyond it is in another unit, and one past
// the year 9999 cannot be written as JSON at all.
const latestReset = 1 << 32

type limitReading struct {
	limit   *Limit
	windows codexLimits // as Codex last wrote them
	line    []byte      // that is read now
	refusal []byte      // the last line that tells of a rate limit
	refused time.Time   // when that was
}

// hit notes a limit. One that is hit again, by a try before the reset, is still the same stop.
func (r *limitReading) hit(at time.Time, window LimitWindow, resetsAt int64) {
	next := &Limit{Window: window, Since: at}
	if resetsAt > at.Unix() && resetsAt < latestReset {
		reset := time.Unix(resetsAt, 0).UTC()
		next.Until = &reset
	}
	if r.limit != nil && !r.limit.Rate {
		next.Since = r.limit.Since
		if next.Until == nil {
			next.Window, next.Until = r.limit.Window, r.limit.Until
		}
	}
	r.limit = next
}

// refuse notes a rate limit. While a usage limit lasts, that one is still what stops the agent.
func (r *limitReading) refuse(at time.Time) {
	again := at.Sub(r.refused) < RateSettle
	r.refusal, r.refused = r.line, at
	if r.limit != nil && (r.limit.Rate && again || r.limit.Until != nil && r.limit.Until.After(at)) {
		return
	}
	r.limit = &Limit{Rate: true, Since: at}
}

// answered reports that a turn began after the last refusal, or ended in another way. The agent
// then tries again at once, while a usage limit lasts whatever it is told.
func (r *limitReading) answered(tail []byte) (bool, error) {
	var last []byte
	err := eachTurnLine(bytes.NewReader(tail), func(line []byte, _ turnState, _ time.Time) { last = line })
	return !bytes.Equal(last, r.refusal), err
}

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
	if l.APIError != "usage_limit_reached" && (l.Error != "rate_limit" || l.Quota.Status != "rejected") {
		if l.Error == "rate_limit" {
			r.refuse(at)
		}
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
	case l.account() != nil:
		r.windows = *p.RateLimits
	case p.Type == "task_complete":
		switch usage, rate := codexLimited(p.Error); {
		case usage:
			window, resetsAt := r.windows.spent()
			r.hit(at, window, resetsAt)
		case rate:
			r.refuse(at)
		}
	}
}

// codexLimited reads the code of the error that ended a turn: a word, or an object with the HTTP
// status under the name of what failed.
func codexLimited(failure json.RawMessage) (usage, rate bool) {
	var code struct {
		Info json.RawMessage `json:"codex_error_info"`
	}
	if json.Unmarshal(failure, &code) != nil {
		return false, false
	}
	var word string
	if json.Unmarshal(code.Info, &word) == nil {
		return word == "usage_limit_exceeded", false
	}
	var failed map[string]struct {
		Status int `json:"http_status_code"`
	}
	if json.Unmarshal(code.Info, &failed) != nil {
		return false, false
	}
	for _, f := range failed {
		rate = rate || f.Status == http.StatusTooManyRequests
	}
	return false, rate
}

// spent is the window that is used up, the one that lasts longest of two.
func (c codexLimits) spent() (window LimitWindow, resetsAt int64) {
	for _, w := range []*codexWindow{c.Primary, c.Secondary} {
		if w == nil || w.Used.value < 100 || w.ResetsAt <= resetsAt {
			continue
		}
		window, resetsAt = w.window(), w.ResetsAt
	}
	return window, resetsAt
}

func (w codexWindow) window() LimitWindow {
	switch w.Minutes {
	case 300:
		return LimitFiveHour
	case 10080:
		return LimitWeekly
	}
	return ""
}

// QuotaWindow is how much of one of an agent's usage limits is used up.
type QuotaWindow struct {
	Window LimitWindow `json:"window,omitempty"`
	Used   float64     `json:"used_percent"`
	// Until is when it starts anew, nil when the agent did not say.
	Until *time.Time `json:"until,omitempty"`
}

// ReadQuota returns what Codex wrote last about its usage limits near the end of its transcript,
// nil when it said nothing there.
func ReadQuota(path string) ([]QuotaWindow, error) {
	tail, err := readTail(path)
	if err != nil {
		return nil, err
	}
	var last *codexLimits
	for line := range bytes.Lines(tail) {
		if !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var l limitLine
		var shape *json.UnmarshalTypeError
		if err := json.Unmarshal(line, &l); err != nil && !errors.As(err, &shape) {
			continue
		}
		if limits := l.account(); limits != nil {
			last = limits
		}
	}
	if last == nil {
		return nil, nil
	}
	var quota []QuotaWindow
	for _, w := range []*codexWindow{last.Primary, last.Secondary} {
		if w == nil || !w.Used.said {
			continue
		}
		one := QuotaWindow{Window: w.window(), Used: w.Used.value}
		if w.ResetsAt > 0 && w.ResetsAt < latestReset {
			until := time.Unix(w.ResetsAt, 0).UTC()
			one.Until = &until
		}
		quota = append(quota, one)
	}
	return quota, nil
}

// account is what a line of Codex's says of the account's usage limits, nil when it says nothing
// of them. It also writes of others, such as those of one model.
func (l limitLine) account() *codexLimits {
	c := l.Payload.RateLimits
	if l.Type != "event_msg" || l.Payload.Type != "token_count" || c == nil || c.ID != "" && c.ID != "codex" {
		return nil
	}
	return c
}
