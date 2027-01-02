package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func (r *rig) asks(answer bool, err error) {
	r.cfg.Questions = func(string, time.Time) (bool, error) { return answer, err }
}

// idleClaude launches a Claude that waits at its empty input box.
func (r *rig) idleClaude(agent string) (row store.Session, transcript string) {
	r.t.Helper()
	req := r.request(agent)
	req.Prompt = "begin" // before its first turn it has no transcript
	row = r.launched(req)
	waitFor(r.t, "the input box", func() bool {
		text, err := r.TerminalText(ctx, row.ID, false)
		return err == nil && strings.Contains(text.Text, "❯")
	})
	transcript, err := harness.Transcript(row.Harness, r.configDir(row), row.ConversationID)
	if err != nil || transcript == "" {
		r.t.Fatalf("transcript %q, %v", transcript, err)
	}
	return row, transcript
}

func (r *rig) wantRefusal(id string, want store.MessageRefusal) {
	r.t.Helper()
	before := len(r.starts())
	got, why, err := r.Deliver(ctx, id, "must not arrive", nil)
	if got != store.MessageRefused || why != want || (err != nil) != (want == store.RefusedUnchecked) {
		r.t.Fatalf("got %s %s %v, want %s", got, why, err, want)
	}
	if len(r.starts()) != before {
		r.t.Fatal("an agent was started")
	}
}

