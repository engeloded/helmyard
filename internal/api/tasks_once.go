package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// A page whose connection broke does not know whether its new ticket or comment was taken, and sends it again.
// With the same id it gets the first answer, and nothing is written twice.

// keepOperations is how long an answer waits for the request to come again.
const keepOperations = 10 * time.Minute

type operation struct {
	done chan struct{} // closed once out and err are set
	out  any
	err  error
}

// operations are kept in memory only. What was sent is kept as a digest.
type operations struct {
	mu  sync.Mutex
	all map[[sha256.Size]byte]*operation
}

// once runs act for the first request of this kind with this body, id included. Each further one gets its answer.
func (o *operations) once(ctx context.Context, kind string, body any, act func() (any, error)) (any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("api: operation: %w", err)
	}
	key := sha256.Sum256(append([]byte(kind+"\x00"), raw...))
	o.mu.Lock()
	first, known := o.all[key]
	if !known {
		// What stays where act panics: it may have written by then.
		first = &operation{done: make(chan struct{}), err: &tracker.Error{Reason: tracker.Broken, Message: "Nobody knows what became of it.", Unsure: true}}
		if o.all == nil {
			o.all = map[[sha256.Size]byte]*operation{}
		}
		o.all[key] = first
	}
	o.mu.Unlock()
	if known {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-first.done:
			return first.out, first.err
		}
	}
	forget := func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(o.all, key)
	}
	defer func() {
		// Those who wait get this answer either way.
		if wroteNothing(first.err) {
			forget()
		} else {
			time.AfterFunc(keepOperations, forget)
		}
		close(first.done)
	}()
	out, err := act()
	first.out, first.err = out, err
	if !wroteNothing(err) {
		first.err = unreasoned(err) // what is kept has none of the source's words for a field
	}
	return out, err
}

// unreasoned is the error without the source's reasons for refused fields.
func unreasoned(err error) error {
	var e *tracker.Error
	if !errors.As(err, &e) || e.Fields == nil {
		return err
	}
	out := *e
	out.Fields = nil
	return &out
}

// wroteNothing reports that the source said why it did not do it, so the same can be tried again. An unsure error, and
// one that is no answer of the source, may have written.
func wroteNothing(err error) bool {
	var e *tracker.Error
	return errors.As(err, &e) && !e.Unsure
}
