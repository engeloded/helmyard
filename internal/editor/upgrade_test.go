package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/update"
)

const nextVersion = "1.2.4"

type publisher struct {
	downloads       atomic.Int32
	wrongDigest     atomic.Bool
	changedCommit   atomic.Bool
	failCheck       atomic.Bool
	pauseDownload   atomic.Bool
	downloadStarted chan struct{}
}

func updateRig(t *testing.T) (*rig, *publisher, *Releases) {
	t.Helper()
	r := newRig(t)
	r.check(r.install(true))
	p := &publisher{downloadStarted: make(chan struct{}, 1)}
	sum := sha256.Sum256(r.archive)
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		const platformPath = "/cli-linux-x64/stable"
		switch q.URL.Path {
		case "/api/latest" + platformPath, "/api/versions/" + nextVersion + platformPath:
			if p.failCheck.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			commit, digest := strings.Repeat("a", 40), hex.EncodeToString(sum[:])
			if p.changedCommit.Load() {
				commit = strings.Repeat("b", 40)
			}
			if p.wrongDigest.Load() {
				digest = strings.Repeat("0", 64)
			}
			if strings.HasPrefix(q.URL.Path, "/api/latest") {
				digest = ""
			}
			_ = json.NewEncoder(w).Encode(releaseMetadata{Version: nextVersion, Commit: commit, Digest: digest})
		case "/commit:" + strings.Repeat("a", 40) + platformPath:
			p.downloads.Add(1)
			if p.pauseDownload.Load() {
				p.downloadStarted <- struct{}{}
				<-q.Context().Done()
				// A plain return would answer 200 with nothing, which a client that is still
				// reading takes for the download.
				panic(http.ErrAbortHandler)
			}
			_, _ = w.Write(r.archive)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(web.Close)
	r.e.Downloads, r.e.Client = web.URL, web.Client()
	releases := NewReleases(r.e, true)
	releases.Check(t.Context())
	return r, p, releases
}

func discovered(t *testing.T, r *rig, releases *Releases) Offer {
	t.Helper()
	status := releases.Status(r.e.Pin.Version)
	if status.Offer == nil || status.Offer.Version != nextVersion || status.CheckedAt == nil {
		t.Fatalf("release check: %+v", status)
	}
	offer, err := releases.Confirm(r.e.Pin.Version, nextVersion, status.Offer.ID)
	r.check(err)
	return offer
}

func TestReleaseDiscoveryBindsVersionCommitPlatformAndDigest(t *testing.T) {
	r, p, releases := updateRig(t)
	offer := discovered(t, r, releases)
	if p.downloads.Load() != 0 || r.called("restart") != 1 {
		t.Fatal("discovery changed the installation")
	}
	p.failCheck.Store(true)
	releases.Check(t.Context())
	status := releases.Status(r.e.Pin.Version)
	if status.Error == "" || status.Offer == nil || time.Until(releases.due) > update.RetryAfter {
		t.Fatalf("retry status: %+v, due %v", status, releases.due)
	}
	p.failCheck.Store(false)
	p.changedCommit.Store(true)
	if err := r.e.Upgrade(t.Context(), offer); !errors.Is(err, ErrOfferChanged) {
		t.Fatalf("publisher changed the confirmed commit: %v", err)
	}
	releases.Check(t.Context())
	if _, err := releases.Confirm(r.e.Pin.Version, nextVersion, offer.ID); !errors.Is(err, ErrOfferChanged) {
		t.Fatalf("old approval was admitted: %v", err)
	}
	p.changedCommit.Store(false)
	p.wrongDigest.Store(true)
	releases.Check(t.Context())
	if err := r.e.Upgrade(t.Context(), discovered(t, r, releases)); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("wrong archive checksum: %v", err)
	}
	if got := r.state(); got.Version != r.e.Pin.Version || !got.Running() || r.called("restart") != 1 || Switching(r.e.DataDir) {
		t.Fatalf("the installed Editor changed: %+v", got)
	}
}

