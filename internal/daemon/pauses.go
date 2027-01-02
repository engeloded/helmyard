package daemon

import (
	"os"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// pauses finds the sessions that a usage or rate limit stopped, by what their agents wrote down. It
// only reads: going on is the user's to decide.
type pauses struct {
	files map[string]limitFile // by session and conversation
}

type limitFile struct {
	path  string
	size  int64
	at    time.Time
	limit *harness.Limit
}

// look adds what it finds to the snapshot. rows and runs belong together.
func (p *pauses) look(transcript func(store.Session) (string, error), rows []store.Session, runs []store.Run, snap watcher.Snapshot) watcher.Snapshot {
	next := make(map[string]limitFile, len(rows))
	snap.Paused = map[string]harness.Limit{}
	unknown := map[string]bool{} // whether a limit stopped it, after a panic
	for i, row := range rows {
		if row.State != store.StateRunning || row.Harness.IsShell() || row.ConversationID == "" || snap.Ended[row.ID] {
			continue
		}
		key := row.ID + "|" + row.ConversationID
		var file limitFile
		if guard.Do("looking for a limit", func() error { file = p.files[key].read(transcript, row); return nil }) != nil {
			unknown[row.ID] = true
		}
		if file.path == "" {
			continue
		}
		next[key] = file
		if file.limit != nil && holds(*file.limit, runs[i].StartedAt, snap.At) {
			snap.Paused[row.ID] = *file.limit
		}
	}
	p.files = next
	// An agent that a limit stopped, or may have, is not said to have finished its turn. What it asks without
	// a word about it is what to do now.
	snap.Asks = slices.DeleteFunc(slices.Clone(snap.Asks), func(ask watcher.Ask) bool {
		_, paused := snap.Paused[ask.SessionID]
		return (paused || unknown[ask.SessionID]) && ask.Asks == marker.Message || paused && ask.Unexplained
	})
	return snap
}

// holds tells a limit from one that the session was reopened after: that one counts only until
// it resets.
func holds(limit harness.Limit, started, now time.Time) bool {
	return !limit.Since.Before(started) || limit.Until != nil && limit.Until.After(now)
}

// read looks at the file again when it changed. One that cannot be read says nothing: Chat says
// why to whoever opens the conversation.
func (f limitFile) read(transcript func(store.Session) (string, error), row store.Session) limitFile {
	if f.path == "" {
		path, err := transcript(row)
		if err != nil || path == "" {
			return limitFile{}
		}
		f.path = path
	}
	info, err := os.Stat(f.path)
	if err != nil {
		return limitFile{}
	}
	if info.Size() == f.size && info.ModTime().Equal(f.at) {
		return f
	}
	limit, err := harness.ReadLimit(f.path, harness.FormatOf(row.Harness))
	if err != nil {
		return limitFile{}
	}
	return limitFile{path: f.path, size: info.Size(), at: info.ModTime(), limit: limit}
}
