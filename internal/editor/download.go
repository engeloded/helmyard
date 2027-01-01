package editor

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"
)

const (
	downloadTimeout = 5 * time.Minute
	maxArchive      = 100 << 20
	maxProgram      = 500 << 20
	programName     = "code"
)

func (e *Editor) cliDir() string { return filepath.Join(Dir(e.DataDir), "cli") }

// download puts the pinned command line of VS Code into its folder, which exists only with a
// program whose archive had the right checksum. A failure leaves nothing.
func (e *Editor) download(ctx context.Context, exact bool) (err error) {
	target := filepath.Join(e.cliDir(), e.Pin.Version)
	if _, err := os.Stat(filepath.Join(target, programName)); err == nil && !exact {
		return nil
	}
	if err := os.MkdirAll(e.cliDir(), 0o700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(e.cliDir(), ".new-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(stage))
			_ = os.Remove(e.cliDir()) // only empty folders go
			_ = os.Remove(Dir(e.DataDir))
		}
	}()
	e.say("Downloading VS Code %s ...", e.Pin.Version)
	archive := filepath.Join(stage, "archive")
	if err := e.fetchArchive(ctx, archive, exact); err != nil {
		return fmt.Errorf("download VS Code: %w", err)
	}
	if err := e.unpack(archive, filepath.Join(stage, programName)); err != nil {
		return fmt.Errorf("unpack VS Code: %w", err)
	}
	if err := os.Remove(archive); err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return os.Rename(stage, target)
}

// fetch downloads the archive and compares its checksum.
func (e *Editor) fetchArchive(ctx context.Context, to string, exact bool) (err error) {
	version := e.Pin.Version
	if exact {
		version = "commit:" + e.Pin.Commit
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.Downloads+"/"+version+"/"+e.platform()+"/stable", nil)
	if err != nil {
		return err
	}
	client := *e.Client
	client.CheckRedirect = func(to *http.Request, via []*http.Request) error {
		if len(via) > 9 {
			return errors.New("too many redirects")
		}
		return onlyHTTPS(to)
	}
	if err := onlyHTTPS(req); err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", res.Status)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(res.Body, maxArchive+1))
	if err != nil {
		return err
	}
	if n > maxArchive {
		return errors.New("the archive is too large")
	}
	if got, want := hex.EncodeToString(sum.Sum(nil)), e.Pin.SHA256[e.platform()]; got != want {
		return fmt.Errorf("the checksum is %s and not %s: nothing was installed", got, want)
	}
	return nil
}

// onlyHTTPS applies to the publisher and each redirect to its download CDN.
func onlyHTTPS(r *http.Request) error {
	if r.URL.Scheme != "https" || r.URL.User != nil {
		return errors.New("only https is allowed")
	}
	return nil
}

// unpack takes the one program out of the archive and nothing else. Microsoft packs it as a zip for
// macOS and as a tar for Linux.
func (e *Editor) unpack(archive, to string) error {
	if e.mac() {
		return unzip(archive, to)
	}
	return untar(archive, to)
}

func unzip(archive, to string) error {
	files, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer files.Close()
	for _, file := range files.File {
		if path.Clean(file.Name) != programName || !file.Mode().IsRegular() {
			continue
		}
		from, err := file.Open()
		if err != nil {
			return err
		}
		return errors.Join(writeProgram(to, from), from.Close())
	}
	return fmt.Errorf("the archive holds no %q", programName)
}

func untar(archive, to string) (err error) {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	zipped, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	files := tar.NewReader(zipped)
	for {
		head, err := files.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the archive holds no %q", programName)
		}
		if err != nil {
			return err
		}
		if filepath.Clean(head.Name) == programName && head.Typeflag == tar.TypeReg {
			return writeProgram(to, files)
		}
	}
}

func writeProgram(to string, from io.Reader) (err error) {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	n, err := io.Copy(out, io.LimitReader(from, maxProgram+1))
	if err == nil && n > maxProgram {
		err = errors.New("the program is too large")
	}
	return err
}

// removeOlder removes the programs of other versions.
func (e *Editor) removeOlder() error {
	entries, err := os.ReadDir(e.cliDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		if entry.Name() != e.Pin.Version {
			err = errors.Join(err, os.RemoveAll(filepath.Join(e.cliDir(), entry.Name())))
		}
	}
	return err
}
