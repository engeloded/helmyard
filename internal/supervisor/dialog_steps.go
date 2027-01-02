package supervisor

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

var (
	// stepDrawn is how long a step of the cursor is waited for before the person gets the keys back.
	stepDrawn = time.Second
	// stepLost is when a step that nobody saw does not count any more: the agent is unlikely to take it still.
	stepLost = time.Minute
)

var twoDigits = regexp.MustCompile(`^\s*\d\d\. `)

// dialogSteps knows the last arrow key that each session got in something its agent asks, until the
// screen shows what it did. Enter goes to the line that the agent is on, so nothing is chosen by a
// screen that is behind. There is never more than one such key: then any other line that has the
// cursor proves that it arrived. The zero value is ready to use.
type dialogSteps struct {
	mu   sync.Mutex
	last map[string]dialogStep
}

type dialogStep struct {
	from dialogPlace
	at   time.Time
	pid  int // of the pane, which a session that was started again has anew
}

// dialogPlace is a line of a dialog that has the cursor. It is told by words and numbers, not by rows:
// a screen of another width wraps them anew without any key.
type dialogPlace struct{ asked, line string }

// placeIn leaves out what follows numbered lines, since that changes with the cursor.
func placeIn(part []string) dialogPlace {
	if c, ok := numberedChoiceIn(part); ok {
		return dialogPlace{asked: c.asked, line: strconv.Itoa(c.at)}
	}
	unmarked, row := cursorRow(part)
	place := dialogPlace{asked: harness.Bare(strings.Join(unmarked, "\n"))}
	if row >= 0 {
		place.line = harness.Bare(unmarked[row])
	}
	return place
}

// leadsOut reports that there is no line in that direction. Some lists go on at their other end there.
// What a line says can go on below it, further in, and lines can have gaps between them.
func leadsOut(part []string, key string) bool {
	part = trimBlank(part) // as splitHints does, so that the rows stay the same
	unmarked, row := cursorRow(part)
	if row < 0 {
		return false
	}
	c, isNumbered := numberedChoiceIn(part)
	if isNumbered && (key == "Up" || c.at < len(c.lines)-1) {
		return key == "Up" && c.at == 0
	}
	if above, hints := splitHints(unmarked); row < len(above) && slices.ContainsFunc(hints, namesEsc.MatchString) {
		unmarked = above
	}
	column := func(row string) int { return len(row) - len(strings.TrimLeft(row, " ")) }
	own, by := column(unmarked[row]), 1
	if key == "Up" {
		by = -1
	}
	for i := row + by; i >= 0 && i < len(unmarked); i += by {
		if harness.Bare(unmarked[i]) == "" || column(unmarked[i]) > own {
			continue
		}
		// A number of two digits can begin one column before.
		return column(unmarked[i]) != own && !(isNumbered && column(unmarked[i]) == own-1 && twoDigits.MatchString(unmarked[i]))
	}
	return true
}

func (d *dialogSteps) note(id string, pid int, part []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == nil {
		d.last = map[string]dialogStep{}
	}
	d.last[id] = dialogStep{from: placeIn(part), at: time.Now(), pid: pid}
}

// see learns what the screen had then: these rows of a dialog, or none beside the message box.
func (d *dialogSteps) see(id string, part []string, taken time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if step, ok := d.last[id]; ok && taken.After(step.at) && placeIn(part) != step.from {
		delete(d.last, id)
	}
}

// arrived says that the last key did, by the screen after it.
func (d *dialogSteps) arrived(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.last, id)
}

// waits reports that a key to that pane may not have arrived yet.
func (d *dialogSteps) waits(id string, pid int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	step, ok := d.last[id]
	return ok && step.pid == pid && time.Since(step.at) < stepLost
}

// step presses a key that moves the cursor. The last one has to have arrived. In what the agent asks,
// none is sent that leads out of the lines.
func (s *Supervisor) step(ctx context.Context, id string, d shownDialog, key string) error {
	if d.asks && (key == "Up" || key == "Down") {
		if leadsOut(d.part, key) {
			return nil
		}
		if _, at := cursorRow(d.part); at >= 0 { // else there is no line that Enter could miss
			s.steps.note(id, d.pane.PID, d.part) // also when it is not known whether the key came there
		}
	}
	return s.input.Press(ctx, d.pane, key)
}

// awaitStep waits until the screen shows what the last arrow key did, and reports whether it does. A
// screen that has neither a dialog nor the message box proves nothing.
func (s *Supervisor) awaitStep(ctx context.Context, id string, to recipient, most time.Duration) (bool, error) {
	for deadline := time.Now().Add(most); s.steps.waits(id, to.pane.PID); time.Sleep(dialogPoll) {
		if time.Now().After(deadline) {
			return false, nil
		}
		now := time.Now()
		shown, err := s.input.View(ctx, to.pane)
		if err != nil {
			return false, err
		}
		shown.Scrolled = false // what the agent shows is there all the same
		reading := to.withScreenChoice(shown)
		rows, no := reading.dialogIn(shown)
		if no != "" && no != store.RefusedQuestion {
			return true, nil // whoever asked is told what is there instead
		}
		if no == "" || boxShown(shown) {
			s.steps.see(id, reading.dialogBody(rows), now)
		}
	}
	return true, nil
}
