package supervisor

import (
	"bytes"
	"errors"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestLateReceipt(t *testing.T) {
	k := newTalk(t)
	unseen := func(t *testing.T) Sent {
		t.Helper()
		k.fresh(t)
		k.doubts.bySession = nil // the session is the same in every case here
		k.write(t, claudeFinished)
		sent := k.send(t, UserMessage{Text: "hello"})
		if sent.Outcome != store.MessageUnconfirmed {
			t.Fatalf("sent = %+v", sent)
		}
		return sent
	}
	outcome := func(t *testing.T, id string) store.MessageOutcome {
		t.Helper()
		m, err := k.SentFromChat(k.row.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		return m.Outcome
	}
	t.Run("written down later", func(t *testing.T) {
		sent := unseen(t)
		if got := outcome(t, sent.ID); got != store.MessageUnconfirmed {
			t.Fatalf("before the line: %s", got)
		}
		k.write(t, claudeFinished+claudeStarted)
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if m, err := k.SentFromChat(k.row.ID, sent.ID); err != nil || m.Outcome != store.MessageDelivered {
					t.Errorf("at the same time: %+v, %v", m, err)
				}
			})
		}
		wg.Wait()
		if m, err := k.cfg.Store.SessionMessage(sent.ID); err != nil || m.Outcome != store.MessageDelivered {
			t.Errorf("on record: %+v, %v", m, err)
		}
	})
	t.Run("seen just before the next one is typed", func(t *testing.T) {
		first := unseen(t)
		k.write(t, claudeFinished+claudeStarted+claudeInterrupted)
		k.view = claudeEmpty
		k.send(t, UserMessage{Text: "next"})
		if got := outcome(t, first.ID); got != store.MessageDelivered {
			t.Errorf("the first: %s", got)
		}
	})
	t.Run("looked at long after", func(t *testing.T) {
		sent := unseen(t)
		k.write(t, claudeFinished+string(writtenAt(claudeStarted, time.Now())))
		shorten(t, map[*time.Duration]time.Duration{&lateWait: time.Minute})
		if got := outcome(t, sent.ID); got != store.MessageDelivered {
			t.Errorf("outcome %s", got)
		}
	})
	t.Run("written too long after", func(t *testing.T) {
		sent := unseen(t)
		k.write(t, claudeFinished+string(writtenAt(claudeStarted, time.Now().Add(2*lateWait))))
		if got := outcome(t, sent.ID); got != store.MessageUnconfirmed {
			t.Errorf("outcome %s", got)
		}
	})
	t.Run("the same words again", func(t *testing.T) {
		first := unseen(t)
		k.view = claudeEmpty // the user has cleared the box
		second := k.send(t, UserMessage{Text: "hello"})
		k.view = claudeEmpty
		third := k.send(t, UserMessage{Text: "hello"})
		// The line can be that of any of them.
		k.write(t, claudeFinished+claudeStarted)
		for _, sent := range []Sent{first, second, third} {
			if got := outcome(t, sent.ID); got != store.MessageUnconfirmed {
				t.Errorf("a line of an earlier one confirmed a later one: %s", got)
			}
		}
	})
	t.Run("a failed key for the same words again", func(t *testing.T) {
		unseen(t)
		k.view = claudeEmpty
		k.onSubmit = func() error {
			k.write(t, claudeFinished+claudeStarted) // can be the line of the first
			return errors.New("tmux timed out")
		}
		if sent := k.send(t, UserMessage{Text: "hello"}); sent.Outcome != store.MessageUnconfirmed {
			t.Errorf("sent = %+v", sent)
		}
	})
	t.Run("an equal message in the queue", func(t *testing.T) {
		k.fresh(t)
		k.doubts.bySession = nil
		k.write(t, claudeWorking+`{"type":"queue-operation","operation":"enqueue","timestamp":"2026-05-01T11:00:00Z","content":"hello"}`+"\n")
		to, refusal, err := k.recipientOf(ctx, k.row.ID)
		if refusal != "" || err != nil {
			t.Fatal(refusal, err)
		}
		for text, want := range map[string]bool{"hello ": true, "other ": false} {
			if got := k.endDoubt(ctx, to, errand{text: text}); got != want {
				t.Errorf("%q: twin = %v", text, got)
			}
		}
		to.talks[0].path += ".gone"
		if !k.endDoubt(ctx, to, errand{text: "other "}) {
			t.Error("a queue that cannot be read holds nothing")
		}
	})
	t.Run("the key failed after it went through", func(t *testing.T) {
		k.fresh(t)
		k.doubts.bySession = nil
		k.write(t, claudeFinished)
		k.onSubmit = func() error {
			k.write(t, claudeFinished+claudeStarted)
			return errors.New("tmux timed out")
		}
		if sent := k.send(t, UserMessage{Text: "hello"}); sent.Outcome != store.MessageDelivered {
			t.Errorf("sent = %+v", sent)
		}
	})
	t.Run("the log holds no text", func(t *testing.T) {
		var out bytes.Buffer
		log.SetOutput(&out)
		t.Cleanup(func() { log.SetOutput(os.Stderr) })
		k.fresh(t)
		k.write(t, claudeFinished)
		k.send(t, UserMessage{Text: "hello"})
		if got := out.String(); !strings.Contains(got, "unconfirmed: no receipt") || strings.Contains(got, "hello") {
			t.Errorf("log: %s", got)
		}
	})
}

// writtenNow is a transcript as an agent writes it now: a new conversation counts only what was
// written after the typing.
func writtenNow(lines string) []byte { return writtenAt(lines, time.Now().Add(time.Second)) }

// writtenAt is a transcript whose lines the agent stamped with that time.
func writtenAt(lines string, at time.Time) []byte {
	stamp := regexp.MustCompile(`"timestamp":"[^"]*"`)
	return []byte(stamp.ReplaceAllString(lines, `"timestamp":"`+at.UTC().Format(time.RFC3339Nano)+`"`))
}