func TestDeliverToAnIdleAgent(t *testing.T) {
	for _, agent := range []string{"plain-claude", "routed-claude"} {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row, transcript := r.idleClaude(agent)
			for _, text := range []string{"first message", "$(second) `message` 'x'", "third\x1b[201~ \x07part"} {
				if got, why, err := r.Deliver(ctx, row.ID, text, nil); got != store.MessageDelivered || why != "" || err != nil {
					t.Fatalf("%s %s %v", got, why, err)
				}
				waitFor(t, "the end of the turn", func() bool { _, ended, err := harness.TurnEnd(transcript); return err == nil && ended })
			}
			got, err := harness.InputAfter(transcript, 0)
			if err != nil || len(got) != 3 || got[0].Text != "first message" || got[2].Text != "third part" {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
}

func TestDeliverRefusesAnAgentThatIsNotIdle(t *testing.T) {
	r := newRig(t)
	row, transcript := r.idleClaude("plain-claude")
	r.wantRefusal("nobody", store.RefusedNotFound)
	r.asks(true, nil)
	r.wantRefusal(row.ID, store.RefusedQuestion)
	r.asks(false, errors.New("behind"))
	r.wantRefusal(row.ID, store.RefusedUnchecked)
	r.asks(false, nil)

	release, ok := r.runs.tryAcquire(row.ID)
	if !ok {
		t.Fatal("the session is locked")
	}
	r.wantRefusal(row.ID, store.RefusedBusy)
	release()

	idle, err := os.ReadFile(transcript)
	if err != nil {
		t.Fatal(err)
	}
	working := string(idle) + `{"type":"user","message":{"role":"user","content":"work"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(working), 0o600); err != nil {
		t.Fatal(err)
	}
	r.wantRefusal(row.ID, store.RefusedTurn)
	if err := os.WriteFile(transcript, []byte(working+claudeInterrupted), 0o600); err != nil {
		t.Fatal(err)
	}
	r.wantRefusal(row.ID, store.RefusedStopped)
	if err := os.WriteFile(transcript, idle, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := r.PasteText(ctx, row.ID, "a draft"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the draft", func() bool {
		text, err := r.TerminalText(ctx, row.ID, false)
		return err == nil && strings.Contains(text.Text, "a draft")
	})
	r.wantRefusal(row.ID, store.RefusedDraft)
	if got, err := harness.InputAfter(transcript, 0); err != nil || len(got) != 0 {
		t.Fatalf("something was sent: %q %v", got, err)
	}
}

func TestDeliverRefusesAnEndedAgent(t *testing.T) {
	r := newRig(t)
	row, _ := r.idleClaude("plain-claude")
	r.endByItself(r.started(1), row) // a shell is left, which would run the message
	r.wantRefusal(row.ID, store.RefusedDead)
	r.killed(row.ID)
	r.wantRefusal(row.ID, store.RefusedDead)
}

// What the agent runs in the background does not stand in the way.
func TestDeliverWhileABackgroundCommandRuns(t *testing.T) {
	r := newRig(t)
	spec := r.agents["plain-claude"]
	spec.Env = map[string]string{childEnv: "1"}
	r.agents["plain-claude"] = spec
	row, _ := r.idleClaude("plain-claude")
	if got, why, err := r.Deliver(ctx, row.ID, "hello", nil); got != store.MessageDelivered {
		t.Fatalf("%s %s %v", got, why, err)
	}
}

func TestDeliverAsksRightBeforeTheFirstKey(t *testing.T) {
	k := newTalk(t)
	gone := errors.New("cancelled")
	if got, why, err := k.Deliver(ctx, k.row.ID, "hello", func() error { return gone }); got != store.MessageRefused || why != store.RefusedWithdrawn || !errors.Is(err, gone) {
		t.Errorf("%s %s %v", got, why, err)
	}
	k.view = claudeMenu
	called := false
	if _, why, _ := k.Deliver(ctx, k.row.ID, "hello", func() error { called = true; return nil }); why != store.RefusedScreen || called {
		t.Errorf("a menu: %s, called %v", why, called)
	}
	if len(k.submitted) > 0 {
		t.Fatalf("typed %q", k.submitted)
	}
	k.view = claudeEmpty
	k.write(t, "") // no turn ran yet
	k.onSubmit = func() error { k.write(t, string(writtenNow(claudeStarted))); return nil }
	if got, why, err := k.Deliver(ctx, k.row.ID, "hello", nil); got != store.MessageDelivered {
		t.Errorf("the first message: %s %s %v", got, why, err)
	}
}

func TestAMessageWithoutATurnIsUnconfirmed(t *testing.T) {
	r := newRig(t)
	wait := turnStartWait
	turnStartWait = 300 * time.Millisecond
	t.Cleanup(func() { turnStartWait = wait })
	spec := r.agents["plain-claude"]
	spec.Env = map[string]string{deafEnv: "1"}
	r.agents["plain-claude"] = spec
	row, _ := r.idleClaude("plain-claude")
	if got, why, err := r.Deliver(ctx, row.ID, "hello", nil); got != store.MessageUnconfirmed || why != "" || err != nil {
		t.Fatalf("%s %s %v", got, why, err)
	}
}

// Enter is not pressed once the recipient started a turn of its own.
func TestMoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(claudeFinished)
	talks, ended, err := allEnded([]conversation{{path: path}}, turnFinished)
	if err != nil || !ended || moved(talks, turnFinished) {
		t.Fatalf("ended = %v, %v, moved = %v", ended, err, moved(talks, turnFinished))
	}
	for name, added := range map[string]string{"a turn": claudeStarted, "a whole turn": claudeStarted + claudeFinished, "half a line": claudeStarted[:20], "codex": codexStarted} {
		if write(claudeFinished + added); !moved(talks, turnFinished) {
			t.Errorf("%s: not seen", name)
		}
	}
	if err := os.Remove(path); err != nil || !moved(talks, turnFinished) {
		t.Errorf("a lost transcript: %v", err)
	}
}

func TestReceived(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	for _, tc := range []struct {
		text, line string
		want       bool
	}{
		{"one\n\ttwo", `{"type":"user","message":{"role":"user","content":"\n<pasted_content id=\"a\">\none\n    two\n</pasted_content>"}}`, true},
		{"/goal ship it\n\n(Sent by x)", `{"type":"user","message":{"role":"user","content":"<command-name>/goal</command-name><command-args>ship it\n\n(Sent by x)</command-args>"}}`, true},
		{"/goal ship it", `{"type":"user","message":{"role":"user","content":"<command-name>/plan</command-name><command-args>ship it</command-args>"}}`, false},
		{"<command-name>/goal</command-name><command-args>x</command-args>", `{"type":"user","message":{"role":"user","content":"<command-name>/goal</command-name><command-args>x</command-args>"}}`, true},
		{"deploy", `{"type":"user","message":{"role":"user","content":"do not deploy"}}`, false},
		{"one two", `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"one three"}]}}`, false},
	} {
		if err := os.WriteFile(path, []byte(claudeFinished+tc.line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := received([]conversation{{path: path, size: int64(len(claudeFinished))}}, tc.text, 0); got != tc.want {
			t.Errorf("%q in %s = %v", tc.text, tc.line, got)
		}
	}
}

func TestReceivedWithPhotos(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	line := `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Image #1] \n\n<pasted_content id=\"a\">\none\ntwo\n</pasted_content id=\"a\">\n"},{"type":"image"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text   string
		photos int
		want   bool
	}{{"one\ntwo ", 1, true}, {"one\ntwo ", 2, false}, {"one\ntwo ", 0, false}, {"one ", 1, false}} {
		if got := received([]conversation{{path: path}}, tc.text, tc.photos); got != tc.want {
			t.Errorf("%q with %d photos = %v", tc.text, tc.photos, got)
		}
	}
}

