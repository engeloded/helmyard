package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s := New(t.TempDir())
	s.offered = "2.0"
	s.releases = map[string]release{
		"1.0": {version: "1.0", executable: "chrome", revision: "@one"},
		"2.0": {version: "2.0", executable: "chrome", revision: "@two"},
	}
	s.prepare = func(_ context.Context, r release, _, destination string) error {
		return os.WriteFile(filepath.Join(destination, r.executable), []byte("fixture"), 0700)
	}
	return s
}

func stageFrontend(_ context.Context, pair Pair) error {
	return os.WriteFile(filepath.Join(pair.Dir, "devtools.tar.gz"), []byte("fixture"), 0600)
}

func TestStoreInstallAndUpdate(t *testing.T) {
	s := testStore(t)
	if got := s.Status(); !got.Supported || got.Installed || got.Usable || got.Offered != "2.0" {
		t.Fatalf("initial status = %+v", got)
	}
	ctx := context.Background()
	if err := s.Install(ctx, "1.0", func(_ context.Context, candidate Pair) error {
		if candidate.Version != "1.0" || candidate.Revision != "@one" {
			t.Fatalf("candidate = %+v", candidate)
		}
		if _, err := os.Stat(candidate.Executable); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Active(); err == nil {
			t.Fatal("candidate visible before probe passed")
		}
		return stageFrontend(ctx, candidate)
	}); err != nil {
		t.Fatal(err)
	}

	previous, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("probe failed")
	if err := s.Install(ctx, "", func(context.Context, Pair) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("failed update = %v", err)
	}
	if got, err := s.Active(); err != nil || got != previous {
		t.Fatalf("active after failed update = %+v, %v", got, err)
	}

	var candidate Pair
	if err := s.Install(ctx, "", func(_ context.Context, pair Pair) error {
		candidate = pair
		return stageFrontend(ctx, pair)
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Active(); err != nil || got != candidate || got.Version != "2.0" {
		t.Fatalf("active after successful update = %+v, %v", got, err)
	}
	if got := s.Status(); !got.Installed || !got.Usable || got.Version != "2.0" {
		t.Fatalf("updated status = %+v", got)
	}
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); got.Installed || got.Usable {
		t.Fatalf("removed status = %+v", got)
	}
	if _, err := os.Stat(candidate.Executable); !os.IsNotExist(err) {
		t.Fatalf("removed executable = %v", err)
	}
}

func TestStoreRejectsInvalidRequestsAndBrokenInstall(t *testing.T) {
	s := testStore(t)
	probe := stageFrontend
	ctx := context.Background()
	for _, version := range []string{"../2.0", "99.0"} {
		if err := s.Install(ctx, version, probe); err == nil {
			t.Fatalf("accepted an unknown version %q", version)
		}
	}
	if _, err := os.Stat(s.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an unapproved version touched the runtime directory: %v", err)
	}
	if err := s.Install(ctx, "", nil); err == nil {
		t.Fatal("installed without a probe")
	}
	ctxCanceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Install(ctxCanceled, "", probe); !errors.Is(err, context.Canceled) {
		t.Fatalf("install with cancelled context = %v", err)
	}
	if err := s.Install(ctx, "", probe); err != nil {
		t.Fatal(err)
	}
	active, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(active.Executable); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Installed || got.Usable || got.Reason == "" {
		t.Fatalf("broken install status = %+v", got)
	}
	if err := s.Install(ctx, "", probe); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Usable {
		t.Fatalf("repaired install status = %+v", got)
	}
}

func TestStoreRequiresFrontendBeforeActivation(t *testing.T) {
	s := testStore(t)
	if err := s.Install(t.Context(), "", func(context.Context, Pair) error { return nil }); err == nil {
		t.Fatal("activated Chromium without matching DevTools")
	}
	if got := s.Status(); got.Installed {
		t.Fatalf("failed install status = %+v", got)
	}
	if err := s.Install(t.Context(), "", stageFrontend); err != nil {
		t.Fatal(err)
	}
	pair, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(pair.Dir, "devtools.tar.gz")); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Installed || got.Usable || got.Reason == "" {
		t.Fatalf("status without frontend = %+v", got)
	}
}

func TestStoreSerializesMutation(t *testing.T) {
	s := testStore(t)
	lock, err := s.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := s.Install(ctx, "", stageFrontend); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("overlapping install = %v", err)
	}
}

func TestStoreRejectsInvalidActiveSelection(t *testing.T) {
	s := testStore(t)
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	selection := filepath.Join(s.dir, "active")
	if err := os.WriteFile(selection, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Installed || got.Usable {
		t.Fatalf("status with a regular active file = %+v", got)
	}
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../release-2.0-other", selection); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Installed || got.Usable || got.Version != "" {
		t.Fatalf("status with an out-of-tree active target = %+v", got)
	}
	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("release-0.1-unavailable", selection); err != nil {
		t.Fatal(err)
	}
	if got := s.Status(); !got.Installed || got.Usable || got.Version != "0.1" {
		t.Fatalf("status with an unknown version = %+v", got)
	}
}

func TestStoreCancellationAfterProbePreservesActive(t *testing.T) {
	s := testStore(t)
	if err := s.Install(t.Context(), "1.0", stageFrontend); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := s.Install(ctx, "", func(ctx context.Context, pair Pair) error {
		cancel()
		return stageFrontend(ctx, pair)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("install after cancellation = %v", err)
	}
	if got := s.Status(); !got.Usable || got.Version != "1.0" {
		t.Fatalf("status after cancellation = %+v", got)
	}
}

func TestStoreRejectsUnavailableOrIncompleteCandidate(t *testing.T) {
	s := testStore(t)
	failure := errors.New("bad archive")
	s.prepare = func(context.Context, release, string, string) error { return failure }
	if err := s.Install(t.Context(), "", stageFrontend); !errors.Is(err, failure) {
		t.Fatalf("install with a bad archive = %v", err)
	}
	s.prepare = func(context.Context, release, string, string) error { return nil }
	if err := s.Install(t.Context(), "", func(context.Context, Pair) error {
		t.Fatal("called the browser probe for a missing executable")
		return nil
	}); err == nil {
		t.Fatal("installed an incomplete candidate")
	}
}

func TestStoreUnsupportedHost(t *testing.T) {
	s := &Store{dir: t.TempDir()}
	if got := s.Status(); got.Supported || got.Installed || got.Usable || got.Offered != "" || got.Reason == "" {
		t.Fatalf("unsupported host status = %+v", got)
	}
	if err := s.Install(t.Context(), "", stageFrontend); err == nil {
		t.Fatal("installed Chromium on an unsupported host")
	}
}
