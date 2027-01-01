package notifier

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

func far(key string, isOld bool) RemoteWait {
	return RemoteWait{Old: isOld, Event: Event{Key: "boxbox~" + key, Title: "my work needs you", Prompt: "Merge?", LedgerID: "row", Asks: marker.Question, Server: "boxbox", ServerName: "my-vm"}}
}

func (r *rig) seeFar(waits ...RemoteWait) {
	r.n.ObserveServer("boxbox", waits)
	for r.n.deliver(context.Background()) {
	}
}

func TestAWaitOfAnotherServerAlertsOnce(t *testing.T) {
	r := newRig(t)
	r.seeFar(far("old", true), far("new", false))
	if got := r.want(1, "what was there before is quiet")[0]; got.Key != "boxbox~new" {
		t.Fatalf("%+v", got)
	}
	r.see(0) // this machine's own list says nothing of the others
	r.seeFar(far("old", false), far("new", false))
	r.seeFar()
	r.seeFar(far("new", false))
	r.n = New(r.cfg)
	if news := r.n.ObserveServer("boxbox", []RemoteWait{far("old", false), far("third", true)}); len(news) != 1 || news[0] != "boxbox~third" {
		t.Errorf("%v", news)
	}
	r.seeFar(far("old", false), far("new", false))
	r.want(1, "after the link came back and a restart")
	if len(r.n.Waits()) != 0 {
		t.Error("it is no wait of this machine")
	}
}

// A laptop can be closed for weeks while a question waits at another server.
func TestAWaitIsKnownAfterALongTimeAway(t *testing.T) {
	r := newRig(t)
	r.seeFar(far("a", false))
	r.want(1, "asked")
	r.seeFar()
	r.now = r.now.Add(30 * 24 * time.Hour)
	r.n = New(r.cfg)
	r.see(0) // this machine's own list comes first
	if news := r.n.ObserveServer("boxbox", []RemoteWait{far("a", false)}); len(news) != 0 {
		t.Errorf("%v", news)
	}
	r.seeFar(far("a", false))
	r.want(1, "a month later")
	r.seeFar()
	r.now = r.now.Add(keepFar)
	r.see(0)
	if len(r.n.records) != 0 {
		t.Error("it is kept for ever")
	}
}

func TestWhatIsKnownOfAServerIsBounded(t *testing.T) {
	r := newRig(t)
	for i := range maxFar + 20 {
		r.n.ObserveServer("boxbox", []RemoteWait{far(strconv.Itoa(i), true)})
		r.now = r.now.Add(time.Minute)
	}
	if got := len(r.n.records); got != maxFar+1 {
		t.Errorf("%d records", got)
	}
	if r.n.records["boxbox~0"] != nil || r.n.records["boxbox~"+strconv.Itoa(maxFar+18)] == nil {
		t.Error("not the oldest went")
	}
}

func TestAnAlertOfAnotherServerIsTriedAgainOnlyWhileItWaits(t *testing.T) {
	r := newRig(t)
	r.to.refuse = 2
	r.seeFar(far("a", false), far("b", false))
	r.want(0, "refused")
	r.now = r.now.Add(time.Hour)
	r.seeFar(far("b", false))
	if got := r.want(1, "a was answered meanwhile")[0]; got.Key != "boxbox~b" {
		t.Fatalf("%+v", got)
	}
	r.seeFar()
	r.see(time.Hour, ask(marker.Question, "q", "Here?"))
	r.want(2, "its own go on")
}

// The bell has its own way in, with the time at which it rang there.
func TestTheNotifierLeavesTheBellOfOtherServersAlone(t *testing.T) {
	r := newRig(t)
	ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	bell, err := NewInApp(0, ledger)
	if err != nil {
		t.Fatal(err)
	}
	r.cfg.Transports = []Transport{bell, r.to}
	r.n = New(r.cfg)
	r.seeFar(far("a", false))
	r.want(1, "sent")
	if got := bell.Recent(0); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestBellsOfAnotherServer(t *testing.T) {
	ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	if err := ledger.AddServer(store.Server{Key: "boxbox", ServerID: "1", Name: "my-vm", Transport: "ssh", Credential: "own_key"}); err != nil {
		t.Fatal(err)
	}
	bell, err := NewInApp(0, ledger)
	if err != nil {
		t.Fatal(err)
	}
	live, stop := bell.Subscribe()
	defer stop()
	rang := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := bell.Import("boxbox", 7, Bell{ID: 7, Key: "boxbox~a", Timestamp: rang}); err != nil {
		t.Fatal(err)
	}
	if err := bell.Import("nobody", 8, Bell{ID: 8}); err == nil {
		t.Error("took a bell of a server that is not there")
	}
	got := <-live
	if got.ID == 7 || got.Server != "boxbox" || !got.Timestamp.Equal(rang) || got.Edge != "needs_human" {
		t.Errorf("%+v", got)
	}
	if rows, err := ledger.Servers(); err != nil || rows[0].BellMark != 7 {
		t.Errorf("%+v %v", rows, err)
	}
	if err := bell.Send(t.Context(), Event{Key: "own"}); err != nil {
		t.Fatal(err)
	}
	bell.Settle("boxbox", func(b Bell) bool { return b.Key != "boxbox~a" })
	if left := bell.Recent(0); len(left) != 1 || left[0].Key != "own" {
		t.Errorf("%+v", left)
	}
	if again, err := NewInApp(0, ledger); err != nil || len(again.Recent(0)) != 1 {
		t.Errorf("after a restart: %v", err)
	}
}

func TestWhatAnAlertOfAnotherServerSays(t *testing.T) {
	ev := far("a", false).Event
	for _, hide := range []bool{false, true} {
		raw, err := NewWebPush(WebPushConfig{HideTitles: hide}).payload(ev)
		if err != nil {
			t.Fatal(err)
		}
		var said map[string]string
		if err := json.Unmarshal(raw, &said); err != nil {
			t.Fatal(err)
		}
		if said["deep_link"] != "/sessions/boxbox~row?view=chat" || said["ledger_id"] != "boxbox~row" {
			t.Errorf("%v", said)
		}
		if strings.Contains(string(raw), "my-vm") == hide {
			t.Errorf("hide %v: %s", hide, raw)
		}
	}
	ev.Title = strings.Repeat("long ", 60)
	if got := titleOf(ev); len([]rune(got)) > maxTitle || !strings.HasSuffix(got, " · my-vm") {
		t.Errorf("the name of the server is cut off: %q", got)
	}
	if got := deepLink(ev); got != "/sessions/boxbox~row?view=chat" {
		t.Error(got)
	}
}

func TestAKindThatIsOffRingsForNoOtherServer(t *testing.T) {
	r := newRig(t)
	r.cfg.Switches = switchesOf(t, &keptPreferences{values: map[string]string{"alert.question": "off"}})
	r.n = New(r.cfg)
	r.seeFar(far("a", false))
	r.want(0, "off")
}
