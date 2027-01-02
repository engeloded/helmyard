package chat

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func TestReadBatch(t *testing.T) {
	const line = `{"session_id":"c1","hook_event_name":"MessageDisplay","turn_id":"t","message_id":"m1","index":2,"final":true,"delta":"a\n"}`
	got, err := ReadBatch(runtime.TranscriptFormatClaude, []byte(line))
	if want := (Batch{Conversation: "c1", Message: "m1", Index: 2, Final: true, Text: "a\n"}); err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
	for name, body := range map[string]string{
		"no JSON":         `secret`,
		"another event":   strings.Replace(line, "MessageDisplay", "Stop", 1),
		"no message":      strings.Replace(line, `"m1"`, `""`, 1),
		"no conversation": strings.Replace(line, `"c1"`, `""`, 1),
		"a subagent":      strings.Replace(line, `"turn_id"`, `"agent_id":"a1","turn_id"`, 1),
		"no such index":   strings.Replace(line, `:2`, `:-1`, 1),
	} {
		if _, err := ReadBatch(runtime.TranscriptFormatClaude, []byte(body)); !errors.Is(err, ErrBadBatch) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ReadBatch(runtime.TranscriptFormatCodex, []byte(line)); !errors.Is(err, ErrBadBatch) {
		t.Errorf("an agent that reports nothing: %v", err)
	}
}

func TestDrafts(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	batch := func(message string, index int, final bool, text string) Batch {
		return Batch{Session: "s1", Conversation: "c1", Message: message, Index: index, Final: final, Text: text}
	}
	for name, tc := range map[string]struct {
		batches []Batch
		after   time.Duration
		want    string
	}{
		"nothing yet":       {},
		"grows":             {batches: []Batch{batch("m1", 0, false, "\n# A\n\n"), batch("m1", 1, false, "b\n")}, want: "# A\n\nb"},
		"only blanks":       {batches: []Batch{batch("m1", 0, false, "\n\n")}},
		"the next message":  {batches: []Batch{batch("m1", 0, true, "a"), batch("m2", 0, false, "b\n")}, want: "b"},
		"a batch is gone":   {batches: []Batch{batch("m1", 0, false, "a\n"), batch("m1", 2, false, "c\n"), batch("m1", 3, true, "d")}, want: "a"},
		"the start is gone": {batches: []Batch{batch("m1", 1, false, "b\n")}},
		"a batch twice":     {batches: []Batch{batch("m1", 0, false, "a\n"), batch("m1", 0, false, "a\n")}, want: "a"},
		"complete":          {batches: []Batch{batch("m1", 0, true, "a")}, after: finalDraftAge, want: "a"},
		"complete, later":   {batches: []Batch{batch("m1", 0, true, "a")}, after: finalDraftAge + 1},
		"a long pause":      {batches: []Batch{batch("m1", 0, false, "a\n")}, after: draftAge, want: "a"},
		"never completed":   {batches: []Batch{batch("m1", 0, false, "a\n")}, after: draftAge + 1},
	} {
		var d Drafts
		for _, b := range tc.batches {
			d.Add(b, start)
		}
		got := d.Of("s1", "c1", start.Add(tc.after))
		if (got == nil) != (tc.want == "") || got != nil && (got.Text != tc.want || !got.At.Equal(start)) {
			t.Errorf("%s: %+v", name, got)
		}
		if d.Of("s1", "c2", start) != nil || d.Of("s2", "c1", start) != nil {
			t.Errorf("%s: shown elsewhere", name)
		}
		if tc.after > 0 && tc.want == "" && len(d.held) > 0 {
			t.Errorf("%s: still held", name)
		}
	}
}

func TestDraftsStaySmall(t *testing.T) {
	var d Drafts
	now := time.Now()
	for i := range maxDrafts + 5 {
		d.Add(Batch{Session: fmt.Sprint(i), Conversation: "c", Message: "m", Text: "a"}, now.Add(time.Duration(i)))
	}
	if len(d.held) != maxDrafts || d.Of("4", "c", now) != nil || d.Of("5", "c", now) == nil {
		t.Errorf("holds %d", len(d.held))
	}
	for i := range 3 {
		d.Add(Batch{Session: "long", Conversation: "c", Message: "m", Index: i, Text: strings.Repeat("ä", maxMessage/3)}, now)
	}
	if got := d.Of("long", "c", now); got == nil || len(got.Text) != maxMessage {
		t.Error("a long message has the length an entry has")
	}
	d.Add(Batch{Session: "new", Message: "m"}, now.Add(draftAge+time.Second))
	if len(d.held) != 1 {
		t.Errorf("still holds %d that are over", len(d.held)-1)
	}
}
