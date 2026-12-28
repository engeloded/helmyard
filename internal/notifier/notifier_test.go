package notifier

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/watcher"
)

var t0 = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)

type fake struct {
	mu     sync.Mutex
	got    []Event
	refuse int
}

func (f *fake) Send(_ context.Context, ev Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse > 0 {
		f.refuse--
		return errors.New("refused")
	}
	f.got = append(f.got, ev)
	return nil
}

func (f *fake) events() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Event(nil), f.got...)
}

type rig struct {
	t        *testing.T
	now      time.Time
	n        *Notifier
	to       *fake
	cfg      Config
	sessions []store.Session
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, now: t0, to: &fake{}}
	r.cfg = Config{StatePath: filepath.Join(t.TempDir(), "attention.json"), Transports: []Transport{r.to}, Now: func() time.Time { return r.now }}
	r.sessions = []store.Session{{ID: "row", Label: "my work", State: store.StateRunning}}
	r.n = New(r.cfg)
	return r
}

// see observes, lets the time pass and sends everything that is due.
func (r *rig) see(after time.Duration, asks ...watcher.Ask) []Wait {
	waits := r.n.Observe(watcher.Snapshot{Asks: asks}, r.sessions)
	r.now = r.now.Add(after)
	for r.n.deliver(context.Background()) {
	}
	return waits
}

func (r *rig) want(n int, why string) []Event {
	r.t.Helper()
	got := r.to.events()
	if len(got) != n {
		r.t.Fatalf("%s: %d alerts, want %d: %+v", why, len(got), n, got)
	}
	return got
}

func ask(kind marker.Kind, id, prompt string) watcher.Ask {
	return watcher.Ask{Conversation: "conv", SessionID: "row", Cwd: "/home/u/repo", ID: id, Asks: kind, Prompt: prompt, Since: t0}
}

func TestAQuestionAlertsAtOnceAndOnce(t *testing.T) {
	r := newRig(t)
	waits := r.see(0, ask(marker.Question, "q1", "Merge\n**now**?"))
	got := r.want(1, "a question")[0]
	want := Wait{Key: "conv|question|q1", Name: "my work", LedgerID: "row", SessionID: "conv", Cwd: "/home/u/repo",
		Asks: marker.Question, Prompt: "Merge\n**now**?", Message: "Question: Merge **now**?", Since: t0}
	if len(waits) != 1 || waits[0] != want || len(r.n.Waits()) != 1 {
		t.Fatalf("waits = %+v", waits)
	}
	if got.Title != "my work needs you" || got.LedgerID != "row" || got.Message != want.Message {
		t.Fatalf("event = %+v", got)
	}
	r.see(time.Hour, ask(marker.Question, "q1", "Merge?"))
	if waits = r.see(0); len(waits) != 0 || len(r.n.Waits()) != 0 {
		t.Fatal("answered", waits)
	}
	r.see(0, ask(marker.Question, "q2", "Again?"))
	r.want(2, "the next question")
}

func TestATurnEndGetsTwoMinutes(t *testing.T) {
	r := newRig(t)
	end := ask(marker.Message, "w1", "All done. "+strings.Repeat("word ", 100)+"Shall I push?")
	r.see(time.Minute, end)
	r.want(0, "after a minute")
	r.see(time.Minute, end)
	got := r.want(1, "after two")[0]
	if !strings.HasPrefix(got.Message, "Finished: …") || !strings.HasSuffix(got.Message, "Shall I push?") {
		t.Fatal(got.Message)
	}
	r2 := newRig(t)
	r2.see(3*time.Minute, ask(marker.Message, "w1", ""))
	r2.see(0, ask(marker.Message, "w1", ""))
	if got := r2.want(1, "without words")[0]; got.Message != "Finished its turn and waits for you" {
		t.Fatal(got.Message)
	}
}

