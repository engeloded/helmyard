package editor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
)

const (
	pendingName    = "update-pending.json"
	trialName      = "update-trial"
	restoreTimeout = 45 * time.Second
)

// A pending replacement can be reverted after a daemon crash. The installed record is the
// commit point. Until then the previous unit and its executable remain available.
type pendingUpdate struct {
	PreviousUnit []byte
	Previous     record
	Target       string
	Commit       string
	WasActive    bool
}

func (e *Editor) serverData() string {
	if e.trialData != "" {
		return e.trialData
	}
	return serverData(Dir(e.DataDir))
}

func pendingPath(dataDir string) string { return filepath.Join(Dir(dataDir), pendingName) }

// Switching keeps new browser requests from reaching a replacement being tested.
func Switching(dataDir string) bool {
	hasPending, err := exists(pendingPath(dataDir))
	if err != nil || !hasPending {
		return err != nil
	}
	pending, err := readPending(dataDir)
	if err != nil {
		return true
	}
	current, err := readRecord(Dir(dataDir))
	return err != nil || !pending.committed(current)
}

// Upgrade uses the approved publisher metadata, leaving the pinned installer available separately.
func (e *Editor) Upgrade(ctx context.Context, offer Offer) error {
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
	if old.Version != offer.from || !update.Newer(offer.Version, old.Version) || offer.platform != e.platform() {
		return ErrOfferChanged
	}
	meta, err := e.releaseMetadata(ctx, offer.Version)
	if err != nil {
		return err
	}
	if meta.Commit != offer.commit || meta.Digest != offer.digest {
		return ErrOfferChanged
	}
	next := *e
	next.Pin = Pin{Version: offer.Version, Commit: offer.commit, SHA256: map[string]string{offer.platform: offer.digest}}
	next.accepted = time.Now().UTC()
	return next.replace(ctx, old)
}

func (e *Editor) replace(ctx context.Context, old record) error {
	if err := e.ready(ctx); err != nil {
		return err
	}
	unit, exists, err := e.readUnit()
	if err != nil {
		return err
	}
	wasActive := old.state().Running() || e.active(ctx)
	if !exists && wasActive {
		return errors.New("VS Code is running without its service definition: restore the definition or stop VS Code before replacing it")
	}
	if e.mac() {
		if err := e.checkLaunchdEnabled(ctx); err != nil {
			return err
		}
		if exists {
			e.Env = service.PlistEnvironment(unit)
		}
	}
	if old.License.Version == e.Pin.Version && e.accepted.IsZero() {
		e.accepted = old.License.AcceptedAt
	}
	wanted, err := e.wanted()
	if err != nil {
		return err
	}
	if err := e.cleanProfilePaths(); err != nil {
		return err
	}
	if err := e.download(ctx, true); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pending := pendingUpdate{PreviousUnit: unit, Previous: old, Target: e.Pin.Version, Commit: e.Pin.Commit,
		WasActive: wasActive}
	if err := e.savePending(pending); err != nil {
		return err
	}
	if err := e.activate(ctx, wanted); err != nil {
		e.say("Restoring VS Code %s ...", old.Version)
		restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
		defer cancel()
		if restored, rollback := e.recoverUpdate(restore); rollback != nil {
			if restored {
				return fmt.Errorf("update failed: %w. Restored VS Code %s files, but it could not open: %w", err, old.Version, rollback)
			}
			return fmt.Errorf("update failed: %w. Could not restore VS Code %s: %w", err, old.Version, rollback)
		}
		if !pending.WasActive {
			return fmt.Errorf("update failed: %w. VS Code %s remains installed", err, old.Version)
		}
		return fmt.Errorf("update failed: %w. Restored VS Code %s", err, old.Version)
	}
	if err := e.clearPending(); err != nil {
		e.say("warning: %v", err)
	}
	if err := e.removeOlder(); err != nil {
		e.say("warning: %v", err)
	}
	e.say("VS Code was updated to %s", e.Pin.Version)
	return nil
}

func (e *Editor) checkLaunchdEnabled(ctx context.Context) error {
	disabled, err := e.launchd().Disabled(ctx)
	if err != nil {
		return err
	}
	if disabled {
		return errors.New("VS Code is disabled in launchd: enable its job before updating it")
	}
	return nil
}

