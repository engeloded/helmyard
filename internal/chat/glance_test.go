package chat

import (
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestGlance(t *testing.T) {
	const (
		user = `{"type":"user","message":{"role":"user","content":"please"}}` + "\n"
		said = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"First part.\n\n## The **import** skips\nempty ` + "`rows`" + ` now."}]}}` + "\n"
		ran  = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"npm test\nnpm run lint"}}]}}` + "\n"
		came = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"18 passed"}]}}` + "\n"
	)
	long := strings.Replace(said, "First part.", strings.Repeat("long ", 40<<10), 1)
	for _, tc := range []struct {
		name, lines string
		want        *Glance
	}{
		{"nothing", "", nil},
		{"only the user", user, nil},
		{"the end of a message on one line, without marks", user + said, &Glance{Text: "The import skips empty rows now."}},
		{"a call and not its result", user + said + ran + came, &Glance{Verb: VerbRun, Text: "npm test"}},
		{"what the user says later changes nothing", said + user, &Glance{Text: "The import skips empty rows now."}},
		{"a half written line waits", said + ran[:40], &Glance{Text: "The import skips empty rows now."}},
		{"a line longer than what is read", ran + long, nil},
	} {
		got, err := ReadGlance(transcriptOf(t, runtime.TranscriptFormatClaude, tc.lines))
		if err != nil || (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("%s: %+v, %v", tc.name, got, err)
		}
	}
	got, err := ReadGlance(transcriptOf(t, runtime.TranscriptFormatClaude, strings.Replace(said, "empty", strings.Repeat("é", 400), 1)))
	if err != nil || got == nil || len(got.Text) > maxGlance+len("…") || !strings.HasSuffix(got.Text, "…") {
		t.Errorf("a long text: %+v, %v", got, err)
	}
}

func TestLastMessage(t *testing.T) {
	said := func(text string) string {
		return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	}
	const ran = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}` + "\n"
	enough := strings.Repeat("word ", 30)
	for _, tc := range []struct{ name, lines, want string }{
		{"nothing", "", ""},
		{"only a call", ran, ""},
		{"a short end comes with what is before it, without marks", said(`All **done**.\n\nShall I go on?`), "All done. Shall I go on?"},
		{"a long end stands alone", said(`Before.\n\n` + enough), strings.TrimSpace(enough)},
		{"a call after it changes nothing", said("Done.") + ran, "Done."},
	} {
		if got, err := ReadLastMessage(transcriptOf(t, runtime.TranscriptFormatClaude, tc.lines)); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v", tc.name, got, err)
		}
	}
	got, err := ReadLastMessage(transcriptOf(t, runtime.TranscriptFormatClaude, said(strings.Repeat("é", 1000))))
	if err != nil || len(got) > maxLast+len("…") || !strings.HasSuffix(got, "…") {
		t.Errorf("a long text: %d bytes, %v", len(got), err)
	}
}
