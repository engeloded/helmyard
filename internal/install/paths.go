// Package install puts the app into the user's home, upgrades it and takes it out again.
//
// It reads no environment: the home, the few variables that decide folders and the way to
// run commands are the caller's, so that a test cannot reach the user's own.
package install

import (
	"cmp"
	"maps"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/config"
)

const (
	appName      = "sessionbay"
	defaultAddr  = config.DefaultListen
	manifestName = "install.json"
	logName      = appdir.LogFile
	// sessionEnv is set in everything that runs in one of the app's sessions.
	sessionEnv = "SESSIONBAY_SESSION_ID"
)

// Variables are those that the installer wants of the environment.
var Variables = []string{
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "SESSIONBAY_CONFIG", "SESSIONBAY_DATA_DIR",
	"SESSIONBAY_TMUX_DIR", "SESSIONBAY_ADDR", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "PATH", "SHELL", "LANG",
	"LC_ALL", "LC_CTYPE", sessionEnv,
}

// paths is where everything is.
type paths struct {
	program, previous, unit string
	data, config, configDir string
	socket, addr            string
	places                  appdir.Places
	// unitEnv is what the unit has to set, being not the default.
	unitEnv map[string]string
}

// log is where launchd writes what the daemon prints.
func (p paths) log() string { return filepath.Join(p.data, logName) }

func (p paths) manifest() string { return filepath.Join(p.data, manifestName) }

// DataDir is the data folder of an install in this home, also from a shell that lacks the
// variables it was made with.
func DataDir(home string, env map[string]string) (string, error) {
	p, err := resolve(runtime.GOOS, home, env)
	return p.data, err
}

// resolve finds the folders as the daemon and the command line do, so that an upgrade from
// another shell keeps them.
func resolve(goos, home string, env map[string]string) (paths, error) {
	program := filepath.Join(home, ".local", "bin", appName)
	at, err := appdir.FindOn(goos, home, func(name string) string { return env[name] })
	inFile := configured(at.Config, home)
	p := paths{
		program: program, previous: program + ".previous", unit: appdir.UnitFileOn(goos, home),
		data: at.Data, config: at.Config, configDir: at.ConfigDir,
		addr: cmp.Or(at.Addr, inFile), places: at, unitEnv: map[string]string{},
	}
	maps.Copy(p.unitEnv, at.Set)
	if at.Addr != "" && at.Addr != inFile {
		p.unitEnv[appdir.AddrEnv] = at.Addr
	}
	if at.TmuxDir != "" {
		p.socket = filepath.Join(at.TmuxDir, "tmux.sock")
	}
	return p, err
}

// namesAddress says that the configuration has an address of its own, or cannot be read.
func namesAddress(path, home string) bool {
	c, err := config.Load(path, home)
	return err != nil || slices.Contains(c.Given, "listen")
}

// configured is the address that the configuration names. A file that is refused is the daemon's
// to complain about.
func configured(path, home string) string {
	c, err := config.Load(path, home)
	if err != nil {
		return defaultAddr
	}
	return c.Listen
}
