package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/store"
)

// manifest is install.json: what the installer wrote. It is saved before each change, so
// that an install that was cut off can be run again or taken out.
type manifest struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Files are the hashes of what was written, and Before those of what it replaced.
	Files  map[string]string `json:"files"`
	Before map[string]string `json:"before,omitempty"`
	// Linger is true when the installer turned it on.
	Linger  bool       `json:"linger"`
	Answers answers    `json:"answers"`
	Hooks   []hookFile `json:"hooks,omitempty"`
	// Dirs are the folders that the installer made.
	Dirs []string `json:"dirs,omitempty"`
}

type answers struct {
	VSCode  *bool `json:"vscode,omitempty"`
	Service *bool `json:"service,omitempty"`
	// Services are the answers by program, where more than one home is in the manifest.
	Services map[string]bool `json:"services,omitempty"`
}

type hookFile struct {
	Harness store.Harness `json:"harness"`
	Path    string        `json:"path"`
	Created bool          `json:"created"`
}

// readManifest returns nil where there is none.
func readManifest(path string) (*manifest, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	m := &manifest{}
	if err == nil {
		err = json.Unmarshal(raw, m)
	}
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	return m, nil
}

// save writes the manifest when it changed.
func (m *manifest) save(path string) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, raw) {
		return nil
	}
	return writeFile(path, raw, 0o600)
}

// writeFile replaces the file in one step.
func writeFile(path string, content []byte, mode fs.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Chmod(mode), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func hash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// present reads a file that the installer may write. A link or a folder is refused.
func present(path string) (content []byte, exists bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s is a link or no regular file: move it away", path)
	}
	content, err = os.ReadFile(path)
	return content, true, err
}

// owns reports that the installer wrote what has this hash at path.
func (m *manifest) owns(path, sum string) bool {
	return m != nil && sum != "" && (m.Files[path] == sum || m.Before[path] == sum)
}

// programPath is where the program is in a home.
var programPath = filepath.Join("/", ".local", "bin", appName)

// other is the program in another home that this manifest lists too, "" without one. One that is gone, as
// after a move of the home, or that is this one by another name, does not count.
func (m *manifest) other(p paths) (program string, err error) {
	for _, file := range slices.Sorted(maps.Keys(m.Files)) {
		if file == p.program || !strings.HasSuffix(file, programPath) {
			continue
		}
		there, err := os.Stat(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if here, hereErr := os.Stat(p.program); err != nil || hereErr != nil || !os.SameFile(here, there) {
			return file, err
		}
	}
	return "", nil
}

// foreign is the program in another home that the data folder belongs to, "" without one. A test gets such a
// folder that has a HOME of its own in a shell with the SESSIONBAY_DATA_DIR of a session. The usual folder of
// this home is its own, also in a copy of a home, unless the other home is set up to use it.
func (h *Host) foreign(m *manifest, p paths) string {
	if m == nil {
		return ""
	}
	program, err := m.other(p)
	if program == "" || p.data != filepath.Join(h.Home, ".local", "share", appName) {
		return program
	}
	if err != nil {
		return ""
	}
	at, err := appdir.FindOn(h.OS, strings.TrimSuffix(program, programPath), func(string) string { return "" })
	if err != nil || at.Data != p.data {
		return ""
	}
	return program
}

// notYours refuses the data folder of the SessionBay at program.
func (h *Host) notYours(command, program string, p paths) error {
	return fmt.Errorf("the data in %s belongs to the SessionBay at %s, and your home is %s, so nothing was changed. "+
		"Check HOME and %s. If you do mean that data: sessionbay %s --other-home", p.data, program, h.Home, appdir.DataEnv, command)
}

// service is the earlier answer about the service, of this home where several are in the manifest.
func (m *manifest) service(p paths) *bool {
	if answer, ok := m.Answers.Services[p.program]; ok {
		return &answer
	}
	return m.Answers.Service
}

// answerService notes the answer, and keeps that of another home in the manifest.
func (m *manifest) answerService(p paths, service bool) {
	if other, _ := m.other(p); other == "" {
		m.Answers.Services = nil
	} else {
		if m.Answers.Services == nil {
			m.Answers.Services = map[string]bool{other: choose(nil, m.Answers.Service, true)}
		}
		m.Answers.Services[p.program] = service
	}
	m.Answers.Service = &service
}

// leaveTo takes out what was this home's, so that the SessionBay at program can still be updated and
// uninstalled.
func (m *manifest) leaveTo(program string, p paths) {
	for _, file := range []string{p.program, p.previous, p.unit} {
		delete(m.Files, file)
		delete(m.Before, file)
	}
	m.Hooks = slices.DeleteFunc(m.Hooks, func(f hookFile) bool { return !runs(f.Path, program) })
	if answer, ok := m.Answers.Services[program]; ok {
		m.Answers.Service = &answer
	}
	m.Answers.Services = nil
}

// runs reports that the agents' settings in the file name the program, as its hooks do.
func runs(file, program string) bool {
	content, err := os.ReadFile(file)
	return err == nil && bytes.Contains(content, []byte(program))
}

// free refuses a file at path that is neither the installer's nor already what it would be.
func (m *manifest) free(path string, content []byte) error {
	old, exists, err := present(path)
	if err != nil || !exists || bytes.Equal(old, content) || m.owns(path, hash(old)) {
		return err
	}
	return fmt.Errorf("%s is not of this installer, or was changed by hand: move it away", path)
}

// missing are the folders up to dir that do not exist, the highest first.
func missing(dir string) []string {
	var dirs []string
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		dirs = append(dirs, dir)
	}
	slices.Reverse(dirs)
	return dirs
}

// note records folders that are about to be made.
func (m *manifest) note(dirs []string) {
	for _, dir := range dirs {
		if !slices.Contains(m.Dirs, dir) {
			m.Dirs = append(m.Dirs, dir)
		}
	}
}

// put writes one file of the installer, noting it first.
func (m *manifest) put(manifestPath, path string, content []byte, mode fs.FileMode) error {
	if err := m.free(path, content); err != nil {
		return err
	}
	old, exists, err := present(path)
	if err != nil {
		return err
	}
	same := exists && bytes.Equal(old, content)
	if exists && !same {
		m.Before[path] = hash(old)
	}
	m.Files[path] = hash(content)
	m.note(missing(filepath.Dir(path)))
	if err := m.save(manifestPath); err != nil {
		return err
	}
	if same {
		return os.Chmod(path, mode)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFile(path, content, mode)
}
