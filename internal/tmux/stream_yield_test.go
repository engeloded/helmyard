package tmux

import (
	"context"
	"testing"
)

// A client that tmux sizes the window for takes it from the stream that holds it, a pinned
// size too, and the stream takes it back by a claim.
func TestStreamYieldsTheWindowToAnAttachedClient(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("set-option", "-t", exactPane("a"), "status", "off")
	own := r.attach("a", 90, 25)
	p := r.view(50, 15)
	r.used(own) // used after the viewer: taking the window back needs a pinned size
	if err := p.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "50x15")
	r.YieldStreams(context.Background(), "a")
	r.until("a", "#{window_width}x#{window_height}", "90x25")
	if err := p.stream.SetSize(60, 20); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "90x25")
	if err := p.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "60x20")
}
