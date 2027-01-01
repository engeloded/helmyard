package supervisor

import (
	"bytes"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/store"
)

func TestLateReceipt(t *testing.T) {
	k := newTalk(t)
	unseen := func(t *testing.T) Sent {
		t.Helper()
		k.fresh(t)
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
	t.Run("the next one is typed", func(t *testing.T) {
		first := unseen(t)
		k.view = claudeEmpty // the user has cleared the box
		second := k.send(t, UserMessage{Text: "hello"})
		k.write(t, claudeFinished+claudeStarted)
		if got := outcome(t, first.ID); got != store.MessageUnconfirmed {
			t.Errorf("the words of the second confirmed the first: %s", got)
		}
		if got := outcome(t, second.ID); got != store.MessageDelivered {
			t.Errorf("the second: %s", got)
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
	t.Run("too late", func(t *testing.T) {
		shorten(t, map[*time.Duration]time.Duration{&lateWait: time.Nanosecond})
		sent := unseen(t)
		k.write(t, claudeFinished+claudeStarted)
		if got := outcome(t, sent.ID); got != store.MessageUnconfirmed {
			t.Errorf("outcome %s", got)
		}
	})
	t.Run("the key failed after it went through", func(t *testing.T) {
		k.fresh(t)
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
func writtenNow(lines string) []byte {
	return []byte(strings.ReplaceAll(lines, "2026-05-01T", time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02T")))
}