func TestARestartRepeatsNothing(t *testing.T) {
	r := newRig(t)
	q := ask(marker.Dialog, "d1", "Claude needs your permission")
	r.see(0, q)
	r.want(1, "first")
	r.n = New(r.cfg)
	if waits := r.see(time.Hour, q); len(waits) != 1 || waits[0].Key != "conv|dialog|d1" {
		t.Fatal(waits)
	}
	r.want(1, "after a restart")
	// Unseen for a while, such as while a file could not be read, repeats nothing either.
	r.see(time.Hour)
	r.n = New(r.cfg)
	r.see(0, q)
	r.want(1, "back again")
	// Long forgotten, it is new.
	r.see(8 * 24 * time.Hour)
	r.see(0)
	r.see(0, q)
	r.want(2, "forgotten")
}

func TestADamagedStateStartsOver(t *testing.T) {
	r := newRig(t)
	if err := os.WriteFile(r.cfg.StatePath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.n = New(r.cfg)
	r.see(0, ask(marker.Question, "q1", "?"))
	r.want(1, "starts over")
	info, err := os.Stat(r.cfg.StatePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	raw, err := os.ReadFile(r.cfg.StatePath)
	if err != nil || strings.Contains(string(raw), "my work") || strings.Contains(string(raw), "/home/u") {
		t.Fatal("the state holds more than it needs", string(raw))
	}
}

func TestAHelperWithALiveParentDoesNotAlertForATurnEnd(t *testing.T) {
	r := newRig(t)
	r.sessions = []store.Session{{ID: "top", State: store.StateRunning}, {ID: "row", ParentSessionID: "top", State: store.StateRunning}}
	if waits := r.see(time.Hour, ask(marker.Message, "w", "")); len(waits) != 1 || waits[0].Name != "session in repo #row" {
		t.Fatal(waits)
	}
	r.see(0, ask(marker.Message, "w", ""))
	r.want(0, "a helper's turn end")
	r.see(0, ask(marker.Question, "q", "?"))
	r.want(1, "a helper's question")
	r.sessions = r.sessions[1:]
	r.see(3*time.Minute, ask(marker.Message, "w", ""))
	r.see(0, ask(marker.Message, "w", ""))
	r.want(2, "its parent ended")
}

func TestASessionOutsideTheApp(t *testing.T) {
	r := newRig(t)
	a := ask(marker.Question, "q", "?")
	a.SessionID = ""
	waits := r.see(0, a)
	if len(waits) != 1 || !waits[0].Outside || waits[0].LedgerID != "" || waits[0].Name != "session in repo" {
		t.Fatal(waits)
	}
}

func TestARefusedSendIsRetried(t *testing.T) {
	r := newRig(t)
	r.to.refuse = 1
	q := ask(marker.Question, "q", "?")
	r.see(0, q)
	r.see(30*time.Second, q)
	r.want(0, "backing off")
	r.see(time.Minute, q)
	r.see(0, q)
	r.want(1, "retried")
}

type twoDevices struct {
	fake
	refused bool
	sent    []string
}

func (d *twoDevices) Destinations() []string { return []string{"laptop", "phone"} }
func (d *twoDevices) SendTo(_ context.Context, to string, _ Event) error {
	if to == "phone" && !d.refused {
		d.refused = true
		return errors.New("refused")
	}
	d.sent = append(d.sent, to)
	return nil
}

func TestOnlyTheDeviceThatRefusedIsRetried(t *testing.T) {
	r := newRig(t)
	d := &twoDevices{}
	r.cfg.Transports = []Transport{d, r.to}
	r.n = New(r.cfg)
	q := ask(marker.Question, "q", "?")
	r.see(0, q)
	r.see(time.Hour, q)
	r.see(0, q)
	if strings.Join(d.sent, ",") != "laptop,phone" {
		t.Fatal(d.sent)
	}
	r.want(1, "the other transport once")
}

func TestPublicEventsLeaveOutWhatTheSessionSaid(t *testing.T) {
	r := newRig(t)
	r.see(0, ask(marker.Question, "q", "secret plan"))
	public := r.want(1, "")[0].Public()
	for _, text := range []string{public.Title, public.Message, public.Prompt, public.Cwd, public.Name} {
		if strings.Contains(text, "secret") || strings.Contains(text, "my work") || strings.Contains(text, "repo") {
			t.Fatalf("public = %+v", public)
		}
	}
	if public.Asks != marker.Question || public.LedgerID != "row" || public.Message == "" || public.Title == "" {
		t.Fatalf("public = %+v", public)
	}
}

func TestRunSendsAsSnapshotsArrive(t *testing.T) {
	to := &fake{}
	n := New(Config{Transports: []Transport{to}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx); close(done) }()
	n.Observe(watcher.Snapshot{Asks: []watcher.Ask{ask(marker.Question, "q", "?")}}, nil)
	for deadline := time.Now().Add(10 * time.Second); len(to.events()) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("nothing sent")
		}
	}
	cancel()
	<-done
}

