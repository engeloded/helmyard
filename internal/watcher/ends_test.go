package watcher

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

func interrupted(offset time.Duration) string {
	return `{"type":"user","timestamp":"` + at(offset) + `","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`
}

func TestATurnEndsWhenItsLastAnswerWasWritten(t *testing.T) {
	r := newRig(t)
	lines := []string{said(-time.Minute, "done")}
	path := r.file("t.jsonl", lines...)
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	first := r.one()
	if !first.TurnEnd.Equal(t0.Add(-time.Minute)) || first.Stopped {
		t.Fatalf("turn end = %+v", first)
	}
	// Claude's notice about a minute later writes the marker again: another wait, the same turn.
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message, WrittenAt: t0.Add(time.Minute)})
	if again := r.one(); again.ID == first.ID || !again.TurnEnd.Equal(first.TurnEnd) {
		t.Fatalf("second notice = %+v", again)
	}
	// What a command such as /model writes is no turn.
	command := `{"type":"user","timestamp":"` + at(2*time.Minute) + `","message":{"role":"user","content":"<command-name>/model</command-name>"}}`
	r.file("t.jsonl", append(lines, command)...)
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message, WrittenAt: t0.Add(3 * time.Minute)})
	if got := r.one(); !got.TurnEnd.Equal(first.TurnEnd) {
		t.Fatalf("after /model = %+v", got)
	}
}

func TestATurnWithoutAnAnswerEndsWithItsMarker(t *testing.T) {
	r := newRig(t)
	r.mark(marker.Marker{Transcript: r.file("t.jsonl", `{}`), Asks: marker.Message})
	if got := r.one(); !got.TurnEnd.Equal(t0) {
		t.Fatalf("turn end = %+v", got)
	}
}

func TestAnInterruptedTurnIsStoppedUntilTheNextAnswer(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", said(-time.Minute, "working"), interrupted(-time.Second))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	if got := r.one(); !got.Stopped {
		t.Fatalf("interrupted = %+v", got)
	}
	r.file("t.jsonl", said(-time.Minute, "working"), interrupted(-30*time.Second), said(-time.Second, "done"))
	if got := r.one(); got.Stopped {
		t.Fatalf("answered again = %+v", got)
	}
}

// A command such as /model writes lines in the user's name, which begin no turn.
func TestAnInterruptedTurnStaysStoppedThroughACommand(t *testing.T) {
	r := newRig(t)
	user := func(offset time.Duration, content string) string {
		return `{"type":"user","timestamp":"` + at(offset) + `","message":{"role":"user","content":"` + content + `"}}`
	}
	path := r.file("t.jsonl", said(-time.Minute, "working"), interrupted(-30*time.Second),
		user(-20*time.Second, "<command-name>/model</command-name>"), user(-20*time.Second, "<local-command-stdout>Set model</local-command-stdout>"))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	if got := r.one(); !got.Stopped {
		t.Fatalf("after /model = %+v", got)
	}
}

func TestBackgroundWorkIsTold(t *testing.T) {
	r := newRig(t)
	started := `{"type":"user","timestamp":"` + at(-time.Minute) + `","toolUseResult":{"backgroundTaskId":"b1"}}`
	path := r.file("t.jsonl", started, said(-time.Second, "waiting for it"))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	snap := r.w.Refresh(r.sessions)
	if !snap.Background["row"] || len(snap.Asks) != 0 {
		t.Fatalf("snapshot = %+v", snap)
	}
	r.file("t.jsonl", said(-time.Second, "done"))
	if snap = r.w.Refresh(r.sessions); snap.Background["row"] {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestACodexTurnEndsWithItsMarker(t *testing.T) {
	r := newRig(t)
	head := `{"type":"session_meta","payload":{}}` + "\n"
	path := r.file("c.jsonl", `{"type":"session_meta","payload":{}}`, `{"type":"event_msg","payload":{"type":"task_complete"}}`)
	r.mark(marker.Marker{Harness: store.HarnessCodex, Transcript: path, Asks: marker.Message, Size: int64(len(head)), SessionID: "row"})
	if got := r.one(); !got.TurnEnd.Equal(t0) || got.Stopped {
		t.Fatalf("turn end = %+v", got)
	}
}
