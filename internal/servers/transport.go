// Package servers reaches the other Helmyards that the user added, and keeps the connections.
package servers

import (
	"context"
	"errors"
	"time"

	"github.com/engeloded/helmyard/internal/peer"
)

// Transport opens a stream to the bridge of one server. SSH is one.
type Transport interface {
	Open(ctx context.Context) (Stream, error)
}

// Stream is one that can say why it ended.
type Stream interface {
	peer.Stream
	// Why is what is known of the end once the other side fell silent, nil when nothing is. It ends
	// the stream.
	Why() error
}

// Problem is why a server cannot be used, in words for the user.
type Problem struct {
	// Reason is a word for programs.
	Reason string
	Text   string
	// NeedsUser says that trying again by itself is of no use, or does harm: too many wrong keys can
	// lock an account.
	NeedsUser bool
}

func (p *Problem) Error() string { return p.Text }

// Reasons of a Problem.
const (
	ReasonUnreachable       = "unreachable"
	ReasonLost              = "lost"
	ReasonPasswordRefused   = "ssh_password_refused"
	ReasonKeyRefused        = "key_refused"
	ReasonLineChanged       = "line_changed"
	ReasonHostKey           = "host_key"
	ReasonNotRunning        = "not_running"
	ReasonNotInstalled      = "not_installed"
	ReasonOther             = "other_server"
	ReasonFailed            = "failed"
	ReasonEnrollmentCleanup = "ssh_enrollment_cleanup"
)

// connectTimeout is for all from the start of a transport to the hello.
const connectTimeout = 45 * time.Second

// Connect opens a link through a transport. What goes wrong is a *Problem, unless ctx ended.
func Connect(ctx context.Context, through Transport) (*peer.Link, error) {
	limited, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	stream, err := through.Open(limited)
	if err == nil {
		var link *peer.Link
		if link, err = peer.Open(limited, stream); err == nil {
			return link, nil
		}
	}
	var refusal *peer.Refusal
	var problem *Problem
	if ctx.Err() != nil {
		// A refusal that came at the same moment counts: the next attempt could lock an account.
		if stream != nil && errors.As(stream.Why(), &problem) && problem.NeedsUser {
			return nil, problem
		}
		if errors.As(err, &refusal) && refusal.Reason == peer.Revoked {
			return nil, keyRefused()
		}
		return nil, ctx.Err()
	}
	switch {
	case errors.As(err, &problem):
		return nil, problem
	case errors.As(err, &refusal) && refusal.Reason == peer.NotRunning:
		return nil, &Problem{Reason: ReasonNotRunning, Text: "Helmyard is not running there. Start it with: helmyard serve, or its service"}
	case errors.As(err, &refusal) && refusal.Reason == peer.Revoked:
		return nil, keyRefused()
	case errors.As(err, &refusal) && refusal.Reason == peer.LineChanged:
		return nil, &Problem{Reason: ReasonLineChanged, NeedsUser: true,
			Text: "the line of this connection in ~/.ssh/authorized_keys there is not as Helmyard made it, so it is refused. " +
				"On that machine, helmyard peers says what is wrong with it. Undo the change there, then try again. " +
				"Or remove the line there with helmyard peers remove, remove the server here, and add it again"}
	case errors.As(err, &refusal):
		return nil, &Problem{Reason: ReasonFailed, Text: refusal.Error()}
	case limited.Err() != nil:
		return nil, &Problem{Reason: ReasonUnreachable, Text: "it did not answer in time"}
	}
	if stream != nil {
		if errors.As(stream.Why(), &problem) {
			return nil, problem
		}
	}
	return nil, &Problem{Reason: ReasonFailed, Text: "no Helmyard answered there"}
}
