package install

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/store"
)

// maxRewritten is the largest file in which paths are looked for: those that name them are small.
const maxRewritten = 1 << 20

// notCopied are the files of the data folder that are only of a running daemon, that are made anew by
// what uses them, or that are taken over later (the ledger).
var notCopied = []string{"run", "update", "daemon.json", "token", "processes.json", "elsewhere.json", manifestName,
	"tasks/engine", "tasks/mcp"}

// userContent holds what sessions and agents wrote, which is copied as it is.
var userContent = []string{"chat-results", "photos", "tasks/boards", "browser"}

type pathChange struct {
	from *regexp.Regexp
	to   string
}

type pathChanges []pathChange

func (c pathChanges) replace(text string) string {
	for _, change := range c {
		text = change.from.ReplaceAllString(text, strings.ReplaceAll(change.to, "$", "$$")+"${1}")
	}
	return text
}

// paths are the absolute paths of the old install, as they may stand in files, and what they become.
func (v *move) paths() pathChanges {
	old, p := v.old, v.p
	pairs := [][2]string{{old.data, p.data}, {old.configDir, p.configDir}, {old.program, p.program}}
	if dir := v.h.Env["XDG_RUNTIME_DIR"]; dir != "" {
		pairs = append(pairs, [2]string{filepath.Join(dir, legacy.Name), filepath.Join(dir, appName)},
			[2]string{filepath.Join(dir, legacy.Name+"-editor"), filepath.Join(dir, appName+"-editor")})
	}
	for _, pair := range slices.Clone(pairs) {
		if rest, ok := strings.CutPrefix(pair[0], v.h.Home+"/"); ok {
			to, _ := strings.CutPrefix(pair[1], v.h.Home+"/")
			pairs = append(pairs, [2]string{"~/" + rest, "~/" + to}, [2]string{"$HOME/" + rest, "$HOME/" + to})
		}
	}
	var out pathChanges
	for _, pair := range pairs {
		out = append(out, pathChange{regexp.MustCompile(regexp.QuoteMeta(pair[0]) + `($|[^A-Za-z0-9_.-])`), pair[1]})
	}
	return out
}

// copy takes the configuration and the data to the new folders, and corrects the paths in them.
func (v *move) copy() error {
	changes := v.paths()
	all := func(string) bool { return true }
	if err := copyTree(v.old.configDir, v.p.configDir, func(string) bool { return false }, changes, all); err != nil {
		return err
	}
	skip := func(rel string) bool {
		return slices.Contains(notCopied, rel) || strings.HasPrefix(rel, "ledger.db")
	}
	names := func(rel string) bool {
		if slices.ContainsFunc(userContent, func(dir string) bool { return strings.HasPrefix(rel, dir+"/") }) {
			return false
		}
		return rel == "browser-host" || slices.Contains([]string{".json", ".yaml", ".yml", ".toml"}, filepath.Ext(rel))
	}
	return copyTree(v.old.data, v.p.data, skip, changes, names)
}

// copyTree copies the folder from, if it is there. rewrite says of which files the paths are corrected.
func copyTree(from, to string, skip func(rel string) bool, changes pathChanges, rewrite func(rel string) bool) error {
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); rel != "." && skip(rel) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return copyEntry(path, filepath.Join(to, filepath.FromSlash(rel)), rel, entry, changes, rewrite(rel))
	})
}

func copyEntry(path, target, rel string, entry fs.DirEntry, changes pathChanges, rewrite bool) error {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	switch {
	case entry.IsDir():
		if err := os.MkdirAll(target, 0o700); err != nil {
			return err
		}
		return os.Chmod(target, info.Mode().Perm()|0o200)
	case entry.Type()&fs.ModeSymlink != 0:
		link, err := os.Readlink(path)
		if err != nil {
			return err
		}
		return os.Symlink(changes.replace(link), target)
	case !entry.Type().IsRegular():
		return nil // a socket or a pipe of what ran
	case !rewrite || info.Size() > maxRewritten:
		return copyWithMode(path, target, info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.IndexByte(raw, 0) >= 0 {
		return copyWithMode(path, target, info.Mode().Perm())
	}
	text := changes.replace(string(raw))
	if rel == "browser-host" {
		text = strings.Replace(text, legacy.HostSuffix, "."+appName+".localhost", 1)
	}
	return writeFile(target, []byte(text), info.Mode().Perm())
}

func copyWithMode(from, to string, mode fs.FileMode) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}

// copyLedger takes the ledger of the stopped daemon over the empty one of the trial, and notes that
// recovery has its sessions to reopen.
func (v *move) copyLedger(ctx context.Context) error {
	made, err := filepath.Glob(filepath.Join(globLiteral(v.p.data), ledgerName+"*"))
	if err != nil {
		return err
	}
	for _, path := range made {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	found := false
	for _, suffix := range []string{"", "-wal", "-journal"} {
		err := copyWithMode(filepath.Join(v.old.data, ledgerName+suffix), filepath.Join(v.p.data, ledgerName+suffix), 0o600)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		found = found || suffix == "" && err == nil
	}
	if !found {
		return nil
	}
	ledger, err := store.Open(filepath.Join(v.p.data, ledgerName))
	if err != nil {
		return err
	}
	return errors.Join(ledger.Moved(ctx, time.Now(), legacy.Prefix, appName+"-"), ledger.Close())
}

func globLiteral(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}
