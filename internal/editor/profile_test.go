package editor

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProfileCopyPreservesLocalLinksAndModesAndSkipsSockets(t *testing.T) {
	root, err := os.MkdirTemp("", "hyp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	source, target := root, t.TempDir()
	folder := filepath.Join(source, "data")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(folder, 0o750))
	must(os.Chmod(folder, 0o750))
	settings := filepath.Join(folder, "settings.json")
	must(os.WriteFile(settings, []byte("authored settings"), 0o640))
	must(os.Chmod(settings, 0o640))
	must(os.Symlink("data/settings.json", filepath.Join(source, "settings-link")))
	socket, err := net.Listen("unix", filepath.Join(folder, "runtime.sock"))
	must(err)
	defer socket.Close()
	must(copyProfile(t.Context(), source, target))
	raw, err := os.ReadFile(filepath.Join(target, "settings-link"))
	must(err)
	if string(raw) != "authored settings" {
		t.Errorf("copied settings: %q", raw)
	}
	for name, mode := range map[string]os.FileMode{"data": 0o750, "data/settings.json": 0o640} {
		info, err := os.Stat(filepath.Join(target, name))
		must(err)
		if info.Mode().Perm() != mode {
			t.Errorf("%s mode: %v", name, info.Mode())
		}
	}
	if _, err := os.Lstat(filepath.Join(target, "data", "runtime.sock")); !os.IsNotExist(err) {
		t.Errorf("copied an active runtime socket: %v", err)
	}
}

func TestProfileCopyRefusesLinksOutsideTheSnapshotAndHonorsCancellation(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	outside := filepath.Join(t.TempDir(), "shared-settings")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(source, "outside")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := copyProfile(t.Context(), source, target); err == nil {
		t.Fatal("copied a link to data outside the snapshot")
	}
	if _, err := os.Lstat(filepath.Join(target, "outside")); !os.IsNotExist(err) {
		t.Fatalf("the external link reached the trial: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := copyProfile(ctx, source, target); !errors.Is(err, context.Canceled) {
		t.Fatalf("copy continued after cancellation: %v", err)
	}
}

func TestUpdateAttemptIsPrivateAndSurvivesAReadBack(t *testing.T) {
	data := t.TempDir()
	if last, err := ReadUpdateAttempt(data); last != nil || err != nil {
		t.Fatalf("an attempt was invented: %+v %v", last, err)
	}
	if err := os.Mkdir(Dir(data), 0o700); err != nil {
		t.Fatal(err)
	}
	offer := Offer{Version: "1.2.4", from: "1.2.3", commit: strings.Repeat("a", 40)}
	attempt := offer.Attempt()
	attempt.Started = time.Now().UTC()
	attempt.Finished = true
	attempt.Error = "candidate failed readiness"
	if err := attempt.Save(data); err != nil {
		t.Fatal(err)
	}
	last, err := ReadUpdateAttempt(data)
	if err != nil || last == nil || *last != attempt {
		t.Fatalf("attempt read back: %+v %v", last, err)
	}
	name := filepath.Join(Dir(data), attemptName)
	info, err := os.Stat(name)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("attempt is not private: %v %v", info, err)
	}
	if err := os.WriteFile(name, []byte("truncated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if last, err := ReadUpdateAttempt(data); last != nil || err == nil {
		t.Fatalf("invalid attempt was accepted: %+v %v", last, err)
	}
}

func TestDisabledLaunchdUpdateLeavesTheWorkingEditorAlone(t *testing.T) {
	r := newMac(t)
	r.check(r.install(true))
	run := r.e.Run
	r.e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "launchctl" && len(args) > 0 && args[0] == "print-disabled" {
			return "disabled services = {\n\t\"local.sessionbay.editor\" => disabled\n}", nil
		}
		return run(ctx, name, args...)
	}
	next := *r.e
	next.Pin.Version = "1.2.4"
	if err := next.Install(t.Context(), true); err == nil || !strings.Contains(err.Error(), "disabled in launchd") {
		t.Fatalf("updated a disabled launchd job: %v", err)
	}
	if state := r.state(); state.Version != r.e.Pin.Version || !state.Running() || r.downloads != 1 || Switching(next.DataDir) {
		t.Fatalf("the original Editor was disturbed: %+v", state)
	}
}

func TestRollbackDoesNotLoseTheBackupWhenTheLiveProfileWasRecreated(t *testing.T) {
	r := newRig(t)
	live := serverData(Dir(r.e.DataDir))
	settings := filepath.Join(live, "settings.json")
	r.check(os.MkdirAll(live, 0o700))
	r.check(os.WriteFile(settings, []byte("original"), 0o600))
	r.check(r.e.stageProfile(t.Context()))
	r.check(os.WriteFile(settings, []byte("candidate"), 0o600))
	discard := filepath.Join(Dir(r.e.DataDir), profileDiscard)
	r.check(discardProfile(live, discard))
	// Power loss here can start the previous service and recreate a profile
	// before the daemon gets to finish the second rename.
	r.check(os.MkdirAll(live, 0o700))
	r.check(os.WriteFile(settings, []byte("recreated"), 0o600))
	r.check(r.e.restoreProfile())
	r.check(r.e.restoreProfile())
	raw, err := os.ReadFile(settings)
	r.check(err)
	if string(raw) != "original" {
		t.Fatalf("the backup was lost during recovery: %q", raw)
	}
}
