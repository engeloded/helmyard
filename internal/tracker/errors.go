package tracker

import (
	"errors"
	"time"
)

// Reason is why a source could not do what was asked.
type Reason string

// The reasons.
const (
	NotSetUp    Reason = "not_set_up"   // a program or an installation is missing
	Login       Reason = "login"        // the login is missing or refused
	Forbidden   Reason = "forbidden"    // the login may not do this
	NotFound    Reason = "not_found"    // no such board or ticket
	Invalid     Reason = "invalid"      // the source or the contract refuses the values
	Unsupported Reason = "unsupported"  // the board does not offer it
	Limited     Reason = "rate_limited" // asked too often
	Unreachable Reason = "unreachable"
	Timeout     Reason = "timeout"
	Broken      Reason = "broken"    // an error of the source, or an answer that cannot be read
	Elsewhere   Reason = "elsewhere" // the tickets come from another place than when they were read
)

// Error is what the user is told. It never holds a login, a command line or a ticket's text.
type Error struct {
	Reason  Reason
	Message string
	// Wait is how long the source asked to wait, 0 when it did not.
	Wait time.Duration
	// Unsure says that a write was sent and no answer came.
	Unsure bool
	// Fields are what the source said of the fields that it refused, by field id. These are its own
	// words, which can repeat a ticket's text, so they are for the reader alone: Error() leaves them
	// out, and nothing logs or keeps them.
	Fields map[string]string
}

func (e *Error) Error() string { return "tracker: " + string(e.Reason) + ": " + e.Message }

// Fail returns an Error.
func Fail(reason Reason, message string) *Error { return &Error{Reason: reason, Message: message} }

// As returns the *Error in err, or one that says that something is broken.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Fail(Broken, "Something went wrong. The log has more.")
}

// Problem is why a Listing is not newer.
type Problem struct {
	Reason  Reason     `json:"reason"`
	Message string     `json:"message"`
	Since   *time.Time `json:"since,omitempty"`
	RetryAt *time.Time `json:"retry_at,omitempty"`
}
