package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestTheHooksThatAnotherSessionBayIsToldOf(t *testing.T) {
	r := newRig(t)
	r.server.cfg.HookSetup = nil
	if got, _ := r.connectPeer(); got.Hello.MissingHooks != nil {
		t.Errorf("not known: %#v", got.Hello.MissingHooks)
	}
	if _, raw := r.call("GET", "/api/healthz", ""); strings.Contains(raw, "missing_hooks") {
		t.Error(raw)
	}
	fake := &fakeHooks{}
	r.server.cfg.HookSetup = fake
	if got, _ := r.connectPeer(); got.Hello.MissingHooks == nil || len(got.Hello.MissingHooks) > 0 {
		t.Errorf("none is missing: %#v", got.Hello.MissingHooks)
	}
	fake.missing = []store.Harness{"claude", "codex"}
	got, _ := r.connectPeer()
	if !slices.Equal(got.Hello.MissingHooks, []string{"claude", "codex"}) {
		t.Errorf("%#v", got.Hello.MissingHooks)
	}
	if _, raw := r.call("GET", "/api/healthz", "", asPeer(got.Secret)); !strings.Contains(raw, `"missing_hooks":["claude","codex"]`) {
		t.Error(raw)
	}
}
