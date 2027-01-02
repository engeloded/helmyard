package trackertest

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// CheckWorld is a tracker.Checker with a source behind it.
type CheckWorld struct {
	Checker tracker.Checker
	// Draft are good settings, without Secret, which RunCheck gives.
	Draft tracker.Draft
	// Secret is the login that the draft refers to.
	Secret string
	// Sent are the hosts that got the login, one for each request with it.
	Sent func() []string
	// Writes counts what was written.
	Writes func() int
	// Refuse has the login refused from now on, nil where there is none.
	Refuse func()
}

// rights are the keys that Rights.Can has.
var rights = []string{"read", "create", "edit", "move", "comment", "assign", "link"}

// RunCheck holds a Checker to the contract.
func RunCheck(t *testing.T, world func(t *testing.T) CheckWorld) {
	t.Helper()
	for name, run := range map[string]func(t *testing.T, w CheckWorld){"check": checks, "refused login": refusedLogin} {
		t.Run(name, func(t *testing.T) {
			w := world(t)
			secret := w.Secret
			w.Draft.Secret = func(context.Context) (string, error) { return secret, nil }
			if logged := caught(func() { run(t, w) }); secret != "" && strings.Contains(logged, secret) {
				t.Error("the log has the login")
			}
			if w.Writes() != 0 {
				t.Error("a check wrote")
			}
		})
	}
}

// answered is the answer of a check, which never holds the login.
func answered(t *testing.T, w CheckWorld, d tracker.Draft) tracker.Checked {
	t.Helper()
	out, err := w.Checker.Check(context.Background(), d)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	raw, err := json.Marshal(out)
	if err != nil || w.Secret != "" && strings.Contains(string(raw), w.Secret) {
		t.Errorf("the answer has the login: %v", err)
	}
	return out
}

func checks(t *testing.T, w CheckWorld) {
	unread := w.Draft
	unread.Secret = func(context.Context) (string, error) {
		t.Error("the login was read to tell where it goes")
		return "", nil
	}
	to, err := w.Checker.Destination(unread)
	if err != nil || len(w.Sent()) != 0 {
		t.Fatalf("Destination = %q, %v, and %d requests", to, err, len(w.Sent()))
	}
	out := answered(t, w, w.Draft)
	if !out.OK || out.Kept {
		t.Fatalf("good settings: %+v", out)
	}
	sent := w.Sent()
	if (to == "") != (len(sent) == 0) || slices.ContainsFunc(sent, func(host string) bool { return host != to }) {
		t.Errorf("the login goes to %q, and was said to go to %q", sent, to)
	}
	for _, r := range out.Rights {
		for key := range r.Can {
			if !slices.Contains(rights, key) {
				t.Errorf("there is no right %q", key)
			}
		}
	}
}

func refusedLogin(t *testing.T, w CheckWorld) {
	if w.Refuse == nil {
		return
	}
	w.Refuse()
	if out := answered(t, w, w.Draft); out.OK || out.Reason != tracker.Login || out.Message == "" {
		t.Fatalf("a refused login: %+v", out)
	}
	sent := len(w.Sent())
	if out := answered(t, w, w.Draft); out.OK || !out.Kept || len(w.Sent()) != sent {
		t.Errorf("a refused login was sent again: %+v", out)
	}
	again := w.Draft
	again.Again = true
	if answered(t, w, again); len(w.Sent()) == sent {
		t.Error("it is not sent although the user says so")
	}
}
