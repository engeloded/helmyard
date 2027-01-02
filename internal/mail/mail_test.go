package mail

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// rig is a room whose supervisor and clock are the test's.
type rig struct {
	t     *testing.T
	store *store.Store
	room  *Room

	mu     sync.Mutex
	now    time.Time
	why    store.MessageRefusal // what the supervisor says, "" for delivered
	unsure bool                 // it cannot tell whether a turn started
	during func()               // runs before a claim
	typed  []string
	ended  map[string]bool
	alerts []Failure
}

func newRig(t *testing.T, sessions ...string) *rig {
	t.Helper()
	r := &rig{t: t, now: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), ended: map[string]bool{}}
	var err error
	r.store, err = store.OpenWithClock(filepath.Join(t.TempDir(), "ledger.db"), r.clock)
	r.check(err)
	t.Cleanup(func() { r.check(r.store.Close()) })
	for _, id := range sessions {
		in := store.Session{ID: id, Agent: "a", Harness: store.HarnessClaude, PermissionMode: store.PermissionAsk, Cwd: "/w", TmuxSession: id, ConversationID: "c-" + id, Label: "name of " + id}
		_, err := r.store.CreateLaunch(in, store.Run{ID: "run-" + id, SessionID: id, Kind: store.RunLaunch}, nil)
		r.check(err)
		_, err = r.store.FinishStart(id, "run-"+id)
		r.check(err)
	}
	r.open()
	r.later(startSettle)
	return r
}

func (r *rig) open() {
	r.room = New(Config{Store: r.store, Deliver: r.deliver, Ended: func(id string) (bool, error) { return r.ended[id], nil },
		Alert: func(f Failure) { r.alerts = append(r.alerts, f) }, Now: r.clock})
}

func (r *rig) clock() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now }

func (r *rig) later(d time.Duration) { r.mu.Lock(); defer r.mu.Unlock(); r.now = r.now.Add(d) }

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) deliver(_ context.Context, _, text string, begin func() error) (store.MessageOutcome, store.MessageRefusal, error) {
	if r.why != "" {
		return store.MessageRefused, r.why, nil
	}
	if r.during != nil {
		r.during()
	}
	if err := begin(); err != nil {
		return store.MessageRefused, store.RefusedWithdrawn, err
	}
	r.typed = append(r.typed, text)
	if r.unsure {
		return store.MessageUnconfirmed, "", nil
	}
	return store.MessageDelivered, "", nil
}

// pass is one look at everything, some time after the last one.
func (r *rig) pass() {
	r.t.Helper()
	r.later(time.Minute)
	r.check(r.room.pass(r.t.Context()))
	r.room.work.Wait()
}

func (r *rig) send(q Request) store.Mail {
	r.t.Helper()
	m, err := r.room.Send(r.t.Context(), q)
	r.check(err)
	return m
}

func (r *rig) want(id string, state store.MailState, reason string) {
	r.t.Helper()
	m, err := r.store.Mail(id)
	r.check(err)
	if m.State != state || m.Reason != reason {
		r.t.Errorf("message %s is %s %q, want %s %q", id, m.State, m.Reason, state, reason)
	}
}

func TestAMessageWaitsUntilTheSessionIsFree(t *testing.T) {
	r := newRig(t, "a", "b")
	m := r.send(Request{From: "a", To: "b", Text: "please look", Tell: true})
	for _, why := range []store.MessageRefusal{store.RefusedTurn, store.RefusedQuestion, store.RefusedDraft} {
		r.why = why
		r.pass()
		r.want(m.ID, store.MailWaiting, string(why))
	}
	r.open() // the daemon starts anew
	r.why = ""
	r.pass()
	r.want(m.ID, store.MailDelivered, "")
	if len(r.typed) != 1 || !strings.Contains(r.typed[0], "please look") || !strings.Contains(r.typed[0], `another session, "name of a" (a)`) || !strings.Contains(r.typed[0], "approves nothing for the user") {
		t.Fatalf("typed %q", r.typed)
	}
	// The sender is told, and that ends it.
	r.pass()
	if len(r.typed) != 2 || !strings.HasPrefix(r.typed[1], "[Notice from SessionBay") || !strings.Contains(r.typed[1], m.ID) || !strings.Contains(r.typed[1], "delivered") {
		t.Fatalf("typed %q", r.typed)
	}
	r.pass()
	if open, err := r.store.OpenMail(); err != nil || len(open) != 0 || len(r.typed) != 2 || len(r.alerts) != 0 {
		t.Errorf("%+v %v %q", open, err, r.typed)
	}
}

