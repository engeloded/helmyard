package tmux

import (
	"context"
	"strings"
	"testing"
)

// A pane that was closed a moment ago takes no input, and that must not be confirmed.
func TestStreamDoesNotConfirmInputToAClosedPane(t *testing.T) {
	for _, paste := range []bool{false, true} {
		r := newStreamRig(t, 80, 24)
		p := r.view(80, 24)
		ctx := context.Background()
		if _, err := p.stream.Write([]byte("a")); err != nil {
			t.Fatal(err)
		}
		if err := p.stream.Paste(ctx, "b", false); err != nil {
			t.Fatal(err)
		}
		if err := p.stream.Confirm(ctx); err != nil {
			t.Fatalf("input to a live pane: %v", err)
		}
		// The stream still shows the pane that is then closed: it looks a moment later.
		shown := p.stream.shown()
		r.run("split-window", "-d", "-t", shown, "sleep 60")
		r.run("kill-pane", "-t", shown)
		if paste {
			if err := p.stream.Paste(ctx, strings.Repeat("x", 10), false); err == nil {
				t.Error("a paste into a closed pane is confirmed")
			}
			if got := r.run("list-buffers"); got != "" {
				t.Errorf("a buffer is left: %q", got)
			}
			continue
		}
		if _, err := p.stream.Write([]byte("lost")); err != nil {
			t.Fatal(err)
		}
		if err := p.stream.Confirm(ctx); err == nil {
			t.Error("keys to a closed pane are confirmed")
		}
	}
}
