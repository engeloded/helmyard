package api

import (
	"context"
	"errors"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// failing answers a comment with each of these errors in turn, then takes it.
type failing struct {
	*oneTicket
	errs     []error
	comments int
}

func (f *failing) Comment(context.Context, string, string, string) error {
	f.comments++
	if f.comments > len(f.errs) {
		return nil
	}
	return f.errs[f.comments-1]
}

// What certainly wrote nothing can be tried again with the same id. What may have written is kept.
func TestOnlyWhatMayHaveWrittenIsKept(t *testing.T) {
	source := &failing{oneTicket: waiting(tracker.Todo), errs: []error{
		tracker.Fail(tracker.Limited, "Wait."),
		tracker.Fail(tracker.Invalid, "No."),
		&tracker.Error{Reason: tracker.Timeout, Message: "No answer.", Unsure: true},
	}}
	source.board.Can.Comment, source.board.Can.Comments = true, true
	source.ticket.CanComment = true
	r := newRigOf(t, func(c string) string { return c }, source)
	send := func(want, times int) {
		t.Helper()
		status, raw := r.call("POST", "/api/tasks/comment", `{"project":"AB","board":"shop","key":"AB-2","text":"x","operation":"one"}`)
		if status != want || source.comments != times {
			t.Fatalf("%d, written %d times: %s", status, source.comments, raw)
		}
	}
	send(429, 1)
	send(400, 2)
	send(504, 3)
	send(504, 3)
}

// A write that panicked may have written: whoever waits for it hears so, and the same request does not run again.
func TestAWriteThatPanickedIsUnsure(t *testing.T) {
	var all operations
	begun, let := make(chan struct{}), make(chan struct{})
	runs := 0
	send := func() (err error) {
		_, err = all.once(context.Background(), "comment", "one", func() (any, error) {
			if runs++; runs > 1 {
				return nil, nil
			}
			close(begun)
			<-let
			panic("made up")
		})
		return err
	}
	over := make(chan any)
	go func() {
		defer func() { over <- recover() }()
		_ = send()
	}()
	<-begun
	waiting := make(chan error)
	go func() { waiting <- send() }()
	close(let)
	if <-over == nil {
		t.Error("the panic was swallowed")
	}
	for _, err := range []error{<-waiting, send()} {
		var e *tracker.Error
		if !errors.As(err, &e) || !e.Unsure {
			t.Errorf("%v does not say that it may have happened", err)
		}
	}
	if runs != 1 {
		t.Errorf("it ran %d times", runs)
	}
}
