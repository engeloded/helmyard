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

	"github.com/engeloded/helmyard/internal/update"
)

const nextVersion = "1.2.4"

type publisher struct {
	downloads     atomic.Int32
	wrongDigest   atomic.Bool
	changedCommit atomic.Bool
	failCheck     atomic.Bool
}

func updateRig(t *testing.T) (*rig, *publisher, *Releases) {
	t.Helper()
	r := newRig(t)
	r.check(r.install(true))
	p := &publisher{}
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

func TestInterruptedEditorUpdateRecoversFromTheSavedUnit(t *testing.T) {
	r, _, _ := updateRig(t)
	old, err := readRecord(Dir(r.e.DataDir))
	r.check(err)
	unit, _, err := r.e.readUnit()
	r.check(err)
	r.check(r.e.savePending(pendingUpdate{Previous: old, PreviousUnit: unit, Target: nextVersion, WasActive: true}))
	next, err := unitWithData(Dir(r.e.DataDir), filepath.Join(Dir(r.e.DataDir), trialName), Pin{Version: nextVersion, Commit: strings.Repeat("a", 40)})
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
