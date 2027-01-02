package jira

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Reason is why Jira's tickets could not be read.
type Reason string

// The reasons.
const (
	ReasonToken       Reason = "token"
	ReasonAuth        Reason = "auth"
	ReasonForbidden   Reason = "forbidden"
	ReasonScope       Reason = "scope" // the token is accepted and lacks a right
	ReasonBadQuery    Reason = "bad_query"
	ReasonRateLimited Reason = "rate_limited"
	ReasonUnreachable Reason = "unreachable"
	ReasonTimeout     Reason = "timeout"
	ReasonServerError Reason = "server_error"
	ReasonBadAnswer   Reason = "bad_answer"
)

// messages are the app's own texts: what Jira says is not passed on, but for a bad query.
var messages = map[Reason]string{
	ReasonToken:       "The Jira token cannot be read.",
	ReasonAuth:        "Jira refused the login.",
	ReasonForbidden:   "Jira does not allow this login to read tickets.",
	ReasonScope:       "The Jira token lacks a right that this needs. Make one with the scopes that SessionBay's documentation names, or one without scopes.",
	ReasonBadQuery:    "Jira refused the search in tasks.my_tickets.",
	ReasonRateLimited: "Jira asks to wait: too many requests.",
	ReasonUnreachable: "Jira cannot be reached.",
	ReasonTimeout:     "Jira did not answer in time.",
	ReasonServerError: "Jira has an error of its own.",
	ReasonBadAnswer:   "Jira's answer cannot be read.",
}

// maxWait bounds what a Retry-After can ask for.
const maxWait = 24 * time.Hour

// Error is a request that did not succeed. It says the reason and nothing of the answer.
type Error struct {
	Reason Reason
	// RetryAfter is how long Jira asked to wait, 0 when it did not say.
	RetryAfter time.Duration
	// Detail is Jira's first message about a bad query, cleaned. The cache cuts it.
	Detail string
	status int
	// known marks an answer of the cache's own: nothing was sent.
	known bool
}

func (e *Error) Error() string { return "jira: " + string(e.Reason) }

// Message is what the user is told.
func (e *Error) Message() string {
	if e.Reason == ReasonBadQuery && e.Detail != "" {
		return e.Detail
	}
	return messages[e.Reason]
}

// Status is Jira's answer in numbers where Reason does not say all, else 0.
func (e *Error) Status() int { return e.status }

func failed(reason Reason) *Error { return &Error{Reason: reason} }

// transportError is why no answer came, or not all of it.
func transportError(err error) *Error {
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return failed(ReasonTimeout)
	}
	return failed(ReasonUnreachable)
}

// statusError is what an answer's status and headers say, nil for a success.
func statusError(res *http.Response) *Error {
	switch res.Header.Get("X-Seraph-LoginReason") {
	// Jira answers an anonymous caller with 200 and an empty list, so this header counts
	// whatever the status is.
	case "AUTHENTICATED_FAILED", "AUTHENTICATION_DENIED":
		return failed(ReasonAuth)
	}
	switch code := res.StatusCode; {
	case code == http.StatusOK, code == http.StatusCreated, code == http.StatusNoContent:
		return nil
	case code == http.StatusUnauthorized:
		return failed(ReasonAuth)
	case code == http.StatusForbidden:
		return failed(ReasonForbidden)
	case code == http.StatusTooManyRequests:
		return &Error{Reason: ReasonRateLimited, RetryAfter: retryAfter(res.Header)}
	case code == http.StatusServiceUnavailable:
		return &Error{Reason: ReasonServerError, RetryAfter: retryAfter(res.Header)}
	case code >= 500:
		return failed(ReasonServerError)
	}
	return &Error{Reason: ReasonBadAnswer, status: res.StatusCode}
}

// maxRefusal is how much of the answer to a refused login is read.
const maxRefusal = 4 << 10

// lacksScope reports that a 401 is about the rights of the token and not about the login. Jira answers
// both with the same status, and only the words tell them apart.
func lacksScope(res *http.Response) bool {
	if res.StatusCode != http.StatusUnauthorized {
		return false
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxRefusal))
	return bytes.Contains(bytes.ToLower(raw), []byte("scope does not match"))
}

// retryAfter reads the header's seconds or date.
func retryAfter(h http.Header) time.Duration {
	value := h.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Duration(max(0, min(seconds, int64(maxWait/time.Second)))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, min(time.Until(at), maxWait))
	}
	return 0
}
