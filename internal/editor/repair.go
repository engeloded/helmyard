package editor

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/engeloded/sessionbay/internal/update"
)

// Repair opens the installed version again. If its launcher is missing, recover
// the same commit using its publisher checksum and existing license acceptance.
func (e *Editor) Repair(ctx context.Context, version string) error {
	lock, err := update.Lock(e.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if restored, err := e.recoverUpdate(ctx); err != nil && !restored {
		return err
	}
	installed, err := readRecord(Dir(e.DataDir))
	if err != nil {
		return err
	}
	if !update.IsRelease(version) || installed.Version != version {
		return errors.New("the installed VS Code version changed: check Settings again")
	}
	if installed.License.Version != version || !validHex(installed.Commit, 20) {
		return errors.New("the installed VS Code version or license cannot be verified")
	}
	return e.repairInstalled(ctx, installed)
}

func (e *Editor) repairInstalled(ctx context.Context, installed record) error {
	if err := e.ready(ctx); err != nil {
		return err
	}
	next := *e
	next.Pin = Pin{Version: installed.Version, Commit: installed.Commit}
	if err := next.ensureInstalledLauncher(ctx); err != nil {
		return err
	}
	wanted, err := next.wanted()
	if err != nil {
		return err
	}
	if err := next.startUsing(ctx, wanted, next.restartForRepair); err != nil {
		return err
	}
	return next.open(ctx)
}

func (e *Editor) ensureInstalledLauncher(ctx context.Context) error {
	program := filepath.Join(e.cliDir(), e.Pin.Version, programName)
	info, err := os.Lstat(program)
	if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o100 != 0 {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	meta, err := e.releaseMetadata(ctx, e.Pin.Version)
	if err != nil {
		return err
	}
	if meta.Commit != e.Pin.Commit {
		return ErrOfferChanged
	}
	e.Pin.SHA256 = map[string]string{e.platform(): meta.Digest}
	return e.download(ctx, true)
}

func (e *Editor) restartForRepair(ctx context.Context, changed bool) error {
	if !changed && e.active(ctx) && e.listens(ctx) {
		return nil
	}
	if e.mac() {
		if err := e.checkLaunchdEnabled(ctx); err != nil {
			return err
		}
	}
	return e.restartReplacement(ctx)
}
