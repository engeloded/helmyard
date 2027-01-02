package recovery

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

func with(recovery store.Recovery, action, parent string) func(*store.Session) {
	return func(s *store.Session) { s.Recovery, s.Action, s.ParentSessionID = recovery, action, parent }
}

func actions(name string) store.Recovery {
	return map[string]store.Recovery{"go-on": store.RecoveryContinue, "careful": store.RecoveryAsk, "never": store.RecoveryOff, "wrong": "sometimes"}[name]
}

func TestEverySetting(t *testing.T) {
	h := newHost(t)
	h.cfg.ActionDefault = actions
	h.noted()
	for id, change := range map[string]func(*store.Session){
		"default":         nil,
		"unknown-action":  with("", "gone", ""),
		"wrong-action":    with("", "wrong", ""),
		"own-resume":      with(store.RecoveryResume, "never", ""),
		"own-continue":    with(store.RecoveryContinue, "careful", ""),
		"own-ask":         with(store.RecoveryAsk, "go-on", ""),
		"own-off":         with(store.RecoveryOff, "go-on", ""),
		"action-continue": with("", "go-on", ""),
		"action-ask":      with("", "careful", ""),
		"action-off":      with("", "never", ""),
	} {
		h.add(id, change)
	}
	r := h.reboot()
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{
		"default": "back", "unknown-action": "back", "wrong-action": "back", "own-resume": "back", "own-continue": "back", "action-continue": "back",
		"own-ask": "listed", "action-ask": "listed", "own-off": "closed", "action-off": "closed",
	})
	for id, prompts := range h.prompts {
		if told := prompts[0] != ""; told != strings.HasSuffix(id, "-continue") || len(prompts) != 1 {
			t.Errorf("%s was told %q", id, prompts)
		}
	}
	list := listed(t, r)
	if got := ids(list); !slices.Equal(got, []string{"action-ask", "own-ask"}) || list["own-ask"].Reason != reasonAsk || list["own-ask"].Waiting || !list["own-ask"].AfterReboot {
		t.Fatalf("listed %+v", list)
	}
}

func TestGlobalDefault(t *testing.T) {
	for setting, want := range map[store.Recovery]store.RecoveryState{"": "back", store.RecoveryContinue: "back", store.RecoveryAsk: "listed", store.RecoveryOff: "closed"} {
		h := newHost(t)
		h.cfg.Default = setting
		h.noted()
		h.add("a", nil)
		h.check(h.reboot().Run(ctx))
		h.want(map[string]store.RecoveryState{"a": want})
		if told := len(h.prompts["a"]) == 1 && h.prompts["a"][0] != ""; told != (setting == store.RecoveryContinue) {
			t.Errorf("default %q: told %v", setting, h.prompts["a"])
		}
	}
}

func TestHelpers(t *testing.T) {
	h := newHost(t)
	h.cfg.ActionDefault = actions
	h.noted()
	h.add("deleted", nil)
	h.add("stopped", nil)
	h.add("top", with(store.RecoveryContinue, "", ""))
	h.add("asks", with(store.RecoveryAsk, "", ""))
	h.add("off", with(store.RecoveryOff, "", ""))
	h.add("fails", nil)
	h.fail["fails"] = 1 << 30
	for _, parent := range []string{"deleted", "stopped", "top", "asks", "off", "fails"} {
		h.add("of-"+parent, with("", "", parent))
	}
	h.add("nested", with("", "go-on", "of-top"))
	h.add("nested-asks", with("", "", "of-asks"))
	h.add("top-own", with(store.RecoveryResume, "", "top"))
	h.add("of-top-own", with("", "", "top-own"))
	h.add("top-own-ask", with(store.RecoveryAsk, "", "top"))
	h.add("of-top-own-ask", with("", "", "top-own-ask"))
	h.add("top-action-off", with("", "never", "top"))
	h.add("top-action-ask", with("", "careful", "top"))
	for _, id := range []string{"deleted", "stopped"} {
		h.kill(id)
	}
	h.check(h.store.BeginDelete("deleted", "o"))
	h.check(h.store.FinishDelete("deleted", "o"))
	r := h.reboot()
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{
		"top": "back", "asks": "listed", "off": "closed", "fails": "listed",
		"of-deleted": "listed", "of-stopped": "listed", "of-top": "left", "of-asks": "listed", "of-off": "listed", "of-fails": "listed",
		"nested": "left", "nested-asks": "listed", "top-own": "back", "of-top-own": "left", "top-own-ask": "listed", "of-top-own-ask": "listed",
		"top-action-off": "closed", "top-action-ask": "left",
	})
	if reason := listed(t, r)["of-fails"].Reason; reason != reasonNoParent {
		t.Errorf("reason %q", reason)
	}
	notice := h.prompts["top"][0]
	for id, named := range map[string]bool{"of-top": true, "nested": true, "top-own-ask": true, "top-action-off": true, "top-own": false, "of-top-own": false, "of-asks": false} {
		if strings.Contains(notice, `"name of `+id+`" (session `+id+`)`) != named {
			t.Errorf("%s named: want %v in\n%s", id, named, notice)
		}
	}
}

