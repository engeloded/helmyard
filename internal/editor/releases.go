package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/update"
)

const (
	metadataTimeout = 15 * time.Second
	maxMetadata     = 64 << 10
)

var ErrOfferChanged = errors.New("the VS Code offer has changed: check for updates again")

// Offer identifies one stable build of the Editor for the installed release and this platform.
type Offer struct {
	Version                        string `json:"version"`
	ID                             string `json:"id"`
	from, platform, commit, digest string
}

type UpdateStatus struct {
	Offer     *Offer     `json:"offer,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Error     string     `json:"error,omitempty"`
	Checking  bool       `json:"checking,omitempty"`
}

// Releases keeps metadata only. The Editor changes after the user approves an exact offer.
type Releases struct {
	editor     *Editor
	background bool

	mu             sync.Mutex
	status         UpdateStatus
	checkedVersion string
	due            time.Time
}

func NewReleases(e *Editor, background bool) *Releases {
	return &Releases{editor: e, background: background, due: time.Now().Add(update.FirstCheck)}
}

func (r *Releases) Run(ctx context.Context) {
	if !r.background {
		return
	}
	for wait := update.FirstCheck; ; wait = update.StepEvery {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		r.mu.Lock()
		due := !time.Now().Round(0).Before(r.due.Round(0))
		r.mu.Unlock()
		if due {
			r.Check(ctx)
		}
	}
}

// Status hides an offer or result for an installation that has since changed.
func (r *Releases) Status(current string) UpdateStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.checkedVersion != current {
		return UpdateStatus{Checking: r.status.Checking}
	}
	return r.status
}

func (r *Releases) Check(ctx context.Context) {
	r.mu.Lock()
	if r.status.Checking {
		r.mu.Unlock()
		return
	}
	r.status.Checking = true
	r.mu.Unlock()

	state, err := Read(r.editor.DataDir)
	var offer *Offer
	if err == nil && state.Installed {
		offer, err = r.editor.findRelease(ctx, state.Version)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.status.Checking = false
	if ctx.Err() != nil {
		return
	}
	now := time.Now().UTC()
	if r.checkedVersion != state.Version {
		r.status = UpdateStatus{}
	}
	r.checkedVersion = state.Version
	if err != nil {
		r.status.Error = "Could not check for VS Code updates: " + err.Error()
		r.due = now.Add(update.RetryAfter)
		return
	}
	r.status = UpdateStatus{Offer: offer}
	if state.Installed {
		r.status.CheckedAt = &now
		r.due = now.Add(update.CheckEvery)
	} else {
		// Notice an Editor installed since the last tick.
		r.due = now.Add(update.StepEvery)
	}
}

func (r *Releases) Confirm(current, version, id string) (Offer, error) {
	offer := r.Status(current).Offer
	if offer == nil || offer.Version != version || offer.ID != id {
		return Offer{}, ErrOfferChanged
	}
	return *offer, nil
}

type releaseMetadata struct {
	Version string `json:"productVersion"`
	Name    string `json:"name"`
	Commit  string `json:"version"`
	Digest  string `json:"sha256hash"`
}

func (e *Editor) findRelease(ctx context.Context, current string) (*Offer, error) {
	latest, err := e.metadata(ctx, "/api/latest/"+e.platform()+"/stable")
	if err != nil {
		return nil, err
	}
	if !update.Newer(latest.Version, current) {
		return nil, nil
	}
	// The latest endpoint publishes the version and commit. The checksum is on the exact release.
	meta, err := e.releaseMetadata(ctx, latest.Version)
	if err != nil {
		return nil, err
	}
	if meta.Commit != latest.Commit {
		return nil, ErrOfferChanged
	}
	id := sha256.Sum256([]byte(current + "/" + e.platform() + "/" + meta.Version + "/" + meta.Commit + "/" + meta.Digest))
	return &Offer{Version: meta.Version, ID: hex.EncodeToString(id[:]), from: current,
		platform: e.platform(), commit: meta.Commit, digest: meta.Digest}, nil
}

func (e *Editor) releaseMetadata(ctx context.Context, version string) (releaseMetadata, error) {
	meta, err := e.metadata(ctx, "/api/versions/"+version+"/"+e.platform()+"/stable")
	if err != nil {
		return releaseMetadata{}, err
	}
	if meta.Version != version || !validHex(meta.Digest, 32) {
		return releaseMetadata{}, errors.New("VS Code release metadata does not match the requested version or lacks its SHA-256")
	}
	return meta, nil
}

// metadata reads a single artifact's metadata on Microsoft's stable, platform-specific endpoint.
func (e *Editor) metadata(ctx context.Context, path string) (releaseMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.Downloads+path, nil)
	if err != nil {
		return releaseMetadata{}, err
	}
	if err := onlyHTTPS(req); err != nil {
		return releaseMetadata{}, err
	}
	client := *e.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return releaseMetadata{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return releaseMetadata{}, fmt.Errorf("Microsoft's release service answered HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxMetadata+1))
	if err != nil {
		return releaseMetadata{}, err
	}
	var meta releaseMetadata
	if len(body) > maxMetadata || json.Unmarshal(body, &meta) != nil {
		return releaseMetadata{}, errors.New("invalid VS Code release metadata")
	}
	if meta.Version == "" {
		meta.Version = meta.Name
	}
	if !update.IsRelease(meta.Version) || !validHex(meta.Commit, 20) {
		return releaseMetadata{}, errors.New("VS Code metadata lacks a stable version or commit")
	}
	return meta, nil
}

func validHex(value string, size int) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == size && hex.EncodeToString(raw) == value
}
