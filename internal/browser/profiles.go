package browser

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// copyProfiles leaves the old version intact and publishes a private copy only after it completes.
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
	if _, err := os.Stat(destination); err == nil {
		return nil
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
	return os.Rename(staging, destination)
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