func TestHelpersThatResume(t *testing.T) {
	h := newHost(t)
	h.cfg.Helpers = HelpersResume
	h.noted()
	h.add("top", with(store.RecoveryContinue, "", ""))
	h.add("helper", with("", "", "top"))
	h.add("asks", with(store.RecoveryAsk, "", "top"))
	h.check(h.reboot().Run(ctx))
	h.want(map[string]store.RecoveryState{"top": "back", "helper": "back", "asks": "listed"})
	if notice := h.prompts["top"][0]; strings.Contains(notice, "name of helper") || !strings.Contains(notice, "name of asks") {
		t.Fatalf("told %q", notice)
	}
}

func TestSessionsThatStartedEachOther(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("a", nil)
	h.add("b", with("", "", "a"))
	h.add("c", with("", "", "b"))
	h.add("beside", with("", "", "b"))
	h.check(h.store.SetSessionOwner("a", "c"))
	h.check(h.reboot().Run(ctx))
	h.want(map[string]store.RecoveryState{"a": "back", "b": "left", "c": "left", "beside": "left"})
}

func TestThePromptToGoOnWith(t *testing.T) {
	for prompt, want := range map[string]string{
		"":                  noticeStart + " " + DefaultPrompt,
		"Run the tests.":    noticeStart + " Run the tests.",
		"!touch /tmp/never": noticeStart + " !touch /tmp/never",
		"/clear":            noticeStart + " /clear",
	} {
		h := newHost(t)
		h.cfg.Prompt = prompt
		r := h.daemon()
		got, err := r.notice(t.Context(), store.BootRecovery{SessionID: "top"})
		if err != nil || got != want {
			t.Errorf("%q: told %q, %v", prompt, got, err)
		}
	}
}

func TestTheNoticeStaysShort(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("top", with(store.RecoveryContinue, "", ""))
	for i := range maxNamed + 2 {
		h.add("h"+strings.Repeat("x", i), with("", "", "top"))
	}
	h.check(h.reboot().Run(ctx))
	if notice := h.prompts["top"][0]; !strings.Contains(notice, "and 2 more") || strings.Count(notice, "session h") != maxNamed {
		t.Fatalf("told %q", notice)
	}
}

func TestOnlyANewBootReopens(t *testing.T) {
	h := newHost(t)
	h.add("a", nil)
	h.up = map[string]string{}
	h.check(h.daemon().Run(ctx)) // the first start that knows of boots
	h.want(nil)
	h.add("b", nil)
	h.up = map[string]string{} // tmux died, but not the host
	r := h.daemon()
	h.check(r.Run(ctx))
	h.want(nil)
	if list := listed(t, r); !slices.Equal(ids(list), []string{"a", "b"}) || list["b"].AfterReboot || list["b"].Waiting || list["b"].Reason == "" {
		t.Fatalf("listed %+v", list)
	}
}

func TestASecondStartInTheSameBoot(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("a", with(store.RecoveryContinue, "", ""))
	h.add("later", nil)
	h.kill("later")
	h.check(h.reboot().Run(ctx))
	h.add("new", nil)
	for range 2 {
		h.check(h.daemon().Run(ctx))
	}
	h.want(map[string]store.RecoveryState{"a": "back"})
	if h.tries["a"] != 1 || len(h.prompts["a"]) != 1 {
		t.Fatalf("tried %v, told %v", h.tries, h.prompts)
	}
	h.kill("a")
	h.check(h.reboot().Run(ctx)) // also not after the next reboot
	if h.up["a"] != "" || h.up["new"] == "" {
		t.Fatalf("up %v", h.up)
	}
}

