package supervisor

import (
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func (r *rig) temporary(row store.Session) {
	r.t.Helper()
	if _, err := r.store.SetTemporary(row.ID, true); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) wantStopped(id string, idle time.Duration, want bool) {
	r.t.Helper()
	if got, err := r.StopIfDone(ctx, id, idle); got != want || err != nil {
		r.t.Fatalf("stopped %v, %v; want %v", got, err, want)
	}
	state := store.StateRunning
	if want {
		state = store.StateDead
	}
	if row := r.row(id); row.State != state {
		r.t.Fatalf("the session is %s, want %s", row.State, state)
	}
}

func TestATemporarySessionIsStoppedOnceItIsDone(t *testing.T) {
	r := newRig(t)
	row, _ := r.idleClaude("plain-claude")
	r.wantStopped(row.ID, 0, false) // a normal one
	r.temporary(row)
	r.wantStopped(row.ID, time.Hour, false) // not for long enough
	r.wantStopped(row.ID, 0, true)

	signals, _, err := r.store.Signals(ctx, store.SignalFilter{Limit: 100})
	if err != nil || len(signals) == 0 {
		t.Fatalf("%+v, %v", signals, err)
	}
	if last := signals[len(signals)-1]; last.Kind != store.SignalStopped || last.Reason != "temporary_done" {
		t.Errorf("told as %s %s", last.Kind, last.Reason)
	}
}

func TestATemporarySessionGoesOn(t *testing.T) {
	for name, prepare := range map[string]func(r *rig, id, transcript string){
		"a turn runs": func(_ *rig, _, transcript string) {
			sayTo(transcript, `{"type":"user","message":{"role":"user","content":"more"}}`)
		},
		"its turn was interrupted": func(_ *rig, _, transcript string) { sayTo(transcript, strings.TrimSpace(claudeInterrupted)) },
		"it asks something": func(r *rig, _, _ string) {
			r.cfg.Questions = func(string, time.Time) (bool, error) { return true, nil }
		},
		"a message waits": func(r *rig, id, _ string) {
			if _, err := r.store.AddMail(store.Mail{ID: "m", Kind: store.MailMessage, Recipient: id, Body: "next", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
				r.t.Fatal(err)
			}
		},
		"a message is queued in it": func(_ *rig, _, transcript string) {
			sayTo(transcript, `{"type":"queue-operation","operation":"enqueue","timestamp":"2099-01-01T11:00:00Z","content":"next"}`)
		},
		"something is typed in its box": func(r *rig, id, _ string) {
			r.tmux("send-keys", "-t", "="+r.row(id).TmuxSession+":", "half a thought")
			waitFor(r.t, "the draft", func() bool {
				text, err := r.TerminalText(ctx, id, false)
				return err == nil && strings.Contains(text.Text, "half a thought")
			})
		},
		"the user writes to it in Chat": func(r *rig, id, transcript string) {
			sent, err := r.SendFromChat(ctx, id, "chat-1", UserMessage{Text: "and now this"})
			if err != nil || sent.Outcome != store.MessageDelivered {
				r.t.Fatalf("%+v, %v", sent, err)
			}
			waitFor(r.t, "the end of the turn", func() bool { _, ended, err := harness.TurnEnd(transcript); return err == nil && ended })
			if r.row(id).Temporary {
				r.t.Error("it is still temporary")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			row, transcript := r.idleClaude("plain-claude")
			r.temporary(row)
			prepare(r, row.ID, transcript)
			r.wantStopped(row.ID, 0, false)
		})
	}
}

func TestATemporarySessionWithoutATurnGoesOn(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.temporary(row)
	r.wantStopped(row.ID, 0, false)
}

// A Codex does not tell which commands it left running.
func TestATemporaryCodexGoesOnWhileItsCommandRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		grace time.Duration
		want  bool
	}{
		"started with the agent, like a server": {time.Hour, true},
		"started later":                         {-time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			was := serversStart
			serversStart = tc.grace
			t.Cleanup(func() { serversStart = was })
			r := newRig(t)
			req := r.request("plain-codex")
			req.Prompt = "begin"
			req.Agent.Env = map[string]string{childEnv: "1"}
			row := r.launched(req)
			path, err := harness.Transcript(row.Harness, r.configDir(row), r.started(1).Conversation)
			if err != nil {
				t.Fatal(err)
			}
			sayTo(path, strings.TrimSpace(codexStarted))
			sayTo(path, `{"timestamp":"2026-05-01T11:01:00Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"done"}}`)
			r.input = &tap{view: harness.Screen{Styled: "────\n› \n────", CursorX: 2, CursorY: 1, Cols: 120, Height: 40}}
			r.temporary(row)
			r.wantStopped(row.ID, 0, tc.want)
		})
	}
}
