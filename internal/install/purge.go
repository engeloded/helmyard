package install

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/update"
)

var (
	// dataEntries are all that SessionBay makes in its data folder, beside the folders in which only a part is its own.
	dataEntries = []string{
		"ledger.db", "ledger.db-wal", "ledger.db-shm", "ledger.db-journal", "ledger.db.lock",
		"token", "browser-host", "draft-key", "server-id", remote.RecordFile, remote.UndoFile, remote.TunnelFolder, "daemon.json", "hooks.json", "attention.json", "webpush.json", "jira-cache.json", "setup.json", "setup-open.json", "processes.json",
		claudemod.Folder, "markers", "exits", "photos", "context-limits.json", "builtin-commands.json", "builtin-commands.json.home", "pulls-cache.json", "chat-results", "editor", "servers", update.FolderName, manifestName, appdir.PointerFile,
	}
	// temporaryEntries begin the names of files that a write which was cut off leaves.
	temporaryEntries = []string{
		"ledger.db" + store.BackupMark, // the copies made before an upgrade, whole ones too
		".token-", ".browser-host-", ".draft-key-", ".server-id-", ".daemon.json-", ".hooks.json-", ".attention.json-", ".webpush-", ".jira-cache-", "jira-cache-", ".pulls-cache-", ".context-limits.json-", ".builtin-commands.json-", ".setup.json-", ".setup-open.json-", "processes.json.tmp",
		remote.TemporaryPrefix, "." + manifestName + "-", "." + appdir.PointerFile + "-",
	}
	// browserEntries are what Browser keeps in its folder: Chromium, and the profiles with their logins.
	browserEntries = []string{"runtime", "profiles"}
	// configEntries are the configuration and the token that the documentation puts beside it.
	configEntries = []string{"config.yaml", "jira-token"}
)

// purgeFolder is a folder of which --purge deletes what is SessionBay's.
type purgeFolder struct {
	// path is what the settings say, and real where it is once links are followed.
	path, real string
	names      []string
	temporary  []string
	// parts are the folders in this one that are a purgeFolder of their own.
	parts []string
}

func newPurgeFolder(path string, names, temporary []string) (purgeFolder, error) {
	real, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		real, err = path, nil
	}
	return purgeFolder{path: path, real: real, names: names, temporary: temporary}, err
}

// entries are the names in the folder, those of SessionBay and the others.
func (f purgeFolder) entries() (own, others []string, err error) {
	entries, err := os.ReadDir(f.real)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if slices.Contains(f.names, name) || slices.ContainsFunc(f.temporary, func(t string) bool { return strings.HasPrefix(name, t) }) {
			own = append(own, name)
		} else if !slices.Contains(f.parts, name) {
			others = append(others, name)
		}
	}
	return own, others, nil
}

// purge is what the user agreed to delete.
type purge struct {
	folders []purgeFolder
	file    string // a configuration elsewhere, "" for none
	// linked are the targets of entries that are links. They can be anybody's, so only the link
	// goes and the target is named.
	linked []string
	// boards are where the boards of SessionBay Tasks are, which only the deleted settings say.
	boards []tasks.Place
}

// purgePart is a folder in one of SessionBay's in which only some things are its own. Its name is a
// plain word, and the folder around it can be one that the user shares with other things.
type purgePart struct {
	name string
	own  func(folder string) ([]string, error)
}

func only(names []string) func(string) ([]string, error) {
	return func(string) ([]string, error) { return names, nil }
}

// in is the part in that folder, nil without one. A link is not followed.
func (part purgePart) in(parent string) (*purgeFolder, error) {
	path := filepath.Join(parent, part.name)
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		return nil, nil
	}
	names, err := part.own(path)
	return &purgeFolder{path: path, real: path, names: names}, err
}

