package supervisor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestAgentMailAfterCodexTurn(t *testing.T) {
	const body = "Synthetic message for the Codex recipient."
	for _, tc := range []struct {
		name, tail string
		hold       store.MessageRefusal
	}{
		{"completed", `{"timestamp":"2026-05-01T11:01:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done"}}`, ""},
		{"completion without a time", `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done","error":null}}`, ""},
		{"failure with a message", `{"timestamp":"2026-05-01T11:01:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"partial","error":{"message":"fixture error"}}}`, store.RefusedStopped},
		{"no answer", `{"timestamp":"2026-05-01T11:01:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":null}}`, store.RefusedStopped},
		{"interrupted", `{"type":"event_msg","payload":{"type":"turn_aborted"}}`, store.RefusedStopped},
		{"running", "", store.RefusedTurn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			req := r.request("plain-codex")
			req.Prompt = "Synthetic starting prompt"
			recipient := r.launched(req)
			start := r.started(1)
			path, err := harness.Transcript(recipient.Harness, r.configDir(recipient), start.Conversation)
			if err != nil || path == "" {
				t.Fatalf("recipient transcript: %q, %v", path, err)
			}
			sayTo(path, strings.TrimSpace(codexStarted))
			if tc.tail != "" {
				sayTo(path, tc.tail)
			}
			sender := r.launched(r.request("plain-claude"))
			composer := func(text string) harness.Screen {
				return harness.Screen{
					Styled:  "────\n› " + strings.ReplaceAll(text, "\n", "\n  ") + "\n────",
					CursorX: 2, CursorY: 1, Cols: 120, Height: 40,
				}
			}
			input := &tap{view: composer("")}
			pasted := 0
			input.onPaste = func() {
				pasted++
				input.view = composer(input.typing)
			}
			input.onSubmit = func() error {
				sayTo(path, strings.TrimSpace(codexStarted))
				quoted, err := json.Marshal(input.typing)
				if err != nil {
					return err
				}
				sayTo(path, `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":`+string(quoted)+`}]}}`)
				return nil
			}
			r.input = input
			now := r.run(recipient.ID).StartedAt.Add(time.Minute)
			room := mail.New(mail.Config{
				Store: r.store, Deliver: r.Deliver, Now: func() time.Time { return now },
				Ended: func(string) (bool, error) { return false, nil },
			})
			message, err := room.Send(ctx, mail.Request{From: sender.ID, To: recipient.ID, Text: body})
			if err != nil {
				t.Fatal(err)
			}
			run, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				room.Run(run)
			}()
			defer func() { cancel(); <-done }()
			var status store.Mail
			waitFor(t, "the delivery decision", func() bool {
				status, err = r.store.Mail(message.ID)
				return err == nil && (status.State.Ended() || status.Reason != "")
			})
			cancel()
			<-done
			wantState, wantInputs := store.MailWaiting, 0
			if tc.hold == "" {
				wantState, wantInputs = store.MailDelivered, 1
			}
			if status.State != wantState || status.Reason != string(tc.hold) {
				t.Errorf("mail state %s:%s, want %s:%s", status.State, status.Reason, wantState, tc.hold)
			}
			got, err := harness.InputAfter(path, 0)
			if err != nil || len(got) != wantInputs || len(input.submitted) != wantInputs || pasted != wantInputs {
				t.Fatalf("receipt count=%d, submitted=%d, paste attempts=%d, want %d, error=%v",
					len(got), len(input.submitted), pasted, wantInputs, err)
			}
			if wantInputs == 1 && (input.submitKey != "Enter" || got[0].Text != input.submitted[0] || !strings.Contains(got[0].Text, body)) {
				t.Fatal("the recipient did not take the message on Enter")
			}
		})
	}
}
