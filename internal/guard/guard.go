// Package guard keeps a panic where it happened. A bug in one place, such as in reading what a new
// version of an agent writes, must not end the daemon with all that it serves.
//
// Whoever uses it releases locks by defer, or the panic leaves them taken.
package guard

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Crash is a panic as an error. It holds nothing of the panic's value, which can have text of a
// conversation in it.
type Crash struct {
	Site string // what was being done
	Kind string // the type of the panic's value
}

func (c *Crash) Error() string { return fmt.Sprintf("%s crashed (%s)", c.Site, c.Kind) }

// IsCrash reports that the error comes from a panic.
func IsCrash(err error) bool {
	var crash *Crash
	return errors.As(err, &crash)
}

// Do returns what do returns, or a Crash when it panics. site names what is done, with nothing that
// is private or different each time.
func Do(site string, do func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = note(site, value)
		}
	}()
	return do()
}

// again is how long Keep waits after a panic.
var again = 10 * time.Second

// Keep runs a loop until it returns, and begins it anew a while after a panic.
func Keep(ctx context.Context, site string, loop func(context.Context)) {
	for ctx.Err() == nil {
		if Do(site, func() error { loop(ctx); return nil }) == nil {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(again):
		}
	}
}

// Handler cuts off a request whose handler panics, as net/http does, which would log the value.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			value := recover()
			if value == nil {
				return
			}
			if err, ok := value.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
				_ = note("a request", value)
			}
			panic(http.ErrAbortHandler)
		}()
		next.ServeHTTP(w, r)
	})
}

// noted has the places that are in the log already: one that is reached each second is there once.
var noted sync.Map

// note is called by the deferred function that recovered.
func note(site string, value any) *Crash {
	crash := &Crash{Site: site, Kind: fmt.Sprintf("%T", value)}
	calls := callers()
	place := site
	if len(calls) > 0 {
		place += " " + calls[0]
	}
	if _, was := noted.LoadOrStore(place, true); !was {
		log.Printf("guard: %v, and the rest goes on. This is a bug in SessionBay. It is logged once. At: %s", crash, strings.Join(calls, " < "))
	}
	return crash
}

// maxCalls is how many functions of a panic are logged.
const maxCalls = 12

// module is what the names of all of SessionBay's functions begin with.
const module = "github.com/engeloded/sessionbay/internal/"

// callers are the functions that panicked, the innermost first, without those of the runtime.
func callers() []string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	var out []string
	panicked := false
	for {
		frame, more := frames.Next()
		switch {
		case frame.Function == "runtime.gopanic":
			panicked, out = true, nil
		case panicked && !strings.HasPrefix(frame.Function, "runtime."):
			out = append(out, fmt.Sprintf("%s:%d", strings.TrimPrefix(frame.Function, module), frame.Line))
		}
		if !more || len(out) == maxCalls {
			return out
		}
	}
}
