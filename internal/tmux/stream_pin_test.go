package tmux

import "testing"

// The pin is on the window that was resized, also when the session shows another by the time
// the viewer leaves.
func TestStreamLetsThePinnedWindowGoAfterASwitch(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("set-option", "-t", exactPane("a"), "status", "off")
	own := r.attach("a", 90, 25)
	p := r.view(50, 15)
	r.used(own)
	if err := p.stream.Claim(); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "50x15")
	first := r.run("display-message", "-p", "-t", exactPane("a"), "#{window_id}")
	r.run("new-window", "-t", exactPane("a"), "sleep 60")
	second := r.run("display-message", "-p", "-t", exactPane("a"), "#{window_id}")
	// A size of the user's own for the other window.
	r.run("set-option", "-w", "-t", second, "window-size", "largest")
	if err := p.stream.Close(); err != nil {
		t.Fatal(err)
	}
	if got := r.run("show-options", "-w", "-q", "-v", "-t", first, "window-size"); got != "" {
		t.Errorf("the pinned window keeps window-size %q", got)
	}
	if got := r.run("show-options", "-w", "-q", "-v", "-t", second, "window-size"); got != "largest" {
		t.Errorf("the other window has window-size %q", got)
	}
}