func TestEditorUpdateReadinessAndRollback(t *testing.T) {
	for _, scenario := range []string{"ready", "unready", "unready with user settings", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			r, _, releases := updateRig(t)
			offer := discovered(t, r, releases)
			previous := r.state()
			settings := SettingsFile(r.e.DataDir)
			r.check(os.MkdirAll(filepath.Dir(settings), 0o700))
			r.check(os.WriteFile(settings, []byte("user settings"), 0o600))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			original := r.e.Run
			r.e.Run = func(ctx context.Context, program string, args ...string) (string, error) {
				if len(args) == 3 && args[1] == "restart" {
					unit, _, err := r.e.readUnit()
					r.check(err)
					if state := r.state(); state.Version != previous.Version {
						t.Fatalf("committed before readiness: %+v", state)
					}
					if strings.Contains(string(unit), "update-trial") {
						switch scenario {
						case "unready":
							r.answers = []int{http.StatusServiceUnavailable}
						case "canceled":
							cancel()
						}
					} else if scenario == "unready with user settings" && strings.Contains(string(unit), "/cli/"+nextVersion+"/code") {
						r.check(os.WriteFile(settings, []byte("candidate changed the settings"), 0o600))
						r.check(os.WriteFile(filepath.Join(filepath.Dir(settings), "new-extension"), nil, 0o600))
						r.answers = []int{http.StatusServiceUnavailable}
					} else {
						r.answers = []int{http.StatusOK}
					}
				}
				return original(ctx, program, args...)
			}
			err := r.e.Upgrade(ctx, offer)
			want := nextVersion
			if scenario != "ready" {
				want = previous.Version
				if err == nil || !strings.Contains(err.Error(), "Restored VS Code "+want) {
					t.Fatalf("rollback: %v", err)
				}
			} else {
				r.check(err)
			}
			raw, readErr := os.ReadFile(settings)
			r.check(readErr)
			if _, err := os.Stat(filepath.Join(filepath.Dir(settings), "new-extension")); !os.IsNotExist(err) {
				t.Fatalf("failed candidate's profile was retained: %v", err)
			}
			record, readErr := readRecord(Dir(r.e.DataDir))
			r.check(readErr)
			if record.Version != want || record.License.Version != want || !r.state().Running() || Switching(r.e.DataDir) || string(raw) != "user settings" {
				t.Fatalf("after %s: %+v, settings %q", scenario, record, raw)
			}
		})
	}
}

func TestEditorAndAppOperationsShareTheLock(t *testing.T) {
	r, publisher, releases := updateRig(t)
	app, err := update.Begin(r.e.DataDir, "1.0.0", "1.1.0")
	r.check(err)
	defer func() { r.check(app.End(update.Done, nil)) }()
	offer := discovered(t, r, releases)
	if err := r.e.Upgrade(t.Context(), offer); !errors.Is(err, update.ErrBusy) {
		t.Fatalf("concurrent update: %v", err)
	}
	if err := r.e.Uninstall(t.Context(), false); !errors.Is(err, update.ErrBusy) {
		t.Fatalf("concurrent removal: %v", err)
	}
	if publisher.downloads.Load() != 0 || !r.state().Running() {
		t.Fatal("the Editor changed during an app update")
	}
}

func TestCancelEditorDownloadLeavesTheWorkingServiceAndReleasesTheLock(t *testing.T) {
	r, p, releases := updateRig(t)
	offer := discovered(t, r, releases)
	p.pauseDownload.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.e.Upgrade(ctx, offer) }()
	select {
	case <-p.downloadStarted:
	case err := <-done:
		t.Fatalf("update ended before downloading: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the update did not request the approved artifact")
	}
	if app, err := update.Begin(r.e.DataDir, "1.0.0", "1.1.0"); !errors.Is(err, update.ErrBusy) {
		if app != nil {
			r.check(app.End(update.Failed, nil))
		}
		t.Fatalf("app update was admitted during an Editor download: %v", err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("the download did not cancel: %v", err)
	}
	if state := r.state(); state.Version != r.e.Pin.Version || !state.Running() || Switching(r.e.DataDir) || r.called("restart") != 1 {
		t.Fatalf("canceling changed the Editor: %+v, service calls %v", state, r.calls)
	}
	app, err := update.Begin(r.e.DataDir, "1.0.0", "1.1.0")
	r.check(err)
	r.check(app.End(update.Done, nil))
}