// confirmPurge shows what --purge deletes and has the user type the word.
func (h *Host) confirmPurge(p paths, peers peerKeys) (*purge, error) {
	out := &purge{}
	add := func(path string, names, temporary []string, parts ...purgePart) error {
		folder, err := newPurgeFolder(path, names, temporary)
		if err != nil {
			return err
		}
		for _, part := range parts {
			inner, err := part.in(folder.real)
			if err != nil {
				return err
			}
			if inner == nil {
				out.link(filepath.Join(folder.real, part.name)) // it can hold logins all the same
			} else {
				// First, so that the folder around it can be empty after it.
				folder.parts = append(folder.parts, part.name)
				out.folders = append(out.folders, *inner)
			}
		}
		out.folders = append(out.folders, folder)
		return nil
	}
	inTasks := filepath.Base(tasks.Dir(p.data)) // it has the same name in both
	data := dataEntries
	if h.mac() {
		// There the data folder also holds the daemon's log and the tmux socket.
		data = append(slices.Clone(dataEntries), logName, "run")
	}
	if err := add(p.data, data, temporaryEntries, purgePart{inTasks, only(tasks.Folders)}, purgePart{"browser", only(browserEntries)}, purgePart{"names", agentname.Files}); err != nil {
		return nil, err
	}
	names, base := slices.Clone(configEntries), "config.yaml"
	if filepath.Dir(p.config) == p.configDir {
		base = filepath.Base(p.config)
		names = append(names, base)
	} else {
		out.file = p.config // a file of the user's own choice: not its folder
	}
	// The page makes backups, and a save that was cut off leaves a file with a dot.
	temporary := []string{base + config.BackupInfix, "." + base + "-", "." + base + config.BackupInfix}
	if err := add(p.configDir, names, temporary, purgePart{inTasks, tasks.SettingsFiles}); err != nil {
		return nil, err
	}
	boards, err := tasks.Places(filepath.Join(p.configDir, inTasks))
	if err != nil {
		return nil, err
	}
	out.boards = boards
	h.say("--purge deletes:")
	for _, folder := range out.folders {
		if err := h.showFolder(out, folder); err != nil {
			return nil, err
		}
	}
	if out.file != "" {
		h.say("  %s, with its backups", out.file)
		out.link(out.file)
	}
	h.sayBoards("The boards stay, but only the deleted settings say where they are. Note it down:", out.boards)
	peers.show(h)
	fmt.Fprint(h.Out, `Type "delete" to go on: `)
	if word, err := h.line(); err != nil || word != "delete" {
		return nil, errors.New("cancelled, nothing was changed")
	}
	return out, nil
}

func (h *Host) sayBoards(head string, boards []tasks.Place) {
	if len(boards) == 0 {
		return
	}
	h.say("%s", head)
	for _, b := range boards {
		what := "the ticket folder"
		if b.Database {
			what = "the database"
		}
		h.say("  %s: %s %s", b.Project, what, b.Board)
		if b.Publish != "" {
			h.say("    published to %s", b.Publish)
		}
	}
}

func (h *Host) showFolder(all *purge, folder purgeFolder) error {
	for _, path := range []string{folder.path, folder.real} {
		if h.inside(path) {
			return fmt.Errorf("refusing to delete %s: it holds your home", path)
		}
	}
	own, others, err := folder.entries()
	if err != nil {
		return err
	}
	if len(own)+len(others) == 0 {
		return nil
	}
	at := folder.real
	if folder.real != folder.path {
		at += " (linked from " + folder.path + ")"
	}
	h.say("  in %s: %s", at, cmp.Or(strings.Join(own, ", "), "nothing"))
	if len(others) > 0 {
		h.say("    not SessionBay's, so it stays: %s", strings.Join(others, ", "))
	}
	for _, name := range own {
		all.link(filepath.Join(folder.real, name))
	}
	return nil
}

// inside reports that the home is dir or lies in it.
func (h *Host) inside(dir string) bool {
	homes := []string{h.Home}
	if real, err := filepath.EvalSymlinks(h.Home); err == nil {
		homes = append(homes, real)
	}
	return slices.ContainsFunc(homes, func(home string) bool {
		rel, err := filepath.Rel(dir, home)
		return err != nil || rel != ".." && !strings.HasPrefix(rel, "../")
	})
}

// link notes the target when path is a link.
func (d *purge) link(path string) {
	if info, err := os.Lstat(path); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		d.linked = append(d.linked, target)
	}
}

// delete removes what is SessionBay's, except the manifest: with it an uninstall that is cut off
// can be run again.
func (d *purge) delete() error {
	for _, folder := range d.folders {
		own, _, err := folder.entries()
		if err != nil {
			return err
		}
		for _, name := range own {
			if name == manifestName {
				continue
			}
			if err := os.RemoveAll(filepath.Join(folder.real, name)); err != nil {
				return err
			}
		}
	}
	if d.file == "" {
		return nil
	}
	backups, err := config.Backups(d.file)
	if err != nil {
		return err
	}
	for _, path := range append(backups, d.file) {
		if err := removeFile(path); err != nil {
			return err
		}
	}
	return nil
}

// finish removes the folders that are empty now, with the links to them, and says what is left.
func (d *purge) finish(h *Host) error {
	if err := appdir.Forget(h.Home); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(h.Home, ".local", "share", appName)) // held the pointer; only an empty folder goes
	for _, folder := range d.folders {
		_ = os.Remove(folder.real) // only an empty folder goes
		if _, err := os.Lstat(folder.real); errors.Is(err, fs.ErrNotExist) && folder.real != folder.path {
			if info, err := os.Lstat(folder.path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
				if err := os.Remove(folder.path); err != nil {
					return err
				}
			}
		}
		own, others, err := folder.entries()
		if err != nil {
			return err
		}
		for _, name := range append(own, others...) {
			h.say("left: %s", filepath.Join(folder.real, name))
		}
	}
	for _, target := range d.linked {
		if _, err := os.Lstat(target); err == nil {
			h.say("left: %s, which was linked to: delete it yourself if it is no longer needed", target)
		}
	}
	h.sayBoards("Where the boards are, which the deleted settings said:", d.boards)
	return nil
}

// removeFile removes a file that need not be there.
func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
