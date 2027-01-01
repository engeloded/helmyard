// Package editor installs VS Code for the browser as a service of the user, and says how it is.
//
// It is Microsoft's program under Microsoft's license, so nothing is downloaded before the user
// accepted that. The package reads no environment: folders, the way to run commands and the
// address of the download are the caller's, so that a test reaches neither the user's own
// services nor Microsoft.
package editor

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
)

const (
	journalLines = 20
	// openTimeout is for the first opening, at which VS Code downloads its server.
	openTimeout = 5 * time.Minute
	openPoll    = time.Second
	// maxFailed is how many errors in a row the editor may answer before that is the result.
	maxFailed = 10
)

// Editor is the installation of one user.
type Editor struct {
	Home string
	// DataDir is the app's data folder; the editor has a folder in it.
	DataDir string
	// RuntimeDir is the user's $XDG_RUNTIME_DIR. macOS has none.
	RuntimeDir string
	// OS and Arch are the machine's, as Go names them; no OS is this one.
	OS, Arch string
	// UID and Env are for the job on a Mac: whose it is, and what it gets of the user's terminal.
	UID int
	Env map[string]string
	Run service.Runner
	Out io.Writer
	// Terminal says that somebody can be asked; Line then reads an answer in lower case.
	Terminal bool
	Line     func() (string, error)

	Pin       Pin
	Downloads string
	Client    *http.Client
	// Timeout and Poll are for the first opening; zero is the default.
	Timeout, Poll time.Duration
	// Grace is how long an editor that runs has to listen before it is started anew; zero is the default.
	Grace time.Duration

	accepted  time.Time
	trialData string
}

func (e *Editor) say(format string, args ...any) { fmt.Fprintf(e.Out, format+"\n", args...) }

// Supported reports whether VS Code can be installed on such a machine.
func Supported(goos, arch string) bool { return platforms[goos+"/"+arch] != "" }

func (e *Editor) system() string { return cmp.Or(e.OS, runtime.GOOS) }

func (e *Editor) mac() bool { return e.system() == "darwin" }

func (e *Editor) platform() string { return platforms[e.system()+"/"+e.Arch] }

func (e *Editor) manager() service.Manager { return service.Manager{Run: e.Run} }

// Installed reports whether an install was completed.
func (e *Editor) Installed() bool {
	state, err := Read(e.DataDir)
	return err == nil && state.Installed
}

// License shows the license and asks for it, unless this version's was accepted before. False
// is the user's no; that nobody can be asked is an error. It writes nothing.
func (e *Editor) License(accept bool) (bool, error) {
	if !Supported(e.system(), e.Arch) {
		return false, errors.New("VS Code is not available for " + e.system() + " on " + e.Arch)
	}
	r, err := readRecord(Dir(e.DataDir))
	if err != nil {
		return false, err
	}
	if !e.accepted.IsZero() || r.License.Version == e.Pin.Version {
		return true, nil
	}
	e.say(strings.TrimRight(licenseText, "\n"), e.Pin.Version, LicenseLink)
	if !accept {
		if !e.Terminal {
			return false, errors.New("no terminal to ask for the license: give --accept-vscode-license")
		}
		fmt.Fprint(e.Out, `Type "yes" to accept the license: `)
		answer, err := e.Line()
		if err != nil || answer != "yes" {
			return false, err
		}
	}
	e.accepted = time.Now().UTC()
	return true, nil
}

