package watcher

import (
	"bytes"
	"io"
	"os"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/marker"
)

// claudePlanNotice is in what Claude says when its dialog about a plan is open.
const claudePlanNotice = "needs your approval for the plan"

// planWindow is how much of a transcript's end is looked through for a plan. Little follows one.
const planWindow = 256 << 10

// endsWithPlan reports that the turn of a Codex marker ended with a plan. Codex asks about it as
// soon as the turn is over, and tells no hook.
func endsWithPlan(m marker.Marker) bool {
	// Most turns end without one, which the end of the transcript tells at once.
	if !bytes.Contains(transcriptEnd(m.Transcript), []byte(`"Plan"`)) {
		return false
	}
	// A transcript that cannot be read now has no plan to approve either.
	plan, err := chat.Proposed(chat.File{ID: m.Conversation, Path: m.Transcript, Format: harness.TranscriptFormatCodex})
	return err == nil && plan.ID != ""
}

// transcriptEnd is the end of a transcript, nothing when it cannot be read.
func transcriptEnd(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	size := min(info.Size(), planWindow)
	data, err := io.ReadAll(io.NewSectionReader(f, info.Size()-size, size))
	if err != nil {
		return nil
	}
	return data
}
