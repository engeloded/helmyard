package store

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	// BackupMark follows the database's name in that of a copy made before an upgrade. After it
	// come the schema version of the copy and the time, as in
	// ledger.db.backup-v3-20260102T030405.000000000Z.
	BackupMark = ".backup-"
	// unfinished ends the name of a copy that is not whole yet.
	unfinished = ".part"
	// backupTime has a fixed width, so names of one version sort by age.
	backupTime = "20060102T150405.000000000Z"
)

// backup copies the database as it is before an upgrade from that version. It is one file, with
// what the write-ahead log holds. An update that fails goes back by itself (GoBack). To do it by hand, the daemon is stopped, the copy takes the place of
// the database, its -wal and -shm files are removed, and the older program is started.
func (s *Store) backup(version int) error {
	path := fmt.Sprintf("%s%sv%d-%s", s.path, BackupMark, version, s.now().Format(backupTime))
	if err := s.copyTo(path); err != nil {
		return fmt.Errorf("store: nothing was upgraded, since the database could not be copied first: %w", err)
	}
	s.pruneBackups()
	return nil
}

func (s *Store) copyTo(path string) (err error) {
	part := path + unfinished
	// Created here, since SQLite would make it readable to others. It takes an empty file.
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Remove(part)
		}
	}()
	if _, err := s.db.Exec(`VACUUM INTO ?`, part); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return os.Rename(part, path)
}

// backupName is what follows the mark in the name of a whole copy: its version and time.
var backupName = regexp.MustCompile(`^v(\d+)-\d{8}T\d{6}\.\d{9}Z$`)

// pruneBackups keeps the newest copy of each version, so that an upgrade that fails again and again
// never pushes out an older version's. It also removes what a power loss left unfinished. The new
// copy is there by now, so a file that cannot be removed is only logged.
func (s *Store) pruneBackups() {
	folder, prefix := filepath.Dir(s.path), filepath.Base(s.path)+BackupMark
	entries, err := os.ReadDir(folder)
	if err != nil {
		log.Printf("store: old backups: %v", err)
		return
	}
	kept := map[string]bool{}
	for _, e := range slices.Backward(entries) { // sorted by name, so the newest of a version is first
		name, ours := strings.CutPrefix(e.Name(), prefix)
		whole, part := strings.CutSuffix(name, unfinished)
		m := backupName.FindStringSubmatch(whole)
		if !ours || m == nil {
			continue
		}
		if !part && !kept[m[1]] {
			kept[m[1]] = true
			continue
		}
		if err := os.Remove(filepath.Join(folder, e.Name())); err != nil {
			log.Printf("store: old backups: %v", err)
		}
	}
}
