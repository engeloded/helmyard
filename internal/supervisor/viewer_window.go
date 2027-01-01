package supervisor

// How one viewer takes the window of a session.

import (
	"errors"
	"log"
	"os"
	"time"
)

// claimAgain is the pause after which input of a stream's viewer claims the window anew: a
// tmux of the user's own may have had it meanwhile.
const claimAgain = time.Second

// use notes that the user is at this viewer. tmux gives the window to a client that gets input,
// but not to one that yields, and never to a stream. A claim that only makes sure of a window
// that the stream should have is not waited for: it takes a few milliseconds, and as a rule
// changes nothing.
func (v *viewer) use() {
	v.mu.Lock()
	now := time.Now()
	yields, again := v.yields, v.streaming && now.Sub(v.usedAt) > claimAgain
	v.usedAt = now
	v.mu.Unlock()
	switch {
	case yields:
		v.claim()
	case again:
		go v.reclaim()
	}
}

// reclaim claims the window anew for a stream that holds it, unless another took it meanwhile.
func (v *viewer) reclaim() {
	v.registry.window.Lock()
	defer v.registry.window.Unlock()
	v.mu.Lock()
	gone := v.yields || v.ended || v.client == nil
	client := v.client
	v.mu.Unlock()
	if gone {
		return
	}
	// Not under v.mu, which the next key needs.
	if err := client.(streamClient).Claim(); err != nil && !errors.Is(err, os.ErrClosed) {
		log.Print(err)
	}
}

func (v *viewer) SetSize(cols, rows uint16, claim bool) error {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return errReplaced
	}
	v.mu.Lock()
	v.size.cols, v.size.rows = cols, rows
	if !claim {
		defer v.mu.Unlock()
		return v.client.SetSize(cols, rows)
	}
	v.usedAt = time.Now()
	v.mu.Unlock()
	return v.takeWindow()
}

func (v *viewer) claim() {
	if err := v.takeWindow(); err != nil {
		log.Print(err)
	}
}

// takeWindow gives the window this viewer's size, and notes that the others do not have it.
func (v *viewer) takeWindow() error {
	v.registry.window.Lock()
	defer v.registry.window.Unlock()
	v.registry.takeFrom(v)
	if !v.streaming && v.yieldStreams != nil {
		v.yieldStreams()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.claimLocked()
}

// claimLocked tells tmux that the window is this viewer's.
func (v *viewer) claimLocked() error {
	if v.client == nil {
		v.claimDue, v.superseded = true, false
		return nil
	}
	if v.streaming {
		stream := v.client.(streamClient)
		// Noted first: a stream that holds the window sizes it with this, another only keeps it.
		if err := stream.SetSize(v.size.cols, v.size.rows); err != nil || !v.yields {
			return err
		}
		if err := stream.Claim(); err != nil {
			return err
		}
		v.yields, v.claimDue = false, false
		return nil
	}
	if v.yields {
		if !v.hasDrawn {
			v.claimDue = true
		} else if err := v.client.(attachClient).StopYielding(); err != nil {
			return err
		} else {
			v.yields, v.claimDue = false, false
		}
	}
	return v.client.SetSize(v.size.cols, v.size.rows)
}

func (v *viewer) lastUse() time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.usedAt
}

func (v *viewer) isYielding() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.yields && !v.claimDue
}

func (v *viewer) Close() error {
	v.onClose()
	return nil
}