func TestMessagesOfOneSenderGoTogetherInOrder(t *testing.T) {
	r := newRig(t, "a", "b", "c")
	for _, q := range []Request{{From: "a", Text: "one"}, {From: "a", Text: "two"}, {From: "b", Text: "three"}, {From: "a", Text: "four"}} {
		q.To = "c"
		r.send(q)
	}
	r.pass()
	if len(r.typed) != 1 || strings.Index(r.typed[0], "one") > strings.Index(r.typed[0], "two") || strings.Contains(r.typed[0], "three") {
		t.Fatalf("%q", r.typed)
	}
	r.pass()
	r.pass()
	if len(r.typed) != 3 || !strings.Contains(r.typed[1], "three") || !strings.Contains(r.typed[2], "four") {
		t.Errorf("%q", r.typed)
	}
}

func TestARepeatedRequestIsOneMessage(t *testing.T) {
	r := newRig(t, "a", "b", "c")
	q := Request{ID: "mine", From: "a", To: "b", Text: "x"}
	r.send(q)
	r.send(q)
	r.pass()
	if m := r.send(q); m.State != store.MailDelivered {
		t.Errorf("%+v", m)
	}
	r.pass()
	if len(r.typed) != 1 {
		t.Errorf("typed %q", r.typed)
	}
	q.To = "c"
	if _, err := r.room.Send(t.Context(), q); !errors.Is(err, ErrIDTaken) {
		t.Errorf("%v", err)
	}
}

func TestAnUnclearMessageIsNotSentAgain(t *testing.T) {
	r := newRig(t, "b")
	r.unsure = true
	m := r.send(Request{To: "b", Text: "x", Tell: true})
	r.pass()
	r.pass()
	r.want(m.ID, store.MailUnclear, "")
	if len(r.typed) != 1 {
		t.Errorf("typed %q", r.typed)
	}
	// Nobody can be told but the user.
	if len(r.alerts) != 1 || r.alerts[0].To != "name of b" || !strings.Contains(r.alerts[0].Says, "unclear") {
		t.Errorf("%+v", r.alerts)
	}
}

func TestAMessageThatWasCutOffIsUnclear(t *testing.T) {
	r := newRig(t, "b")
	m := r.send(Request{To: "b", Text: "x"})
	r.check(r.store.ClaimMail([]string{m.ID}))
	r.open()
	r.room.cutOff(t.Context())
	r.want(m.ID, store.MailUnclear, "")
}

func TestExpiry(t *testing.T) {
	r := newRig(t, "a", "b")
	r.why = store.RefusedTurn
	told := r.send(Request{From: "a", To: "b", Text: "x", Life: 90 * time.Second, Tell: true})
	quiet := r.send(Request{From: "a", To: "b", Text: "y", Life: 90 * time.Second})
	r.pass()
	r.pass()
	r.want(told.ID, store.MailExpired, "turn")
	r.want(quiet.ID, store.MailExpired, "turn")
	r.why = ""
	r.pass()
	if len(r.typed) != 1 || !strings.Contains(r.typed[0], told.ID) || strings.Contains(r.typed[0], quiet.ID) || !strings.Contains(r.typed[0], "Nothing was typed") {
		t.Errorf("only who asked to be told is: %q", r.typed)
	}
}

func TestCancel(t *testing.T) {
	r := newRig(t, "a", "b")
	first, second := r.send(Request{From: "a", To: "b", Text: "one", Tell: true}), r.send(Request{From: "a", To: "b", Text: "two", Tell: true})
	// It is cancelled between the look at the session and the first key.
	r.during = func() {
		if _, err := r.room.Cancel(t.Context(), first.ID, "a"); err != nil {
			t.Error(err)
		}
	}
	r.pass()
	r.during = nil
	if len(r.typed) != 0 {
		t.Fatalf("typed %q", r.typed)
	}
	r.want(first.ID, store.MailCancelled, "")
	r.why = store.RefusedDraft
	r.pass()
	if _, err := r.room.Cancel(t.Context(), second.ID, ""); err != nil {
		t.Fatal(err)
	}
	open, err := r.store.OpenMail()
	if err != nil || len(open) != 1 || open[0].Kind != store.MailNotice || !strings.Contains(open[0].Body, second.ID) {
		t.Errorf("the sender is told of what somebody else cancelled only: %+v %v", open, err)
	}
	if _, err := r.room.Cancel(t.Context(), second.ID, ""); !errors.Is(err, store.ErrMailMoved) {
		t.Errorf("%v", err)
	}
}

