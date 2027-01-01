package tmux

import (
	"context"
	"strings"
	"testing"
)

// commands stands in for the control client's input, and calls asked for a confirmation.
type commands struct {
	sent  strings.Builder
	asked func()
}

func (c *commands) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "confirm") {
		c.asked()
	}
	return c.sent.Write(p)
}

func (c *commands) Close() error { return nil }

// Input goes to the pane that was shown when it came, whatever is shown once the pane before
// has been confirmed.
func TestStreamKeepsThePaneOfItsInput(t *testing.T) {
	for _, paste := range []bool{false, true} {
		sent := &commands{}
		c := &Stream{stdin: sent, marks: func(word string) string { return word }, pane: "%2", sentTo: "%1", unconfirmed: true}
		sent.asked = func() {
			c.mu.Lock()
			c.pane = "%3"
			c.mu.Unlock()
			c.confirmed(false)
		}
		if paste {
			// With no text there is nothing to load: the Enter is all.
			if err := c.Paste(context.Background(), "", true); err != nil {
				t.Fatal(err)
			}
		} else if _, err := c.Write([]byte("\r")); err != nil {
			t.Fatal(err)
		}
		if got := sent.sent.String(); strings.Contains(got, "%3") || !strings.Contains(got, "send-keys -t %2 -H 0d") {
			t.Errorf("paste %t: sent %q", paste, got)
		}
	}
}
