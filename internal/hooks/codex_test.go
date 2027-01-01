package hooks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// codexHome is a folder with another tool's hook in front of the app's, and a configuration.
func codexHome(t *testing.T) (File, string) {
	t.Helper()
	dir := t.TempDir()
	f := File{Harness: store.HarnessCodex, Path: filepath.Join(dir, "hooks.json")}
	put(t, f.Path, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"other"}]}]}}`)
	if _, err := Install(f, "/opt/sessionbay", false); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config.toml")
	put(t, config, "# mine\nmodel   =  \"m\"   # odd\n")
	return f, config
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fakeCodex(t *testing.T) Codex {
	t.Helper()
	program, err := filepath.Abs("testdata/fake-codex.py")
	if err != nil {
		t.Fatal(err)
	}
	return Codex{Program: program, Env: []string{"PATH=/usr/bin:/bin", "CODEX_HOME=/nowhere"}}
}

func approveOnlyOurs(t *testing.T, codex Codex) {
	ctx := context.Background()
	f, config := codexHome(t)
	before, hooksBefore := readFile(t, config), readFile(t, f.Path)
	if got, err := codex.Approval(ctx, f, "/opt/sessionbay"); err != nil || got != Unapproved {
		t.Fatal(got, err)
	}
	if readFile(t, config) != before {
		t.Fatal("a look changed the configuration")
	}
	// A hook of another program is not the app's own, though it has the tag.
	if _, err := codex.Approve(ctx, f, "/opt/other"); err == nil || readFile(t, config) != before {
		t.Fatal("approved for another program:", err)
	}
	backup, err := codex.Approve(ctx, f, "/opt/sessionbay")
	if err != nil || readFile(t, backup) != before {
		t.Fatal(backup, err)
	}
	after := readFile(t, config)
	if !strings.HasPrefix(after, before) || strings.Count(after, "trusted_hash") != 2 || strings.Contains(after, "stop:0:0") {
		t.Fatal(after)
	}
	if readFile(t, f.Path) != hooksBefore {
		t.Fatal("the hooks changed")
	}
	if got, err := codex.Approval(ctx, f, "/opt/sessionbay"); err != nil || got != Approved {
		t.Fatal(got, err)
	}
	if backup, err := codex.Approve(ctx, f, "/opt/sessionbay"); err != nil || backup != "" || readFile(t, config) != after {
		t.Fatal("a second approval wrote", backup, err)
	}
	// The user turned one off: that stays theirs, also when a new program is approved.
	put(t, config, strings.Replace(after, "trusted_hash", "enabled = false\ntrusted_hash", 1))
	if got, err := codex.Approval(ctx, f, "/opt/sessionbay"); err != nil || got != Off {
		t.Fatal(got, err)
	}
	if _, err := Install(f, "/new/sessionbay", false); err != nil {
		t.Fatal(err)
	}
	if got, err := codex.Approval(ctx, f, "/new/sessionbay"); err != nil || got != Unapproved {
		t.Fatal(got, err)
	}
	if _, err := codex.Approve(ctx, f, "/new/sessionbay"); err != nil || !strings.Contains(readFile(t, config), "enabled = false") {
		t.Fatal(err, readFile(t, config))
	}
	// Without a configuration it makes one.
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if backup, err := codex.Approve(ctx, f, "/new/sessionbay"); err != nil || backup != "" {
		t.Fatal(backup, err)
	}
	if got, err := codex.Approval(ctx, f, "/new/sessionbay"); err != nil || got != Approved {
		t.Fatal(got, err)
	}
}

func TestApproveOnlyOurs(t *testing.T) { approveOnlyOurs(t, fakeCodex(t)) }

// SESSIONBAY_REAL_CODEX is the path of an installed Codex. It runs in a temporary home, needs no
// login and calls no model.
func TestApproveOnlyOursWithTheRealCodex(t *testing.T) {
	program := os.Getenv("SESSIONBAY_REAL_CODEX")
	if program == "" {
		t.Skip("SESSIONBAY_REAL_CODEX is not set")
	}
	codex := Codex{Program: program, Env: []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}}
	approveOnlyOurs(t, codex)
	// A configuration that is a link stays one.
	f, config := codexHome(t)
	real := filepath.Join(t.TempDir(), "real.toml")
	if err := errors.Join(os.Rename(config, real), os.Symlink(real, config)); err != nil {
		t.Fatal(err)
	}
	if _, err := codex.Approve(context.Background(), f, "/opt/sessionbay"); err != nil || !strings.Contains(readFile(t, real), "trusted_hash") {
		t.Fatal(err)
	}
}

func TestAnUnsureApprovalIsAnError(t *testing.T) {
	for mode, says := range map[string]string{
		"old": "refused hooks/list", "off": "turned off", "stubborn": "still asks", "busy": "modified since",
	} {
		f, _ := codexHome(t)
		put(t, filepath.Join(filepath.Dir(f.Path), "fake-mode"), mode)
		if _, err := fakeCodex(t).Approve(context.Background(), f, "/opt/sessionbay"); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", mode, err)
		}
	}
	f, _ := codexHome(t)
	for _, program := range []string{"/bin/true", "/nowhere/codex"} {
		if _, err := (Codex{Program: program}).Approval(context.Background(), f, "/opt/sessionbay"); err == nil {
			t.Errorf("%s: accepted", program)
		}
	}
}

func TestSetup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	here := map[store.Harness]bool{store.HarnessClaude: true, store.HarnessCodex: true}
	var noCodex error
	s := &Setup{
		Files:   []File{{store.HarnessClaude, filepath.Join(dir, "settings.json")}, {store.HarnessCodex, filepath.Join(dir, "hooks.json")}},
		Program: "/opt/sessionbay", Found: func(h store.Harness) bool { return here[h] },
		Codex: func() (Codex, error) { return fakeCodex(t), noCodex },
	}
	states := func() (out []State, plan []string) {
		for _, one := range s.Status(ctx) {
			out, plan = append(out, one.State), append(plan, one.Plan...)
		}
		return out, plan
	}
	want := func(want ...State) []string {
		t.Helper()
		got, plan := states()
		if !slices.Equal(got, want) {
			t.Fatal(got, want)
		}
		return plan
	}
	plan := want(StateMissing, StateMissing)
	if len(plan) != 5 {
		t.Fatal(plan)
	}
	if err := s.Install(ctx, plan[1:]); !errors.Is(err, ErrPlan) {
		t.Fatal(err)
	}
	if err := s.Approve(ctx, approvals(s.Program)); !errors.Is(err, ErrPlan) {
		t.Fatal(err)
	}
	want(StateMissing, StateMissing)
	if err := s.Install(ctx, plan); err != nil {
		t.Fatal(err)
	}
	plan = want(StateOK, StateUnapproved)
	if len(plan) != 2 || !strings.Contains(plan[0], "'/opt/sessionbay' hook codex") {
		t.Fatal(plan)
	}
	if err := s.Approve(ctx, nil); !errors.Is(err, ErrPlan) {
		t.Fatal(err)
	}
	if err := s.Approve(ctx, plan); err != nil {
		t.Fatal(err)
	}
	want(StateOK, StateOK)
	noCodex = errors.New("no codex")
	want(StateOK, StateUnknown)
	here[store.HarnessCodex] = false
	want(StateOK)
	put(t, s.Files[0].Path, "{")
	want(StateBroken)
}
