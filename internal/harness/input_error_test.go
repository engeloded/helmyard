package harness

import (
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/store"
)

func TestNewInputError(t *testing.T) {
	for _, tc := range []struct {
		name          string
		kind          store.Harness
		before, after string
		want          string
	}{
		{"codex new", store.HarnessCodex, "■ An old fault", "\x1b[1m■ The image could not be saved\x1b[0m", "The image could not be saved"},
		{"claude new", store.HarnessClaude, "", "  ⎿  Error: Could not add image", "Error: Could not add image"},
		{"old", store.HarnessCodex, "■ Old fault", "a line\n■ Old fault", ""},
		{"output without an error marker", store.HarnessCodex, "", "• Error: this is regular output", ""},
		{"identical error already visible", store.HarnessCodex, "■ Old fault", "■ Old fault\n■ Old fault", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := func(history string) Screen {
				return Screen{Styled: history + "\n─────\n› \n─────", CursorX: 2, CursorY: strings.Count(history, "\n") + 2}
			}
			if got := NewInputError(tc.kind, view(tc.before), view(tc.after)); got != tc.want {
				t.Fatalf("error = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInputErrorDoesNotCompareDifferentPaneSizes(t *testing.T) {
	before := Screen{Styled: "─────\n› \n─────", CursorX: 2, CursorY: 1, Cols: 80, Height: 20}
	after := Screen{Styled: "■ Already printed\n─────\n› \n─────", CursorX: 2, CursorY: 2, Cols: 80, Height: 24}
	if got := NewInputError(store.HarnessCodex, before, after); got != "" {
		t.Fatalf("reported %q after a resize", got)
	}
}