// A conversation that was opened after the typing can be an old one that holds the same words.
func TestReceivedInAnotherConversation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	typed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for stamp, want := range map[string]bool{
		`"timestamp":"2026-01-02T03:04:04Z",`: false,
		`"timestamp":"2026-01-02T03:04:06Z",`: true,
		"":                                    false,
	} {
		line := `{"type":"user",` + stamp + `"message":{"role":"user","content":"go on"}}` + "\n"
		if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := received([]conversation{{path: path, since: typed}}, "go on", 0); got != want {
			t.Errorf("%s = %v", stamp, got)
		}
	}
}

// What an agent asks before its first conversation is the user's to answer. Neither a message
// nor a key of Chat may reach it, whatever is asked for.
func TestNothingIsTypedIntoAStartQuestion(t *testing.T) {
	k := newTalk(t)
	for name, screen := range map[string]string{
		"claude's trust": "────────\n Trust this folder?\n\n ❯ No, exit\n   Yes, I trust this folder\n\n enter to confirm · esc to cancel",
		"codex's trust":  " Folder access\n Trust this folder? Codex can read, edit, and run files here\n › 1. Trust and continue\n   2. Back\n enter continue · esc back",
		"a login":        " Select login method:\n ❯ 1. Claude account with subscription\n   2. Anthropic Console account",
	} {
		for _, named := range []bool{false, true} { // whether the agent says already which conversation it is in
			k.fresh(t)
			k.view = harness.Screen{Styled: screen, CursorX: 1, CursorY: 3}
			if !named {
				k.in(t, "", "", time.Time{})
			}
			if sent := k.send(t, UserMessage{Text: "hello"}); sent.Outcome != store.MessageRefused {
				t.Errorf("%s: a message of the user: %+v", name, sent)
			}
			if outcome, _, _ := k.Deliver(ctx, k.row.ID, "hello", nil); outcome != store.MessageRefused {
				t.Errorf("%s: a message: %s", name, outcome)
			}
			if refusal, err := k.PressDialogKey(ctx, k.row.ID, "Enter", Seen{Text: screen}); refusal == "" && err == nil {
				t.Errorf("%s: a key", name)
			}
			if stopped, err := k.StopAgent(ctx, k.row.ID, nil, true); stopped.Outcome != StopRefused && err == nil {
				t.Errorf("%s: a stop: %+v", name, stopped)
			}
			if len(k.keys)+len(k.submitted) > 0 {
				t.Fatalf("%s: pressed %q, typed %q", name, k.keys, k.submitted)
			}
		}
	}
}