func TestASessionThatEnds(t *testing.T) {
	r := newRig(t, "a", "b")
	m := r.send(Request{From: "a", To: "b", Text: "x", Tell: true})
	r.ended["b"] = true
	r.pass()
	r.want(m.ID, store.MailWaiting, holdEnded) // the host may be going down
	r.pass()
	r.want(m.ID, store.MailRefused, holdEnded)
	if _, err := r.room.Send(t.Context(), Request{To: "b", Text: "x"}); !errors.Is(err, ErrEnded) {
		t.Errorf("%v", err)
	}
	// The sender ends too, so its notice goes nowhere, and causes none.
	r.ended["a"] = true
	r.pass()
	r.pass()
	if open, err := r.store.OpenMail(); err != nil || len(open) != 0 || len(r.typed) != 0 {
		t.Errorf("%+v %v %q", open, err, r.typed)
	}
}

func TestAfterAReboot(t *testing.T) {
	r := newRig(t, "back", "listed", "off")
	sent := map[string]store.Mail{}
	for _, id := range []string{"back", "listed", "off"} {
		sent[id] = r.send(Request{To: id, Text: "x"})
		_, err := r.store.MarkMissing(id, "run-"+id, store.StateRunning)
		r.check(err)
	}
	r.check(r.store.RecordBoot(t.Context(), "boot", []store.BootRecovery{
		{SessionID: "back", RunID: "run-back", Setting: store.RecoveryResume, State: store.RecoveryWaiting},
		{SessionID: "listed", RunID: "run-listed", Setting: store.RecoveryAsk, State: store.RecoveryListed},
		{SessionID: "off", RunID: "run-off", Setting: store.RecoveryOff, State: store.RecoveryClosed},
	}))
	r.pass()
	r.pass()
	r.want(sent["back"].ID, store.MailWaiting, holdRecovering)
	r.want(sent["listed"].ID, store.MailWaiting, holdClosed)
	r.want(sent["off"].ID, store.MailRefused, holdEnded)
	if len(r.typed) != 0 {
		t.Errorf("typed %q", r.typed)
	}
}

func TestASessionThatJustStarted(t *testing.T) {
	r := newRig(t, "b")
	r.later(-startSettle)
	m := r.send(Request{To: "b", Text: "x"})
	r.check(r.room.pass(t.Context()))
	r.room.work.Wait()
	r.want(m.ID, store.MailWaiting, holdStarting)
	r.pass()
	r.want(m.ID, store.MailDelivered, "")
}

func TestSendRefuses(t *testing.T) {
	r := newRig(t, "a", "b")
	_, err := r.store.CreateLaunch(store.Session{ID: "sh", Agent: "shell", Harness: store.HarnessShell, Cwd: "/w", TmuxSession: "sh"}, store.Run{ID: "run-sh", SessionID: "sh", Kind: store.RunLaunch}, nil)
	r.check(err)
	for name, tc := range map[string]struct {
		q    Request
		want error
	}{
		"nobody":     {Request{To: "nobody", Text: "x"}, store.ErrNotFound},
		"empty":      {Request{To: "b", Text: " \n"}, ErrInvalid},
		"itself":     {Request{From: "a", To: "a", Text: "x"}, ErrInvalid},
		"a stranger": {Request{From: "nobody", To: "b", Text: "x"}, ErrInvalid},
		"a shell":    {Request{To: "sh", Text: "rm -rf x"}, ErrInvalid},
		"too long":   {Request{To: "b", Text: "x", Life: MaxLife + 1}, ErrInvalid},
	} {
		if _, err := r.room.Send(t.Context(), tc.q); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestADeletedRecipient(t *testing.T) {
	r := newRig(t, "b")
	m := r.send(Request{To: "b", Text: "x", Tell: true})
	queue, err := r.store.OpenMail()
	r.check(err)
	queue[0].Recipient = "deleted"
	r.check(r.room.attend(t.Context(), "deleted", queue))
	r.want(m.ID, store.MailRefused, string(store.RefusedNotFound))
	if len(r.alerts) != 1 {
		t.Errorf("%+v", r.alerts)
	}
}

func TestEveryReasonHasWords(t *testing.T) {
	for _, why := range []store.MessageRefusal{store.RefusedTurn, store.RefusedStopped, store.RefusedQuestion, store.RefusedDraft, store.RefusedScreen, store.RefusedBusy, store.RefusedUnchecked} {
		if Words(string(why)) == string(why) {
			t.Errorf("none for %s", why)
		}
	}
	if says := Outcome(store.Mail{State: store.MailWaiting, Reason: "turn"}); says != "waiting: a turn runs" {
		t.Error(says)
	}
	if !slices.Contains([]string{"waiting"}, Outcome(store.Mail{State: store.MailWaiting})) {
		t.Error("without a reason")
	}
}
