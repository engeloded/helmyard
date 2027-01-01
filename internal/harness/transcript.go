package harness

import "github.com/engeloded/sessionbay/internal/store"

// TranscriptFormat names the line format of an agent's transcripts.
type TranscriptFormat string

const (
	TranscriptFormatClaude TranscriptFormat = "claude"
	TranscriptFormatCodex  TranscriptFormat = "codex"
)

// FormatOf is the format of what the agent writes down.
func FormatOf(h store.Harness) TranscriptFormat {
	if h == store.HarnessCodex {
		return TranscriptFormatCodex
	}
	return TranscriptFormatClaude
}