func TestReconcileBeforeTheListIsSaved(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("a", nil)
	h.add("helper", with("", "", "a"))
	h.add("stopped", nil)
	h.kill("stopped")
	h.add("crashed", nil)
	delete(h.up, "crashed")
	h.check(h.Reconcile(ctx))
	r := h.reboot()
	h.check(h.Reconcile(ctx))
	if row, err := h.store.GetSession("a"); err != nil || row.State != store.StateDead {
		t.Fatalf("%+v %v", row, err)
	}
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{"a": "back", "helper": "left"})
	if got := ids(listed(t, r)); !slices.Equal(got, []string{"crashed"}) {
		t.Fatalf("listed %v", got)
	}
}

func TestFailuresAreRetriedForALimitedTime(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("late", with(store.RecoveryContinue, "", ""))
	h.add("never", nil)
	h.fail["late"], h.fail["never"] = 2, 1<<30
	r := h.reboot()
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{"late": "back", "never": "listed"})
	if h.tries["late"] != 3 || h.tries["never"] != maxAttempts || len(h.prompts["late"]) != 1 {
		t.Fatalf("tries %v, told %v", h.tries, h.prompts)
	}
	if entry := listed(t, r)["never"]; entry.Reason != "not now" || entry.Waiting {
		t.Fatalf("%+v", entry)
	}
}

func TestAFewStartAtATime(t *testing.T) {
	h := newHost(t)
	h.noted()
	for i := range 3 * width {
		h.add("s"+strings.Repeat("x", i), nil)
	}
	h.slow = 20 * time.Millisecond
	h.check(h.reboot().Run(ctx))
	if h.most != width || len(h.up) != 3*width {
		t.Fatalf("%d at a time, %d up", h.most, len(h.up))
	}
}

func TestAStoppingDaemonLeavesTheRestToTheNext(t *testing.T) {
	h := newHost(t)
	h.noted()
	for i := range 2 * width {
		h.add("s"+strings.Repeat("x", i), with(store.RecoveryContinue, "", ""))
	}
	h.add("helper", with("", "", "s"))
	h.slow = 20 * time.Millisecond
	stopping, stop := context.WithCancel(ctx)
	h.reopen = func(string) { stop() }
	r := h.reboot()
	if err := r.Run(stopping); err == nil {
		t.Fatal("no word that it was cut off")
	}
	if n := len(h.up); n == 0 || n > width {
		t.Fatalf("%d were opened", n)
	}
	if n := len(listed(t, r)); n == 0 {
		t.Fatal("nothing is shown as waiting")
	}
	h.reopen = nil
	h.check(h.daemon().Run(ctx))
	for id, state := range h.states() {
		if id == "helper" {
			if state != store.RecoveryLeft {
				t.Errorf("the helper is %s", state)
			}
		} else if state != store.RecoveryBack || h.tries[id] != 1 || len(h.prompts[id]) != 1 {
			t.Errorf("%s is %s after %d tries, told %d times", id, state, h.tries[id], len(h.prompts[id]))
		}
	}
}

func TestTheUserWasFaster(t *testing.T) {
	h := newHost(t)
	h.noted()
	for _, id := range []string{"opened", "stopped", "ended", "off", "asks", "deleted"} {
		h.add(id, with(store.RecoveryContinue, "", ""))
	}
	r := h.reboot()
	h.check(r.Note(ctx))
	h.check(h.Reconcile(ctx))
	for _, id := range []string{"opened", "stopped", "ended"} {
		run, err := h.store.LatestRun(id)
		h.check(err)
		_, err = h.Reopen(ctx, id, run.ID, "by hand")
		h.check(err)
	}
	h.kill("stopped")
	delete(h.up, "ended")
	_, err := h.store.SetRecovery("off", store.RecoveryOff)
	h.check(err)
	_, err = h.store.SetRecovery("asks", store.RecoveryAsk)
	h.check(err)
	h.check(h.store.BeginDelete("deleted", "o"))
	h.check(h.store.FinishDelete("deleted", "o"))
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{"opened": "back", "stopped": "closed", "ended": "listed", "off": "closed", "asks": "listed"})
	if h.tries["opened"] != 1 || h.tries["stopped"] != 1 || h.tries["ended"] != 1 {
		t.Fatalf("tries %v", h.tries)
	}
	if got := ids(listed(t, r)); !slices.Equal(got, []string{"asks", "ended"}) {
		t.Fatalf("listed %v", got)
	}
}

