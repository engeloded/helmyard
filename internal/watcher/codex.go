package watcher

import (
	"bufio"
	"encoding/json"
	"io"
	"os"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

// codexWaits reports that a Codex session still waits for what its marker says, by what
// Codex wrote after the hook ran. A turn is over once Codex wrote so, since another Stop
// hook can make it go on, and until the next one starts. A permission dialog is open until
// the tool's result or the end of the turn; another tool may finish beside it, and its
// completion event is no answer. When the user went back to an earlier message, Codex writes to
// another file and nothing here waits any more. It is true while the transcript cannot be read.
func codexWaits(m marker.Marker) bool {
	f, err := os.Open(m.Transcript)
	if err != nil {
		return true
	}
	defer f.Close()
	if _, err := f.Seek(m.Size, io.SeekStart); err != nil {
		return true
	}
	blocking := m.Asks == marker.Dialog
	waits := blocking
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
				return false // the tool's result
			case l.Type != "event_msg":
			case l.Payload.Type == "task_started", l.Payload.Type == "turn_aborted":
				return false
			case l.Payload.Type == "task_complete":
				if blocking {
					return false
				}
				waits = true
			}
		}
		if readErr != nil {
			if waits {
				back, err := harness.CodexWentBack(m.Transcript)
				return err != nil || !back
			}
			return false
		}
	}
}
