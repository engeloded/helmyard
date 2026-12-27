package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// restoring is the name, after BackupMark, of a copy on its way back.
const restoring = "restoring" + unfinished

// GoBack undoes what a newer program's upgrade did to the database, when this program could no
// longer open it: the copy made before that upgrade takes its place, and the newer database is kept
// as a copy of its own. A database that this program knows stays as it is. The upgrade must have
// been made after since, so that no old copy comes back. No daemon may run.
func GoBack(path string, since time.Time) (changed bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	lock, err := lockFile(path + ".lock")
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {"busy_timeout(5000)"}}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return false, fmt.Errorf("store: open database: %w", err)
	}
	var version int
	err = db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&version)
	if err != nil || version <= len(migrations) {
		return false, errors.Join(err, db.Close())
	}
	from, err := copyBefore(path, since)
	if err != nil {
		return false, errors.Join(err, db.Close())
	}
	// What only the newer program wrote. The way back must not depend on it.
	if err := (&Store{db: db, path: path, clock: time.Now}).backup(version); err != nil {
		log.Printf("store: the newer database is not kept: %v", err)
	}
	if err := db.Close(); err != nil {
		return false, err
	}
	return true, putBack(from, path)
}

// copyBefore is the newest copy, made after since, of a version that this program knows.
func copyBefore(path string, since time.Time) (string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	found, best := "", ""
	for _, e := range entries {
		name, ours := strings.CutPrefix(e.Name(), filepath.Base(path)+BackupMark)
		m := backupName.FindStringSubmatch(name)
		if !ours || m == nil {
			continue
		}
		version, err := strconv.Atoi(m[1])
		_, at, _ := strings.Cut(name, "-")
		if err == nil && version <= len(migrations) && at >= since.UTC().Format(backupTime) && at > best {
			found, best = filepath.Join(filepath.Dir(path), e.Name()), at
		}
	}
	if found == "" {
		return "", errors.New("store: there is no copy of the database from before the upgrade")
	}
	return found, nil
}

// putBack puts a copy of the file from in the place of the database.
func putBack(from, path string) (err error) {
	part := path + BackupMark + restoring
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return errors.Join(err, os.Remove(part))
	}
	// These belong to the newer database, and SQLite would apply them to the copy.
	for _, rest := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + rest); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Rename(part, path)
}
