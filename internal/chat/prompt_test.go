package chat

import (
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestPageHasTheMessageBeforeIt(t *testing.T) {
	answer := `{"type":"assistant","timestamp":"2026-01-02T03:04:05Z","message":{"content":[{"type":"text","text":"work"}]}}` + "\n"
	result := `{"type":"user","timestamp":"2026-01-02T03:04:05Z","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"ok"}]}}` + "\n"
	long := "Build it\n" + strings.Repeat("é", 300)
	file := transcriptOf(t, runtime.TranscriptFormatClaude, asked("first")+"\n"+answer+asked(long)+"\n"+strings.Repeat(answer+result, 200))
	lim := limits{entries: 9, read: 4000, send: 1 << 20, chunk: 100}
	page, err := read(file, lim, (*reading).latest)
	if err != nil {
		t.Fatal(err)
	}
	if page.Prompt, err = PromptBefore(file, page.Older); err != nil {
		t.Fatal(err)
	}
	// Far more than one page may read stands between, and the page still has it.
	if page.Prompt == nil || !strings.HasPrefix(page.Prompt.Text, "Build it é") || len(page.Prompt.Text) > maxPromptText {
		t.Fatalf("prompt %+v", page.Prompt)
	}
	from, err := read(file, lim, func(r *reading) (Page, error) {
		line, _, _ := strings.Cut(page.Prompt.ID, ".")
		return r.after(r.name + "~" + line)
	})
	if err != nil || len(from.Entries) == 0 || from.Entries[0].ID != page.Prompt.ID {
		t.Fatalf("the page from the prompt does not begin with it: %v, %+v", err, from.Entries)
	}
	older, err := read(file, lim, func(r *reading) (Page, error) { return r.before(page.Older) })
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{older.Older, page.Older + "w"} {
		got, err := PromptBefore(file, cursor)
		if err != nil || got == nil || got.ID != page.Prompt.ID {
			t.Fatalf("before %s: %v, %+v", cursor, err, got)
		}
	}
}
