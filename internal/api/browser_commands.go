package api

import (
	"context"
	"math"
	"sync"

	nativebrowser "github.com/engeloded/sessionbay/internal/browser"
)

type browserCommandRequest struct {
	ctx   context.Context
	guard nativebrowser.CommandGuard
	cmd   nativebrowser.Command
}

type browserCommandHandler func(context.Context, nativebrowser.CommandGuard, nativebrowser.Command)

// startBrowserCommands keeps input ordered while a navigation waits on DNS or
// Chromium. A new navigation cancels the current one and replaces any waiting
// navigation. The returned function is used by one socket reader.
func startBrowserCommands(ctx context.Context, send browserCommandHandler) func(nativebrowser.CommandGuard, nativebrowser.Command) bool {
	input := &browserInputQueue{ready: make(chan struct{}, 1), space: make(chan struct{}, 1)}
	navigation := make(chan browserCommandRequest, 1)
	go input.run(ctx, send)
	go func() {
		for ctx.Err() == nil {
			select {
			case request := <-navigation:
				if request.ctx.Err() == nil {
					send(request.ctx, request.guard, request.cmd)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	var cancelNavigation context.CancelFunc
	return func(guard nativebrowser.CommandGuard, cmd nativebrowser.Command) bool {
		if ctx.Err() != nil {
			return false
		}
		request := browserCommandRequest{ctx: ctx, guard: guard, cmd: cmd}
		switch cmd.Kind {
		case "take":
			// Subsequent commands must capture the new input lease.
			send(ctx, guard, cmd)
		case "navigate", "back", "reload", "return":
			if cancelNavigation != nil {
				cancelNavigation()
			}
			request.ctx, cancelNavigation = context.WithCancel(ctx)
			select {
			case <-navigation:
			default:
			}
			navigation <- request
		default:
			return input.offer(ctx, request)
		}
		return true
	}
}

const maxBrowserInput = 32

type browserInputQueue struct {
	mu      sync.Mutex
	pending []browserCommandRequest
	ready   chan struct{}
	space   chan struct{}
}

func (q *browserInputQueue) offer(ctx context.Context, request browserCommandRequest) bool {
	for ctx.Err() == nil {
		if q.enqueue(request) {
			return true
		}
		select {
		case <-q.space:
		case <-ctx.Done():
			return false
		}
	}
	return false
}

func (q *browserInputQueue) enqueue(request browserCommandRequest) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	count := len(q.pending)
	cmd := request.cmd
	if cmd.Kind == "mouse" && (cmd.Type == "mouseMoved" || cmd.Type == "mouseWheel") {
		atMotionLimit := count >= maxBrowserInput/2
		// Keep a reversal as its own ordered event when there is room. At
		// the motion limit, retain its net displacement in the pending wheel.
		if count > 0 && mergeBrowserMotion(&q.pending[count-1], request, !atMotionLimit) {
			return true
		}
		// Continuous motion must leave room for key and button transitions
		// and keep the socket reader available for navigation and control.
		if atMotionLimit {
			return true
		}
	}
	if count == maxBrowserInput {
		return false
	}
	q.pending = append(q.pending, request)
	select {
	case q.ready <- struct{}{}:
	default:
	}
	return true
}

func mergeBrowserMotion(previous *browserCommandRequest, next browserCommandRequest, preserveReversal bool) bool {
	a, b := previous.cmd, next.cmd
	if previous.guard != next.guard || a.Kind != b.Kind || a.Type != b.Type || a.Button != b.Button || a.Buttons != b.Buttons || a.Modifiers != b.Modifiers {
		return false
	}
	if b.Type == "mouseWheel" {
		if a.X != b.X || a.Y != b.Y || !boundedBrowserWheel(a.DeltaX, a.DeltaY) || !boundedBrowserWheel(b.DeltaX, b.DeltaY) ||
			preserveReversal && (reversesBrowserWheel(a.DeltaX, b.DeltaX) || reversesBrowserWheel(a.DeltaY, b.DeltaY)) {
			return false
		}
		next.cmd.DeltaX += a.DeltaX
		next.cmd.DeltaY += a.DeltaY
		if !boundedBrowserWheel(next.cmd.DeltaX, next.cmd.DeltaY) {
			return false
		}
	}
	*previous = next
	return true
}

func reversesBrowserWheel(previous, next float64) bool {
	return previous > 0 && next < 0 || previous < 0 && next > 0
}

func boundedBrowserWheel(x, y float64) bool {
	// Chromium input validation accepts wheel deltas up to this limit.
	return math.Abs(x) <= 8192 && math.Abs(y) <= 8192
}

func (q *browserInputQueue) run(ctx context.Context, send browserCommandHandler) {
	for ctx.Err() == nil {
		if request, ok := q.pop(); ok {
			send(request.ctx, request.guard, request.cmd)
			continue
		}
		select {
		case <-q.ready:
		case <-ctx.Done():
			return
		}
	}
}

func (q *browserInputQueue) pop() (browserCommandRequest, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		return browserCommandRequest{}, false
	}
	request := q.pending[0]
	q.pending[0] = browserCommandRequest{}
	q.pending = q.pending[1:]
	select {
	case q.space <- struct{}{}:
	default:
	}
	return request, true
}
