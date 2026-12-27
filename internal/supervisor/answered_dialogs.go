package supervisor

import (
	"crypto/rand"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// redrawWait is how long an agent may take to draw what a key did. A dialog that is still there
// then is really there, whether the key changed nothing or the agent asks the same again.
var redrawWait = 3 * time.Second

// answeredDialogs knows the last dialog of each session that got an answer, so that no second one
// reaches what comes after it. The zero value is ready to use.
type answeredDialogs struct {
	mu   sync.Mutex
	last map[string]answeredDialog
	// A reading is told by when it was taken, in this run of the daemon.
	run   string
	start time.Time
}

type answeredDialog struct {
	// asked are its rows without the cursor, which an answer can move.
	asked []string
	at    time.Time
	// gone is when the screen was first seen without it, zero until then.
	gone time.Time
}

func (a *answeredDialogs) begin() {
	if a.run == "" {
		a.run, a.start, a.last = rand.Text(), time.Now(), map[string]answeredDialog{}
	}
}

// name tells a reading that was taken then from all others.
func (a *answeredDialogs) name(taken time.Time) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.begin()
	return a.run + "." + strconv.FormatInt(int64(taken.Sub(a.start)), 10)
}

// taken is when a reading was taken. It is not known of one that another run of the daemon gave.
func (a *answeredDialogs) taken(reading string) (time.Time, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.begin()
	run, after, _ := strings.Cut(reading, ".")
	n, err := strconv.ParseInt(after, 10, 64)
	return a.start.Add(time.Duration(n)), err == nil && run == a.run
}

func (a *answeredDialogs) note(id string, part []string, at time.Time) {
	asked, _ := cursorRow(part)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.begin()
	a.last[id] = answeredDialog{asked: asked, at: at}
}

// see learns what the session's screen has: these rows of a dialog, or none.
func (a *answeredDialogs) see(id string, part []string, at time.Time) {
	asked, _ := cursorRow(part)
	a.mu.Lock()
	defer a.mu.Unlock()
	if last, ok := a.last[id]; ok && last.gone.IsZero() && at.After(last.at) && !slices.Equal(last.asked, asked) {
		last.gone = at
		a.last[id] = last
	}
}

// has reports that a dialog with these rows, read then, can be the one that got its answer.
func (a *answeredDialogs) has(id string, part []string, taken time.Time) bool {
	asked, _ := cursorRow(part)
	a.mu.Lock()
	defer a.mu.Unlock()
	last, ok := a.last[id]
	switch {
	case !ok:
		return false
	case !taken.After(last.at):
		return true
	case !slices.Equal(last.asked, asked), !last.gone.IsZero() && !taken.Before(last.gone):
		return false
	}
	return taken.Before(last.at.Add(redrawWait))
}
