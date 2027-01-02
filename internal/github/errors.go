package github

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reason is why the pull requests could not be read.
type Reason string

// The reasons.
const (
	ReasonNoProgram   Reason = "no_program"
	ReasonAuth        Reason = "auth"
	ReasonForbidden   Reason = "forbidden"
	ReasonRateLimited Reason = "rate_limited"
	ReasonUnreachable Reason = "unreachable"
	ReasonTimeout     Reason = "timeout"
	ReasonServerError Reason = "server_error"
	ReasonBadAnswer   Reason = "bad_answer"
)

// messages are the app's own texts: nothing of what gh or GitHub say is passed on.
var messages = map[Reason]string{
	ReasonNoProgram:   "The program gh is not on this machine.",
	ReasonAuth:        `gh is not logged in, or GitHub refused the login. Run "gh auth login" on the machine that runs SessionBay.`,
	ReasonForbidden:   "GitHub does not allow this login to read pull requests.",
	ReasonRateLimited: "GitHub asks to wait: too many requests.",
	ReasonUnreachable: "GitHub cannot be reached.",
	ReasonTimeout:     "GitHub did not answer in time.",
	ReasonServerError: "GitHub has an error of its own.",
	ReasonBadAnswer:   "GitHub's answer cannot be read.",
}

const (
	// maxWait bounds what GitHub can ask to wait, and minWait is the least of a secondary limit.
	maxWait = time.Hour
	minWait = time.Minute
)

// Error is a read that did not succeed. It says the reason and nothing of the answer.
type Error struct {
	Reason Reason
	// Wait is how long GitHub asked to wait, 0 when it did not.
	Wait time.Duration
}

func (e *Error) Error() string { return "github: " + string(e.Reason) }

// Message is what the user is told.
func (e *Error) Message() string { return messages[e.Reason] }

func failure(reason Reason) *Error { return &Error{Reason: reason} }

func limited(header http.Header, now time.Time) *Error {
	wait := time.Duration(0)
	if seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 64); err == nil {
		wait = time.Duration(min(max(seconds, 0), int64(maxWait/time.Second))) * time.Second
	} else if at, err := strconv.ParseInt(header.Get("X-Ratelimit-Reset"), 10, 64); err == nil && header.Get("X-Ratelimit-Remaining") == "0" {
		wait = time.Unix(at, 0).Sub(now)
	}
	return &Error{Reason: ReasonRateLimited, Wait: min(max(wait, minWait), maxWait)}
}

// statusError is what an answer's status, headers and body say, nil for a success.
func statusError(code int, header http.Header, body []byte, now time.Time) *Error {
	switch {
	case code == http.StatusOK:
		return nil
	case code == http.StatusUnauthorized:
		return failure(ReasonAuth)
	case code == http.StatusTooManyRequests:
		return limited(header, now)
	case code == http.StatusForbidden:
		if header.Get("Retry-After") != "" || header.Get("X-Ratelimit-Remaining") == "0" || strings.Contains(strings.ToLower(string(body)), "secondary rate limit") {
			return limited(header, now)
		}
		return failure(ReasonForbidden)
	case code >= 500:
		return failure(ReasonServerError)
	}
	return failure(ReasonBadAnswer)
}