func TestARebootInTheMiddleOfRecovery(t *testing.T) {
	h := newHost(t)
	h.noted()
	for _, id := range []string{"back", "waits"} {
		h.add(id, nil)
	}
	h.add("helper", with("", "", "waits"))
	h.fail["waits"] = 1
	stopping, stop := context.WithCancel(ctx)
	r := h.reboot()
	r.wait = func(_ context.Context, pause time.Duration) bool {
		if pause == firstPause {
			stop()
		}
		return pause != firstPause
	}
	_ = r.Run(stopping)
	if h.states()["waits"] != store.RecoveryWaiting {
		t.Fatalf("%v", h.states())
	}
	h.check(h.reboot().Run(ctx))
	h.want(map[string]store.RecoveryState{"back": "back", "waits": "back", "helper": "left"})
}

func TestAListedSessionStaysUntilItIsOpened(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("a", with(store.RecoveryAsk, "", ""))
	h.check(h.reboot().Run(ctx))
	r := h.reboot()
	h.check(r.Run(ctx))
	if got := ids(listed(t, r)); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("after another reboot: %v", got)
	}
	run, err := h.store.LatestRun("a")
	h.check(err)
	_, err = h.Reopen(ctx, "a", run.ID, "")
	h.check(err)
	if got := listed(t, r); len(got) != 0 {
		t.Fatalf("still listed: %v", got)
	}
	h.kill("a")
	if got := listed(t, r); len(got) != 0 {
		t.Fatalf("listed again: %v", got)
	}
}

func TestNewRefusesUnknownSettings(t *testing.T) {
	h := newHost(t)
	for _, cfg := range []Config{{}, {Store: h.store, Supervisor: h, Default: "x"}, {Store: h.store, Supervisor: h, Helpers: "x"}} {
		if _, err := New(cfg); err == nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
	r, err := New(Config{Store: h.store, Supervisor: h})
	if err != nil || r.cfg.Boot.ID == "" {
		t.Fatalf("%v", err)
	}
	r.running.Lock()
	if err := r.Run(ctx); err != ErrRunning {
		t.Fatalf("got %v", err)
	}
}

// Ledgers of earlier versions hold the kernel's id alone, and hidepid makes it so again.
func TestAChangeOfTheBootIDsFormatIsNoReboot(t *testing.T) {
	for _, one := range []struct{ name, stored, current, want string }{
		{"older ledger", "uuid", "uuid/22", "uuid/22"},
		{"hidepid", "uuid/22", "uuid", "uuid/22"},
	} {
		t.Run(one.name, func(t *testing.T) {
			h := newHost(t)
			h.add("a", nil)
			h.check(h.store.RecordBoot(ctx, one.stored, nil))
			r := h.daemon()
			r.cfg.Boot.ID = one.current
			h.check(r.Note(ctx))
			h.want(nil)
			if got, err := h.store.LastBoot(ctx); err != nil || got != one.want {
				t.Errorf("noted %q %v, want %q", got, err, one.want)
			}
		})
	}
}

// A shell opens anew by the same settings, and nothing is typed into it.
func TestShells(t *testing.T) {
	h := newHost(t)
	h.noted()
	for id, setting := range map[string]store.Recovery{"default": "", "continue": store.RecoveryContinue, "ask": store.RecoveryAsk, "off": store.RecoveryOff} {
		h.add(id, func(s *store.Session) {
			s.Harness, s.ConversationID, s.PermissionMode, s.Recovery = store.HarnessShell, "", "", setting
		})
	}
	h.check(h.reboot().Run(ctx))
	h.want(map[string]store.RecoveryState{"default": "back", "continue": "back", "ask": "listed", "off": "closed"})
	if got := h.prompts["continue"]; len(got) != 1 || got[0] != "" {
		t.Errorf("told %q", got)
	}
}

func TestASessionThatBreaksTheRecoveryKeepsNoOther(t *testing.T) {
	h := newHost(t)
	h.noted()
	h.add("bad", nil)
	h.add("good", nil)
	h.reopen = func(id string) {
		if id == "bad" {
			panic("the words of a file")
		}
	}
	r := h.reboot()
	h.check(r.Run(ctx))
	h.want(map[string]store.RecoveryState{"bad": "listed", "good": "back"})
	if reason := listed(t, r)["bad"].Reason; reason != "reopening a session crashed (string)" {
		t.Errorf("the user is told %q", reason)
	}
}