func (e *Editor) activate(ctx context.Context, wanted []byte) error {
	path := e.unitPath()
	socket := filepath.Join(e.socketDir(), socketName)
	trial := *e
	trial.trialData = filepath.Join(Dir(e.DataDir), trialName)
	testUnit, err := trial.wanted()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	e.say("Restarting VS Code to check %s ...", e.Pin.Version)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := writeFile(path, testUnit, 0o644); err != nil {
		return err
	}
	if err := e.restartReplacement(ctx); err != nil {
		return err
	}
	if err := e.openAt(ctx, socket, true); err != nil {
		return err
	}
	e.say("Preparing the settings and extensions for VS Code %s ...", e.Pin.Version)
	if err := e.stageProfile(ctx); err != nil {
		return err
	}
	e.say("Starting VS Code %s with your settings and extensions ...", e.Pin.Version)
	if err := writeFile(path, wanted, 0o644); err != nil {
		return err
	}
	if err := e.restartReplacement(ctx); err != nil {
		return err
	}
	if err := e.openAt(ctx, socket, true); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sum := sha256.Sum256(wanted)
	next := record{License: license{Version: e.Pin.Version, Link: LicenseLink, AcceptedAt: e.accepted},
		Version: e.Pin.Version, Commit: e.Pin.Commit, Socket: socket, Started: hex.EncodeToString(sum[:])}
	return next.save(Dir(e.DataDir))
}

func (e *Editor) savePending(p pendingUpdate) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeFile(pendingPath(e.DataDir), raw, 0o600)
}

func (e *Editor) clearPending() error {
	if err := os.Remove(pendingPath(e.DataDir)); err != nil {
		return err
	}
	return e.cleanProfilePaths()
}

func (e *Editor) cleanProfilePaths() error {
	dir := Dir(e.DataDir)
	return errors.Join(
		os.RemoveAll(filepath.Join(dir, trialName)),
		os.RemoveAll(filepath.Join(dir, profileStage)),
		os.RemoveAll(filepath.Join(dir, profileBackup)),
		os.RemoveAll(filepath.Join(dir, profileAbsent)),
		os.RemoveAll(filepath.Join(dir, profileDiscard)),
	)
}

// Recover restores a replacement interrupted before the installed record was committed.
func (e *Editor) Recover(ctx context.Context) (bool, error) {
	hasPending, err := exists(pendingPath(e.DataDir))
	if err != nil || !hasPending {
		return false, err
	}
	lock, err := update.Lock(e.DataDir)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(ctx, restoreTimeout)
	defer cancel()
	return e.recoverUpdate(ctx)
}

func readPending(dataDir string) (pendingUpdate, error) {
	var pending pendingUpdate
	raw, err := os.ReadFile(pendingPath(dataDir))
	if err != nil {
		return pending, err
	}
	err = json.Unmarshal(raw, &pending)
	return pending, err
}

func (p pendingUpdate) committed(current record) bool {
	return current.Version == p.Target && current.Commit == p.Commit && current != p.Previous
}

func (e *Editor) recoverUpdate(ctx context.Context) (bool, error) {
	pending, err := readPending(e.DataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := readRecord(Dir(e.DataDir))
	if err != nil {
		return false, err
	}
	if pending.committed(current) {
		return false, e.clearPending()
	}
	if current != pending.Previous {
		return false, errors.New("the installed VS Code record changed during the update")
	}
	if err := e.restoreDefinition(ctx, pending); err != nil {
		return false, err
	}
	if err := e.restoreProfile(); err != nil {
		return false, err
	}
	// The old files and definition are back. A broken old service must not
	// hold the transaction open and prevent repair or a later update.
	if err := e.clearPending(); err != nil {
		if Switching(e.DataDir) {
			return false, err
		}
		e.say("warning: %v", err)
	}
	if pending.WasActive {
		if err := e.restartReplacement(ctx); err != nil {
			return true, err
		}
		return true, e.openAt(ctx, current.Socket, false)
	}
	return true, nil
}

// Restore the on-disk unit before exposing the original profile. After a reboot
// the only definition that can then use the original profile is the previous one.
func (e *Editor) restoreDefinition(ctx context.Context, pending pendingUpdate) error {
	_, hasUnit, err := e.readUnit()
	if err != nil {
		return err
	}
	if hasUnit {
		if err := e.stopForRestore(ctx); err != nil {
			return err
		}
	}
	if len(pending.PreviousUnit) == 0 {
		if err := os.Remove(e.unitPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else if err := writeFile(e.unitPath(), pending.PreviousUnit, 0o644); err != nil {
		return err
	}
	if !e.mac() {
		return e.manager().DaemonReload(ctx)
	}
	return nil
}
