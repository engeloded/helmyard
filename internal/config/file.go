package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	// BackupInfix stands between the file's name and the time in the name of a backup.
	BackupInfix = ".backup-"
	backupTime  = "20060102T150405.000000000Z"
	keepBackups = 10
)

// ErrChanged means the file is not the one that the caller saw.
var ErrChanged = errors.New("config: the file was changed meanwhile")

// ErrTooLarge means the text is no configuration.
var ErrTooLarge = fmt.Errorf("config: it is larger than %d bytes", maxFile)

// File is the configuration file as it is on disk.
type File struct {
	Text   []byte
	Exists bool
	// Revision names the content, "" when there is no file.
	Revision string
}

// ReadFile reads the file. That there is none is no error.
func ReadFile(path string) (File, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("config: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return File{}, fmt.Errorf("config: %w", err)
	}
	if len(raw) > maxFile {
		return File{}, fmt.Errorf("%w: %s", ErrTooLarge, path)
	}
	sum := sha256.Sum256(raw)
	return File{Text: raw, Exists: true, Revision: hex.EncodeToString(sum[:])}, nil
}

// Parse reads a text as if it stood in the file at path, which is not touched. The error is an
// *Error when the text is at fault.
func Parse(text []byte, path, home string) (*Config, error) {
	if len(text) > maxFile {
		return nil, ErrTooLarge
	}
	return parse(text, path, home)
}

// Save replaces the file by the text in one step and keeps the old one beside it. It returns
// the backup's path, "" when there was nothing to keep. revision is that of the file which the
// caller saw; ErrChanged means that another one is there now. The caller has parsed the text,
// and calls Save once at a time.
func Save(path string, text []byte, revision string) (backup string, err error) {
	// A link stays one: the file it leads to is replaced.
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(path); err == nil {
			return "", fmt.Errorf("config: %s is a link to a file that does not exist", path)
		}
		real, err = path, os.MkdirAll(filepath.Dir(path), 0o700)
	}
	if err != nil {
		return "", fmt.Errorf("config: %w", err)
	}
	now, err := ReadFile(real)
	if err != nil {
		return "", err
	}
	if now.Revision != revision {
		return "", ErrChanged
	}
	if now.Exists && bytes.Equal(now.Text, text) {
		return "", nil
	}
	mode := fs.FileMode(0o600)
	if now.Exists {
		info, err := os.Stat(real)
		if err != nil {
			return "", fmt.Errorf("config: %w", err)
		}
		mode = info.Mode().Perm()
		backup = path + BackupInfix + time.Now().UTC().Format(backupTime)
		if err := replace(backup, now.Text, 0o600); err != nil {
			return "", err
		}
	}
	if err := replace(real, text, mode); err != nil {
		return backup, err
	}
	if err := prune(path); err != nil {
		log.Printf("%v", err) // the file is saved all the same
	}
	return backup, nil
}

// replace writes a file so that at every moment, also after a power loss, either the old or the
// new one is there whole.
func replace(path string, text []byte, mode fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	defer func() {
		if err != nil {
			err = fmt.Errorf("config: %w", errors.Join(err, os.Remove(f.Name())))
		}
	}()
	_, err = f.Write(text)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	if folder, err := os.Open(dir); err == nil { // the file is there; this only makes it last
		_ = folder.Sync()
		_ = folder.Close()
	}
	return nil
}

var backupStamp = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}\.[0-9]{9}Z$`)

// Backups are the paths of the file's backups, oldest first.
func Backups(path string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	prefix := filepath.Base(path) + BackupInfix
	var out []string
	for _, entry := range entries { // sorted by name, which is by time
		if name := entry.Name(); len(name) > len(prefix) && name[:len(prefix)] == prefix && backupStamp.MatchString(name[len(prefix):]) {
			out = append(out, filepath.Join(filepath.Dir(path), name))
		}
	}
	return slices.Clip(out), nil
}

func prune(path string) error {
	all, err := Backups(path)
	if err != nil {
		return err
	}
	for _, old := range all[:max(0, len(all)-keepBackups)] {
		if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("config: %w", err)
		}
	}
	return nil
}
