package watcher

import (
	"bytes"
	"io"
	"os"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

// claudePlanNotice is in what Claude says when its dialog about a plan is open.
const claudePlanNotice = "needs your approval for the plan"

// planWindow is how much of a transcript's end is looked through for a plan. Little follows one.
const planWindow = 256 << 10

// codexPlan is the plan the turn ended with. Codex asks about it without telling a hook.
func (w *Watcher) codexPlan(m marker.Marker) chat.Proposal {
	look := w.codexLook(m)
	if look.plan == nil {
		plan := readCodexPlan(m)
		look.plan = &plan
	}
	return *look.plan
}

func readCodexPlan(m marker.Marker) chat.Proposal {
	// Most turns end without one, which the end of the transcript tells at once.
	if !bytes.Contains(transcriptEnd(m.Transcript), []byte(`"Plan"`)) {
		return chat.Proposal{}
	}
	// A transcript that cannot be read now has no plan to approve either.
	plan, err := chat.Proposed(chat.File{ID: m.Conversation, Path: m.Transcript, Format: harness.TranscriptFormatCodex})
	if err != nil {
		return chat.Proposal{}
	}
	return plan
}

// The Overview only needs the beginning, and its preview is separate from notification text.
func previewOf(plan chat.Proposal) string {
	const limit = 240
	text := []rune(strings.TrimLeft(strings.Join(strings.Fields(plan.Text), " "), "# "))
	if len(text) > limit {
		return string(text[:limit]) + "…"
	}
	return string(text)
}

type planLook struct {
	marker time.Time
	read   time.Time
	text   string
}

func (f *facts) claudePlanPreview(m marker.Marker, path string, now time.Time) string {
	if m.WrittenAt.Equal(f.plan.marker) && (f.plan.text != "" || now.Sub(f.plan.read) < 10*time.Second) {
		return f.plan.text
	}
	plan, _ := chat.Proposed(chat.File{ID: m.Conversation, Path: path, Format: harness.TranscriptFormatClaude})
	f.plan = planLook{marker: m.WrittenAt, read: now, text: previewOf(plan)}
	return f.plan.text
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
