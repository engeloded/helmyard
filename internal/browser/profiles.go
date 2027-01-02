package browser

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const pendingProfileCopy = ".sessionbay-pending-copy"

// copyProfiles keeps the active profile intact. An unused copy from a prior
// failed activation can be replaced with a fresh snapshot on retry.
func copyProfiles(ctx context.Context, root, previous, next string) error {
	if previous == "" || previous == next {
		return nil
	}
	source, destination := filepath.Join(root, previous), filepath.Join(root, next)
	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	replacePending := false
	if _, err := os.Stat(destination); err == nil {
		if _, err := os.Lstat(filepath.Join(destination, pendingProfileCopy)); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		replacePending = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	staging, err := os.MkdirTemp(root, ".profile-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	err = fs.WalkDir(os.DirFS(source), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(staging, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if !entry.Type().IsRegular() {
			return nil
		} // Chromium's private singleton sockets and links
		return copyProfileFile(filepath.Join(source, filepath.FromSlash(name)), target)
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(staging, pendingProfileCopy), nil, 0600); err != nil {
		return err
	}
	if replacePending {
		if err := os.RemoveAll(destination); err != nil {
			return err
		}
	}
	return os.Rename(staging, destination)
}

// markProfilesActive protects a snapshot before Chromium or another update uses it.
func markProfilesActive(root, version string) error {
	if version == "" {
		return nil
	}
	err := os.Remove(filepath.Join(root, version, pendingProfileCopy))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func copyProfileFile(source, destination string) error {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Close())
}