func TestInterruptedEditorUpdateRecoversFromTheSavedUnit(t *testing.T) {
	r, _, _ := updateRig(t)
	old, err := readRecord(Dir(r.e.DataDir))
	r.check(err)
	unit, _, err := r.e.readUnit()
	r.check(err)
	r.check(r.e.savePending(pendingUpdate{Previous: old, PreviousUnit: unit, Target: nextVersion, WasActive: true}))
	next, err := unitWith(unitStart, r.program(), Dir(r.e.DataDir), filepath.Join(Dir(r.e.DataDir), trialName), Pin{Version: nextVersion, Commit: strings.Repeat("a", 40)})
	r.check(err)
	r.check(writeFile(r.e.unitPath(), next, 0o644))
	recovered, err := r.e.Recover(t.Context())
	r.check(err)
	restored, _, err := r.e.readUnit()
	r.check(err)
	if !recovered || Switching(r.e.DataDir) || string(restored) != string(unit) || !r.state().Running() {
		t.Fatal("interrupted replacement was not recovered")
	}
}

func TestBundledReplacementRestoresTheWorkingEditor(t *testing.T) {
	r, _, releases := updateRig(t)
	offer := discovered(t, r, releases)
	old := r.state()
	next := *r.e
	next.Pin = Pin{Version: offer.Version, Commit: offer.commit, SHA256: map[string]string{offer.platform: offer.digest}}
	run := next.Run
	next.Run = func(ctx context.Context, cmd string, args ...string) (string, error) {
		if len(args) == 3 && args[1] == "restart" {
			unit, _, err := r.e.readUnit()
			r.check(err)
			if strings.Contains(string(unit), offer.commit) {
				r.answers = []int{http.StatusServiceUnavailable}
			} else {
				r.answers = []int{http.StatusOK}
			}
		}
		return run(ctx, cmd, args...)
	}
	if err := next.Install(t.Context(), true); err == nil || !strings.Contains(err.Error(), "Restored VS Code "+old.Version) {
		t.Fatalf("bundled replacement: %v", err)
	}
	if state := r.state(); state.Version != old.Version || !state.Running() || Switching(next.DataDir) {
		t.Fatalf("bundled replacement displaced the working Editor: %+v", state)
	}
}

func TestCommittedUpdateWithPendingCleanupCanServe(t *testing.T) {
	r, _, _ := updateRig(t)
	old, err := readRecord(Dir(r.e.DataDir))
	r.check(err)
	next := old
	next.Version = nextVersion
	next.Commit = strings.Repeat("a", 40)
	r.check(r.e.savePending(pendingUpdate{Previous: old, Target: next.Version, Commit: next.Commit}))
	if !Switching(r.e.DataDir) {
		t.Fatal("uncommitted replacement reached the proxy")
	}
	r.check(next.save(Dir(r.e.DataDir)))
	if Switching(r.e.DataDir) {
		t.Fatal("a completed replacement was blocked by pending housekeeping")
	}
	recovered, err := r.e.Recover(t.Context())
	r.check(err)
	if recovered || Switching(r.e.DataDir) || r.state().Version != nextVersion {
		t.Fatal("housekeeping rolled back a committed update")
	}
}

