// Package runtime provisions the pinned native Chromium distribution.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Pair identifies a verified Chromium build. Revision is the Chromium revision
// returned by CDP Browser.getVersion.
type Pair struct {
	Dir            string
	Executable     string
	Version        string
	Revision       string
	FrontendDigest string
}

// Status describes the host and its active installation.
type Status struct {
	Supported bool   `json:"supported"`
	Installed bool   `json:"installed"`
	Usable    bool   `json:"usable"`
	Version   string `json:"version"`
	Offered   string `json:"offered"`
	Reason    string `json:"reason"`
}

type Store struct {
	dir      string
	offered  string
	releases map[string]release
	prepare  func(context.Context, release, string, string) error
}

func New(dataDir string) *Store {
	s := &Store{dir: filepath.Join(dataDir, "browser", "runtime"), prepare: prepareRelease,
		releases: releasesFor(chromiumCatalog, runtime.GOOS, runtime.GOARCH)}
	if _, ok := s.releases[chromiumVersion]; ok {
		s.offered = chromiumVersion
	}
	return s
}

func (s *Store) Status() Status {
	status := Status{Supported: s.offered != "", Offered: s.offered}
	if !status.Supported {
		status.Reason = "Chromium is unavailable on this operating system or CPU architecture"
		return status
	}
	pair, err := s.Active()
	status.Version = pair.Version
	status.Installed = !errors.Is(err, errNotInstalled)
	status.Usable = err == nil
	if err != nil {
		status.Reason = err.Error()
	}
	return status
}

// Active returns the installation that passed the installer's probe.
func (s *Store) Active() (Pair, error) {
	name, err := os.Readlink(filepath.Join(s.dir, "active"))
	if errors.Is(err, os.ErrNotExist) {
		return Pair{}, errNotInstalled
	}
	if err != nil {
		return Pair{}, errors.New("could not read the active Chromium installation")
	}
	lastDash := strings.LastIndexByte(name, '-')
	if !strings.HasPrefix(name, "release-") || filepath.Base(name) != name || lastDash <= len("release-") {
		return Pair{}, errors.New("invalid active Chromium installation")
	}
	version := name[len("release-"):lastDash]
	r, ok := s.releases[version]
	if !ok {
		return Pair{Version: version}, errors.New("the installed Chromium version is unavailable in this build")
	}
	pair := r.pair(filepath.Join(s.dir, name), version)
	return pair, errors.Join(checkExecutable(pair.Executable), checkFrontend(pair.Dir))
}

// Install probes a fully staged candidate before atomically switching Active.
// The caller coordinates update and removal with running browser sessions.
func (s *Store) Install(ctx context.Context, version string, probe func(context.Context, Pair) error) error {
	if version == "" {
		version = s.offered
	}
	r, ok := s.releases[version]
	if !ok {
		return errors.New("no approved Chromium release for the requested version and host")
	}
	if probe == nil {
		return errors.New("a native Chromium probe is required")
	}
	lock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()

	// Keep the active generation throughout the update. Earlier generations,
	// including those left by an interrupted update, can now be reclaimed.
	active, _ := os.Readlink(filepath.Join(s.dir, "active"))
	if err := s.clean(active); err != nil {
		return err
	}
	return s.install(ctx, version, r, probe)
}

func (s *Store) install(ctx context.Context, version string, r release, probe func(context.Context, Pair) error) error {
	stage, err := os.MkdirTemp(s.dir, "stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	destination, err := os.MkdirTemp(s.dir, "release-"+version+"-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(destination)
		}
	}()

	if err := s.prepare(ctx, r, stage, destination); err != nil {
		return err
	}
	pair := r.pair(destination, version)
	if err := checkExecutable(pair.Executable); err != nil {
		return err
	}
	if err := probe(ctx, pair); err != nil {
		return fmt.Errorf("Chromium failed the native browser probe: %w", err)
	}
	if err := checkFrontend(pair.Dir); err != nil {
		return err
	}
	next := filepath.Join(stage, "active")
	if err := os.Symlink(filepath.Base(destination), next); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(next, filepath.Join(s.dir, "active")); err != nil {
		return fmt.Errorf("activate Chromium: %w", err)
	}
	published = true
	return nil
}

func (s *Store) Remove() error {
	if _, err := os.Stat(s.dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	lock, err := s.lock(context.Background())
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := os.Remove(filepath.Join(s.dir, "active")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.clean("")
}

func (s *Store) clean(keep string) error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		name := entry.Name()
		if name != keep && (strings.HasPrefix(name, "release-") || strings.HasPrefix(name, "stage-")) {
			cleanupErr = errors.Join(cleanupErr, os.RemoveAll(filepath.Join(s.dir, name)))
		}
	}
	return cleanupErr
}

func (s *Store) lock(ctx context.Context) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		}
	}
	f.Close()
	return nil, fmt.Errorf("lock Chromium runtime: %w", err)
}

func checkExecutable(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0100 == 0 {
		return errors.New("the Chromium executable is missing or invalid")
	}
	return nil
}

func (r release) pair(dir, version string) Pair {
	return Pair{Dir: dir, Executable: filepath.Join(dir, r.executable), Version: version, Revision: r.revision, FrontendDigest: r.frontendDigest}
}

var errNotInstalled = errors.New("Chromium is not installed")

func checkFrontend(dir string) error {
	info, err := os.Lstat(filepath.Join(dir, "devtools.tar.gz"))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("the matching Chromium DevTools bundle is missing or invalid")
	}
	return nil
}
