package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	profileStage   = "update-profile-stage"
	profileBackup  = "update-profile-backup"
	profileAbsent  = "update-profile-absent"
	profileDiscard = "update-profile-discard"
)

// Stage a copy of the profile once the old version has stopped. The replacement can
// migrate its copy while the original remains available for rollback.
func (e *Editor) stageProfile(ctx context.Context) error {
	dir := Dir(e.DataDir)
	live := serverData(dir)
	stage := filepath.Join(dir, profileStage)
	info, err := os.Lstat(live)
	if errors.Is(err, fs.ErrNotExist) {
		return writeFile(filepath.Join(dir, profileAbsent), nil, 0o600)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("the VS Code profile must be a directory to update it safely")
	}
	if err := os.Mkdir(stage, 0o700); err != nil {
		return err
	}
	if err := copyProfile(ctx, live, stage); err != nil {
		return fmt.Errorf("copy the VS Code profile: %w", err)
	}
	if err := os.Rename(live, filepath.Join(dir, profileBackup)); err != nil {
		return err
	}
	return os.Rename(stage, live)
}

// Copy the saved data with the original permissions. Live sockets left behind by
// extensions are transient, and links out of the profile cannot be snapshotted.
func copyProfile(ctx context.Context, source, target string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	type directory struct {
		path string
		mode fs.FileMode
	}
	var directories []directory
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		to := filepath.Join(target, filepath.FromSlash(name))
		switch entry.Type() {
		case fs.ModeDir:
			info, err := entry.Info()
			if err != nil {
				return err
			}
			directories = append(directories, directory{to, info.Mode().Perm()})
			return os.MkdirAll(to, 0o700)
		case fs.ModeSymlink:
			_, err := root.Stat(name)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			link, err := root.Readlink(name)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		case fs.ModeSocket:
			return nil
		case 0:
			return copyProfileFile(root, name, to)
		default:
			return fmt.Errorf("unsupported file in the VS Code profile: %s", name)
		}
	})
	if err != nil {
		return err
	}
	for i := len(directories) - 1; i >= 0; i-- {
		if err := os.Chmod(directories[i].path, directories[i].mode); err != nil {
			return err
		}
	}
	return nil
}

func copyProfileFile(root *os.Root, name, to string) error {
	in, err := root.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Chmod(info.Mode().Perm()), out.Close())
}

// Rename the saved profile back after the previous service definition is in place.
// The rename removes the backup marker, so interrupted rollback is repeatable.
func (e *Editor) restoreProfile() error {
	dir := Dir(e.DataDir)
	backup := filepath.Join(dir, profileBackup)
	hasBackup, err := exists(backup)
	if err != nil {
		return err
	}
	absent := filepath.Join(dir, profileAbsent)
	wasAbsent, err := exists(absent)
	if err != nil || !hasBackup && !wasAbsent {
		return err
	}
	live := serverData(dir)
	if err := discardProfile(live, filepath.Join(dir, profileDiscard)); err != nil {
		return err
	}
	if hasBackup {
		return os.Rename(backup, live)
	}
	return os.Remove(absent)
}

// A reboot can recreate a live directory after a prior rollback already moved
// a candidate aside. Give each discarded profile its own directory.
func discardProfile(live, discard string) error {
	present, err := exists(live)
	if err != nil || !present {
		return err
	}
	if err := os.MkdirAll(discard, 0o700); err != nil {
		return err
	}
	folder, err := os.MkdirTemp(discard, "profile-*")
	if err != nil {
		return err
	}
	return os.Rename(live, filepath.Join(folder, "data"))
}

func (e *Editor) stopForRestore(ctx context.Context) error {
	if e.mac() {
		return e.launchd().Unload(ctx)
	}
	return e.manager().Stop(ctx, UnitName)
}

func exists(name string) (bool, error) {
	_, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