func TestRecoveryRestoresTheDefinitionBeforeRevealingTheOriginalProfile(t *testing.T) {
	r, _, releases := updateRig(t)
	offer := discovered(t, r, releases)
	old, err := readRecord(Dir(r.e.DataDir))
	r.check(err)
	unit, _, err := r.e.readUnit()
	r.check(err)
	settings := SettingsFile(r.e.DataDir)
	r.check(os.MkdirAll(filepath.Dir(settings), 0o700))
	r.check(os.WriteFile(settings, []byte("original"), 0o600))
	r.check(r.e.savePending(pendingUpdate{Previous: old, PreviousUnit: unit, Target: offer.Version, Commit: offer.commit, WasActive: true}))
	r.check(r.e.stageProfile(t.Context()))
	r.check(os.WriteFile(settings, []byte("candidate wrote this"), 0o600))
	candidate, err := unitWith(unitStart, r.program(), Dir(r.e.DataDir), serverData(Dir(r.e.DataDir)), Pin{Version: offer.Version, Commit: offer.commit})
	r.check(err)
	r.check(writeFile(r.e.unitPath(), candidate, 0o644))
	checked := false
	run := r.e.Run
	r.e.Run = func(ctx context.Context, cmd string, args ...string) (string, error) {
		if len(args) >= 2 && args[1] == "daemon-reload" && !checked {
			checked = true
			definition, err := os.ReadFile(r.e.unitPath())
			r.check(err)
			raw, err := os.ReadFile(settings)
			r.check(err)
			if string(definition) != string(unit) || string(raw) != "candidate wrote this" {
				t.Fatal("rollback exposed the previous profile before restoring its service definition")
			}
		}
		return run(ctx, cmd, args...)
	}
	restored, err := r.e.Recover(t.Context())
	r.check(err)
	raw, err := os.ReadFile(settings)
	r.check(err)
	if !checked || !restored || string(raw) != "original" || !r.state().Running() {
		t.Fatalf("profile was not recovered: %q", raw)
	}
}

func TestFailedUpdateDoesNotEnableAnInactiveEditor(t *testing.T) {
	r, _, releases := updateRig(t)
	offer := discovered(t, r, releases)
	r.stop()
	r.calls = nil
	r.answers = []int{http.StatusServiceUnavailable}
	if err := r.e.Upgrade(t.Context(), offer); err == nil || !strings.Contains(err.Error(), "remains installed") {
		t.Fatalf("update: %v", err)
	}
	if state := r.state(); state.Running() || state.Version != r.e.Pin.Version || r.called("enable") != 0 || Switching(r.e.DataDir) {
		t.Fatalf("the failed update changed service enablement: %+v %v", state, r.calls)
	}
}

func TestRepairOfNewerEditorFetchesOnlyItsOwnCommit(t *testing.T) {
	r, p, releases := updateRig(t)
	offer := discovered(t, r, releases)
	r.check(r.e.Upgrade(t.Context(), offer))
	r.stop()
	r.check(os.Remove(filepath.Join(r.e.cliDir(), offer.Version, programName)))
	if err := r.e.Install(t.Context(), true); err == nil || !strings.Contains(err.Error(), "repair the installed release") {
		t.Fatalf("the bundled installer did not refuse a downgrade: %v", err)
	}
	r.calls = nil
	r.check(r.e.Repair(t.Context(), offer.Version))
	state := r.state()
	if state.Version != offer.Version || !state.Running() || p.downloads.Load() != 2 || r.called("enable") != 0 {
		t.Fatalf("the exact installed version was not repaired: %+v, %d downloads", state, p.downloads.Load())
	}
}

func TestRollbackClearsTheGateForAnEditorThatWasAlreadyUnready(t *testing.T) {
	r, _, releases := updateRig(t)
	offer := discovered(t, r, releases)
	r.answers = []int{http.StatusServiceUnavailable}
	if err := r.e.Upgrade(t.Context(), offer); err == nil || !strings.Contains(err.Error(), "but it could not open") {
		t.Fatalf("failed rollback readiness: %v", err)
	}
	if state := r.state(); state.Version != r.e.Pin.Version || Switching(r.e.DataDir) {
		t.Fatalf("the old profile was restored but the update still blocks repair: %+v", state)
	}
	r.answers = []int{http.StatusOK}
	r.check(r.e.Upgrade(t.Context(), offer))
	if r.state().Version != offer.Version {
		t.Fatal("the next attempt did not succeed")
	}
}
