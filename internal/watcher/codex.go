package watcher

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

// codexWaits reports that a Codex session still waits for what its marker says, by what
// Codex wrote after the hook ran. A turn is over once Codex wrote so, since another Stop
// hook can make it go on, and until the next one starts. A permission dialog is open until
// the tool's result or the end of the turn; another tool may finish beside it, and its
// completion event is no answer. When the user went back to an earlier message, Codex writes to
// another file and nothing here waits any more. It is true while the transcript cannot be read.
func (w *Watcher) codexWaits(m marker.Marker, now time.Time) bool {
	look := w.codexLook(m)
	return !look.read || look.waits && !w.codexWentBack(m.Transcript, now)
}

// wentBackEvery is how often it is looked whether a conversation goes on in another file, which takes a
// look through the folders of all days since. It is a little less than the second between two looks.
const wentBackEvery = 900 * time.Millisecond

// codexLook is what a transcript said about a marker when it had this size and time.
type codexLook struct {
	marked, written time.Time
	size            int64
	read, waits     bool
	plan            *chat.Proposal // nil until it was looked for
}

type codexBack struct {
	at   time.Time
	back bool
}

// codexLook reads what follows the marker, again only when either changed.
func (w *Watcher) codexLook(m marker.Marker) *codexLook {
	info, err := os.Stat(m.Transcript)
	if err != nil {
		return &codexLook{}
	}
	look := w.codex[m.Transcript]
	if look == nil || !look.marked.Equal(m.WrittenAt) || look.size != info.Size() || !look.written.Equal(info.ModTime()) {
		look = &codexLook{marked: m.WrittenAt, size: info.Size(), written: info.ModTime()}
		look.waits, look.read = codexSays(m)
	}
	w.codexUsed[m.Transcript] = look
	return look
}

func (w *Watcher) codexWentBack(path string, now time.Time) bool {
	was, ok := w.backs[path]
	if !ok || now.Sub(was.at) >= wentBackEvery {
		back, err := harness.CodexWentBack(path)
		was = codexBack{at: now, back: err == nil && back}
	}
	w.backsUsed[path] = was
	return was.back
}

// codexSays is codexWaits by the transcript alone. read is false when it cannot be read.
func codexSays(m marker.Marker) (waits, read bool) {
	f, err := os.Open(m.Transcript)
	if err != nil {
		return false, false
	}
	defer f.Close()
	if _, err := f.Seek(m.Size, io.SeekStart); err != nil {
		return false, false
	}
	blocking := m.Asks == marker.Dialog
	waits = blocking
	reader := bufio.NewReaderSize(f, 1<<16)
	for {
		raw, readErr := reader.ReadBytes('\n')
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type string `json:"type"`
			} `json:"payload"`
		}
		if json.Unmarshal(raw, &l) == nil {
			switch {
			case l.Type == "response_item" && blocking:
				return false, true // the tool's result
			case l.Type != "event_msg":
			case l.Payload.Type == "task_started", l.Payload.Type == "turn_aborted":
				return false, true
			case l.Payload.Type == "task_complete":
				if blocking {
					return false, true
				}
				waits = true
			}
		}
		if readErr != nil {
			return waits, true
		}
	}
}