// Install downloads the pinned VS Code, starts its service and opens it once. Run again, it
// completes an install that was cut off, and leaves an editor alone that runs as wanted.
func (e *Editor) Install(ctx context.Context, acceptLicense bool) error {
	accepted, err := e.License(acceptLicense)
	if err != nil {
		return err
	}
	if !accepted {
		return errors.New("the license was not accepted, nothing was downloaded")
	}
	if err := e.ready(ctx); err != nil {
		return err
	}
	lock, err := update.Lock(e.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err := e.recoverUpdate(ctx); err != nil {
		return err
	}
	old, err := readRecord(Dir(e.DataDir))
	if err != nil {
		return err
	}
	if update.Newer(old.Version, e.Pin.Version) {
		return errors.New("the installed VS Code is newer than the bundled version: repair the installed release")
	}
	if old.Version != "" && old.Version != e.Pin.Version {
		candidate := *e
		return candidate.replace(ctx, old)
	}
	if _, _, err := e.readUnit(); err != nil {
		return err
	}
	wanted, err := e.wanted()
	if err != nil {
		return err
	}
	if err := appdir.Prepare(e.DataDir); err != nil {
		return err
	}
	if err := e.download(ctx, false); err != nil {
		return err
	}
	if err := e.start(ctx, wanted); err != nil {
		return fmt.Errorf("start VS Code: %w", err)
	}
	if err := e.removeOlder(); err != nil {
		e.say("warning: %v", err)
	}
	if err := e.open(ctx); err != nil {
		e.say("%s", strings.TrimRight(e.journal(ctx), "\n"))
		return fmt.Errorf("VS Code is installed but does not open: %w. At its first opening it downloads its server from "+
			"Microsoft, which a proxy or firewall can block", err)
	}
	e.say("VS Code %s is installed.", e.Pin.Version)
	return nil
}

// start writes the unit and starts it. The record names the unit that was started only after
// that, so that the next install completes one that was cut off.
func (e *Editor) start(ctx context.Context, wanted []byte) error {
	return e.startUsing(ctx, wanted, e.startService)
}

func (e *Editor) startUsing(ctx context.Context, wanted []byte, activate func(context.Context, bool) error) error {
	dir := Dir(e.DataDir)
	r, err := readRecord(dir)
	if err != nil {
		return err
	}
	if r.License.Version != e.Pin.Version {
		r.License = license{Version: e.Pin.Version, Link: LicenseLink, AcceptedAt: e.accepted}
		if err := r.save(dir); err != nil {
			return err
		}
	}
	old, _, err := e.readUnit()
	if err != nil {
		return err
	}
	if !bytes.Equal(old, wanted) {
		if err := os.MkdirAll(filepath.Dir(e.unitPath()), 0o755); err != nil {
			return err
		}
		if err := writeFile(e.unitPath(), wanted, 0o644); err != nil {
			return err
		}
	}
	sum := sha256.Sum256(wanted)
	started := hex.EncodeToString(sum[:])
	if err := activate(ctx, r.Started != started); err != nil {
		return err
	}
	next := record{License: r.License, Version: e.Pin.Version, Commit: e.Pin.Commit, Started: started,
		Socket: filepath.Join(e.socketDir(), socketName)}
	if next == r {
		return nil
	}
	return next.save(dir)
}

// open asks for the editor's page until it comes. That makes VS Code download its server, which
// it does by itself and our checksum does not cover.
func (e *Editor) open(ctx context.Context) error {
	state, err := Read(e.DataDir)
	if err != nil {
		return err
	}
	return e.openAt(ctx, state.Socket, false)
}

func (e *Editor) openAt(ctx context.Context, socket string, strict bool) error {
	timeout, poll := e.Timeout, e.Poll
	if timeout == 0 {
		timeout = openTimeout
	}
	if poll == 0 {
		poll = openPoll
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	transport := &http.Transport{DialContext: Dialer(socket)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	e.say("Opening VS Code. The first time it downloads its server, which can take minutes ...")
	last := errors.New("no answer")
	for failed := 0; ; {
		status, err := page(ctx, client)
		switch {
		case err != nil:
			if ctx.Err() == nil {
				last = err // it is starting
			}
		case status == http.StatusAccepted:
			last, failed = errors.New("the download of its server did not end"), 0
		case status == http.StatusOK || !strict && status < http.StatusBadRequest:
			return nil
		default:
			last = fmt.Errorf("it answers %d %s", status, http.StatusText(status))
			if failed++; failed >= maxFailed {
				return last
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gave up after %s: %w", timeout, last)
		case <-time.After(poll):
		}
	}
}

func page(ctx context.Context, client *http.Client) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+BasePath+"/", nil)
	if err != nil {
		return 0, err
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	return res.StatusCode, res.Body.Close()
}

// Dialer connects to a Unix socket whatever address is asked for.
func Dialer(socket string) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}
}

// Uninstall stops the editor and removes its unit and what was downloaded. The user's settings
// and extensions stay unless purged. Where nothing is installed it does and says nothing.
func (e *Editor) Uninstall(ctx context.Context, purge bool) error {
	remove, release, err := e.BeginUninstall(ctx)
	if err != nil {
		return err
	}
	defer release()
	return remove(ctx, purge)
}

// BeginUninstall reserves the Editor before the app uninstaller makes other changes.
// The caller must hold the reservation until it finishes removing the app.
func (e *Editor) BeginUninstall(ctx context.Context) (remove func(context.Context, bool) error, release func(), err error) {
	if _, err := os.Stat(e.DataDir); errors.Is(err, fs.ErrNotExist) {
		return func(ctx context.Context, _ bool) error { return e.removeUnit(ctx) }, func() {}, nil
	}
	lock, err := update.Lock(e.DataDir)
	if err != nil {
		return nil, nil, err
	}
	release = func() { _ = lock.Close() }
	if restored, err := e.recoverUpdate(ctx); err != nil && !restored {
		release()
		return nil, nil, err
	}
	return e.removeInstalled, release, nil
}

func (e *Editor) removeInstalled(ctx context.Context, purge bool) error {
	if err := e.removeUnit(ctx); err != nil {
		return err
	}
	dir := Dir(e.DataDir)
	paths := []string{e.cliDir(), filepath.Join(dir, "server"), filepath.Join(dir, recordName), filepath.Join(dir, attemptName)}
	if purge {
		paths = []string{dir}
	}
	if e.mac() { // on Linux systemd removes the folder of the sockets
		paths = append([]string{e.socketDir(), e.log()}, paths...)
	}
	for _, path := range paths {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	_ = os.Remove(dir) // only an empty folder goes
	if e.mac() {
		_ = os.Remove(filepath.Dir(e.socketDir())) // the same
	}
	if _, err := os.Stat(serverData(dir)); err == nil {
		e.say("Kept: the settings and extensions of VS Code in %s", serverData(dir))
	}
	return nil
}

func (e *Editor) removeUnit(ctx context.Context) error {
	_, exists, err := e.readUnit()
	if err != nil {
		e.say("kept: %v", err)
		return nil
	}
	if !exists {
		return nil
	}
	if err := e.stopService(ctx); err != nil {
		if e.active(ctx) {
			return fmt.Errorf("VS Code cannot be stopped: %w", err)
		}
		e.say("warning: %v", err)
	}
	if err := os.Remove(e.unitPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if e.mac() {
		return nil
	}
	if err := e.manager().DaemonReload(ctx); err != nil {
		e.say("warning: %v", err)
	}
	return nil
}

// Status is what "sessionbay editor status" says.
type Status struct {
	State
	// Pinned is the version that this program installs.
	Pinned string
	// Accepted says that the license of the pinned version was accepted.
	Accepted bool
	// Active says that the service runs.
	Active bool
}

// Status reads the record and asks systemd or launchd.
func (e *Editor) Status(ctx context.Context) (Status, error) {
	r, err := readRecord(Dir(e.DataDir))
	if err != nil {
		return Status{}, err
	}
	state := r.state()
	status := Status{State: state, Pinned: e.Pin.Version, Accepted: r.License.Version == e.Pin.Version}
	if state.Installed {
		status.Active = e.active(ctx)
	}
	return status, nil
}
