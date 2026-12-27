package supervisor

import (
	"context"
	"sync"
	"time"
)

// This file has what macOS needs, so that it is tested everywhere.

const (
	// askedWithin is how much later than an agent the daemon may be asked to end when a
	// shutdown or a logout ends both.
	askedWithin = 3 * time.Second
	// samePass is how long an answer holds, for the sessions that are looked at in one go.
	samePass = time.Second
)

// stoppingWhenAsked tells a shutdown by its effect. macOS has nothing that can be asked whether
// it shuts down or logs the user out, but in both cases launchd asks the daemon to end. So an
// agent's end counts only when nobody has asked for that a moment later. If it was just a
// restart of the daemon, the next one looks at the session again.
func stoppingWhenAsked(asked <-chan struct{}) func(context.Context) (bool, error) {
	var mu sync.Mutex
	// What a new daemon finds ended did so before.
	upAt := time.Now()
	return func(ctx context.Context) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		wait := askedWithin
		if time.Since(upAt) <= samePass {
			wait = 0
		}
		select {
		case <-asked:
			return true, nil
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(wait):
		}
		select {
		case <-asked: // both at once
			return true, nil
		default:
		}
		if wait > 0 {
			upAt = time.Now()
		}
		return false, nil
	}
}
