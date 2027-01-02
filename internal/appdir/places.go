package appdir

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"

	"github.com/engeloded/sessionbay/internal/service"
)

const (
	// TmuxEnv overrides the folder of the tmux socket, and AddrEnv the daemon's address.
	TmuxEnv = "SESSIONBAY_TMUX_DIR"
	AddrEnv = "SESSIONBAY_ADDR"

	// PointerFile is in the usual data folder and names the folders of an install that chose
	// others. It outlives the unit, so that what an uninstall kept is found again.
	PointerFile = "elsewhere.json"
)

// folderVariables are those the pointer keeps.
var folderVariables = []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", ConfigEnv, DataEnv, TmuxEnv}

// Places is where an install keeps its files.
type Places struct {
	Data, ConfigDir, Config string
	// TmuxDir and Addr are empty where nothing names them.
	TmuxDir, Addr string
	// Set are the variables that name something else than the default.
	Set map[string]string
}

// UnitFile is what starts the daemon in this home.
func UnitFile(home string) string { return UnitFileOn(runtime.GOOS, home) }

// UnitFileOn is UnitFile of a system: a systemd unit, on macOS a launchd property list.
func UnitFileOn(goos, home string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", service.AgentFile)
	}
	return filepath.Join(home, ".config", "systemd", "user", service.DaemonName)
}

func pointer(home string) string {
	return filepath.Join(home, ".local", "share", appName, PointerFile)
}

// Find is the one lookup of the folders, for the daemon, the command line, the hooks and the
// installer. A variable that getenv lacks is taken from the unit of the install, and without
// one from the pointer: a login, a hook or a later purge often runs in a shell that does not
// have what the install was made with.
func Find(home string, getenv func(string) string) (Places, error) {
	return FindOn(runtime.GOOS, home, getenv)
}

// FindOn is Find of a system.
func FindOn(goos, home string, getenv func(string) string) (Places, error) {
	kept, err := remembered(goos, home)
	if err != nil {
		return Places{}, err
	}
	p := Places{Set: map[string]string{}}
	get := func(name string) string { return cmp.Or(getenv(name), kept[name]) }
	var failed error
	// folder is the variable's value. A relative one of the XDG standard does not count, as
	// that standard says.
	folder := func(name, fallback string, relative bool) string {
		value := get(name)
		if value == "" || !relative && !filepath.IsAbs(value) {
			return fallback
		}
		abs, err := filepath.Abs(value)
		failed = errors.Join(failed, err)
		if abs != fallback {
			p.Set[name] = abs
		}
		return abs
	}
	configBase := folder("XDG_CONFIG_HOME", filepath.Join(home, ".config"), false)
	dataBase := folder("XDG_DATA_HOME", filepath.Join(home, ".local", "share"), false)
	p.ConfigDir = filepath.Join(configBase, appName)
	p.Config = folder(ConfigEnv, filepath.Join(p.ConfigDir, "config.yaml"), true)
	p.Data = folder(DataEnv, filepath.Join(dataBase, appName), true)
	socketDir := ""
	if goos == "darwin" {
		// There is no runtime folder, and what is in the temporary ones gets cleaned away.
		socketDir = filepath.Join(p.Data, "run")
	} else if dir := getenv("XDG_RUNTIME_DIR"); dir != "" {
		socketDir = filepath.Join(dir, appName)
	}
	p.TmuxDir = folder(TmuxEnv, socketDir, true)
	p.Addr = get(AddrEnv)
	return p, failed
}

// remembered are the variables that the unit sets, over those of the pointer.
func remembered(goos, home string) (map[string]string, error) {
	kept := map[string]string{}
	raw, err := os.ReadFile(pointer(home))
	if err == nil {
		err = json.Unmarshal(raw, &kept)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("appdir: %s: %w", pointer(home), err)
	}
	unit, err := os.ReadFile(UnitFileOn(goos, home))
	if errors.Is(err, fs.ErrNotExist) {
		return kept, nil
	}
	if err != nil {
		return nil, fmt.Errorf("appdir: %w", err)
	}
	return service.Environment(unit), nil // all that is not the default is in there
}

// Remember writes the pointer to the folders of p, or removes it when they are the usual ones.
func (p Places) Remember(home string) error {
	folders := map[string]string{}
	for _, name := range folderVariables {
		if value := p.Set[name]; value != "" {
			folders[name] = value
		}
	}
	if len(folders) == 0 {
		return Forget(home)
	}
	old := map[string]string{}
	if raw, err := os.ReadFile(pointer(home)); err == nil && json.Unmarshal(raw, &old) == nil && maps.Equal(old, folders) {
		return nil
	}
	if err := Prepare(filepath.Dir(pointer(home))); err != nil {
		return err
	}
	return writeJSON(pointer(home), folders)
}

// Forget removes the pointer.
func Forget(home string) error {
	if err := os.Remove(pointer(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("appdir: %w", err)
	}
	return nil
}

// find is Find for this process.
func find() (Places, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Places{}, fmt.Errorf("appdir: %w", err)
	}
	return Find(home, os.Getenv)
}

// DataDir is the folder of the app's data. It need not exist.
func DataDir() (string, error) {
	if dir := os.Getenv(DataEnv); dir != "" {
		return filepath.Abs(dir)
	}
	p, err := find()
	return p.Data, err
}

// ConfigFile is the configuration's path. It need not exist. named says that it was chosen, so
// that its absence is a mistake.
func ConfigFile() (path string, named bool, err error) {
	if path := os.Getenv(ConfigEnv); path != "" {
		path, err := filepath.Abs(path)
		return path, true, err
	}
	p, err := find()
	return p.Config, p.Set[ConfigEnv] != "", err
}

// TmuxDir is the folder of the tmux socket, "" where nothing names one.
func TmuxDir() (string, error) {
	if dir := os.Getenv(TmuxEnv); dir != "" {
		return dir, nil
	}
	p, err := find()
	return p.TmuxDir, err
}