// The pane shell of a parent may still run when its agent has ended: nobody looks after
// the helper then.
func TestAHelperOfAnEndedParentAlerts(t *testing.T) {
	r := newRig(t)
	r.sessions = []store.Session{
		{ID: "boss", State: store.StateRunning},
		{ID: "row", ParentSessionID: "boss", State: store.StateRunning},
	}
	snap := watcher.Snapshot{Asks: []watcher.Ask{ask(marker.Message, "1", "done")}, Ended: map[string]bool{"boss": true}}
	r.n.Observe(snap, r.sessions)
	r.now = r.now.Add(settle)
	for r.n.deliver(context.Background()) {
	}
	r.want(1, "the parent's agent has ended")
}

func TestAKindThatIsOffDoesNotAlert(t *testing.T) {
	r := newRig(t)
	switches := switchesOf(t, &keptPreferences{})
	r.cfg.Switches = switches
	r.n = New(r.cfg)
	set := func(kind marker.Kind, on bool) {
		t.Helper()
		if err := switches.Set(kind, on); err != nil {
			t.Fatal(err)
		}
	}
	set(marker.Question, false)
	old := ask(marker.Question, "q1", "Merge?")
	if waits := r.see(0, old); len(waits) != 1 || len(r.n.Waits()) != 1 {
		t.Fatal("it waits all the same", waits)
	}
	r.want(0, "off")
	set(marker.Question, true)
	r.see(time.Hour, old)
	r.want(0, "on again, and the old one stays quiet")
	r.n = New(r.cfg)
	r.see(time.Hour, old)
	r.want(0, "after a restart")
	r.see(0, old, ask(marker.Question, "q2", "Again?"))
	r.want(1, "the next one")
}

func TestASwitchIsAskedWhenTheAlertIsDue(t *testing.T) {
	r := newRig(t)
	switches := switchesOf(t, &keptPreferences{})
	r.cfg.Switches = switches
	r.n = New(r.cfg)
	end := ask(marker.Message, "w1", "Done.")
	r.see(time.Minute, end)
	if err := switches.Set(marker.Message, false); err != nil {
		t.Fatal(err)
	}
	r.see(time.Minute, end)
	r.want(0, "turned off within the two minutes")

	// An alert that is being retried stops.
	r.to.refuse = 1
	q := ask(marker.Question, "q", "?")
	r.see(0, end, q)
	if err := switches.Set(marker.Question, false); err != nil {
		t.Fatal(err)
	}
	r.see(time.Hour, end, q)
	r.see(0, end, q)
	r.want(0, "turned off before the retry")
}

// Off and on again before the retry is due: the alert that failed is not sent after all.
func TestTurningAKindOffDropsItsRetries(t *testing.T) {
	for name, restart := range map[string]bool{"running": false, "over a restart": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			switches := switchesOf(t, &keptPreferences{})
			r.cfg.Switches = switches
			r.n = New(r.cfg)
			r.to.refuse = 1
			q, plan := ask(marker.Question, "q", "?"), ask(marker.Plan, "p", "!")
			r.see(0, q)
			r.want(0, "refused")
			for _, on := range []bool{false, true} {
				if restart && on {
					r.n = New(r.cfg)
				}
				if err := switches.Set(marker.Question, on); err != nil {
					t.Fatal(err)
				}
			}
			r.see(time.Hour, q)
			r.see(0, q)
			r.want(0, "dropped")
			r.see(0, q, plan)
			r.want(1, "another kind goes on")
		})
	}
}
