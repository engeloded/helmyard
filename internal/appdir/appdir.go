// Package appdir knows where the app keeps its files, and the small ones among them that
// the daemon writes for others: the token, its address and the folders the hooks report.
//
// The data folder is private, and everything in it is written for the user alone.
package appdir

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
)

const (
	// DataEnv and ConfigEnv override where the data and the configuration are.
	DataEnv   = "SESSIONBAY_DATA_DIR"
	ConfigEnv = "SESSIONBAY_CONFIG"

	appName    = "sessionbay"
	tokenFile  = "token"
	infoFile   = "daemon.json"
	hooksFile  = "hooks.json"
	hostFile   = "browser-host"
	draftFile  = "draft-key"
	serverFile = "server-id"
	tokenBytes = 32
	hostBytes  = 16
	idBytes    = 16
	hostSuffix = ".sessionbay.localhost"
)

var browserHost = regexp.MustCompile(`^[0-9a-f]{32}\.sessionbay\.localhost$`)

// Prepare creates the data folder, or makes it private again.
func Prepare(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("appdir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("appdir: make the data folder private: %w", err)
	}
	return nil
}

// NewToken makes the token of the API and returns it. Each start of the daemon makes one, so
// that a token that ever reached another program is soon worth nothing. Only the one daemon
// may call it.
func NewToken(dir string) (string, error) {
	random := make([]byte, tokenBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("appdir: token: %w", err)
	}
	token := hex.EncodeToString(random)
	return token, write(filepath.Join(dir, tokenFile), []byte(token))
}

// ReadToken returns the token that the daemon made, for those that call its API.
func ReadToken(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, tokenFile))
	if err != nil {
		return "", fmt.Errorf("appdir: token: %w", err)
	}
	if decoded, err := hex.DecodeString(string(raw)); err != nil || len(decoded) != tokenBytes {
		return "", errors.New("appdir: the token file holds no token")
	}
	return string(raw), nil
}

// BrowserHost returns the name under which browsers reach this install, and makes it at the
// first start. Browsers resolve every name below localhost to this machine by themselves, and
// send a login to all ports of its host. So the name is random and secret: a program on another
// port cannot lead a browser to itself under a name that it does not know. It stays, or every
// restart would end the logins. Only the one daemon may call it.
func BrowserHost(dir string) (string, error) {
	path := filepath.Join(dir, hostFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		if !browserHost.Match(raw) {
			return "", fmt.Errorf("appdir: %s holds no name for browsers: remove it to get a new one, which ends all browser logins", path)
		}
		return string(raw), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("appdir: %w", err)
	}
	random := make([]byte, hostBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("appdir: name for browsers: %w", err)
	}
	host := hex.EncodeToString(random) + hostSuffix
	return host, write(path, []byte(host))
}

// LogFile is in the data folder what the daemon prints, on macOS only.
const LogFile = "daemon.log"

// ReadBrowserHost returns the name that the daemon made, for those that only look.
func ReadBrowserHost(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, hostFile))
	if err != nil {
		return "", fmt.Errorf("appdir: name for browsers: %w", err)
	}
	if !browserHost.Match(raw) {
		return "", errors.New("appdir: the file holds no name for browsers")
	}
	return string(raw), nil
}

// DraftKey returns the key of the secrets with which agents report what they write, and makes it at
// the first start. It stays, since sessions live on when the daemon starts anew. Only the one
// daemon may call it.
func DraftKey(dir string) ([]byte, error) {
	path := filepath.Join(dir, draftFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		key, err := hex.DecodeString(string(raw))
		if err != nil || len(key) != tokenBytes {
			return nil, fmt.Errorf("appdir: %s holds no key: remove it to get a new one. Sessions that run then show their text in Chat only once it is complete, until they are resumed", path)
		}
		return key, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("appdir: %w", err)
	}
	key := make([]byte, tokenBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("appdir: key for drafts: %w", err)
	}
	return key, write(path, []byte(hex.EncodeToString(key)))
}

// ServerID returns the name by which other SessionBays know this one for good, and makes it at the first
// start. It is random and no secret. Only the one daemon may call it.
func ServerID(dir string) (string, error) {
	path := filepath.Join(dir, serverFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		if id, err := hex.DecodeString(string(raw)); err != nil || len(id) != idBytes {
			return "", fmt.Errorf("appdir: %s holds no id: remove it to get a new one. SessionBays that are connected to this one then have to add it again", path)
		}
		return string(raw), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("appdir: %w", err)
	}
	random := make([]byte, idBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("appdir: server id: %w", err)
	}
	id := hex.EncodeToString(random)
	return id, write(path, []byte(id))
}

// Info says where the running daemon listens, and names its process for good: the start
// time and the boot tell it from a later process that got the same number.
type Info struct {
	Address string `json:"address"`
	PID     int    `json:"pid"`
	Start   uint64 `json:"start"`
	Boot    string `json:"boot"`
}

// OwnInfo is the Info of this process listening on address.
func OwnInfo(address string) (Info, error) {
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		return Info{}, fmt.Errorf("appdir: %w", err)
	}
	boot, err := procfs.CurrentBoot()
	if err != nil {
		return Info{}, fmt.Errorf("appdir: %w", err)
	}
	return Info{Address: address, PID: stat.PID, Start: stat.Start, Boot: boot.ID}, nil
}

// Alive reports whether the recorded daemon still runs.
func (i Info) Alive() (bool, error) {
	boot, err := procfs.CurrentBoot()
	if err != nil || !procfs.SameBoot(i.Boot, boot.ID) {
		return false, err
	}
	return procfs.Process{PID: i.PID, Start: i.Start}.Alive()
}

// WriteInfo records the running daemon.
func WriteInfo(dir string, info Info) error { return writeJSON(filepath.Join(dir, infoFile), info) }

// ReadInfo returns what the last daemon recorded.
func ReadInfo(dir string) (Info, error) {
	var info Info
	raw, err := os.ReadFile(filepath.Join(dir, infoFile))
	if err == nil {
		err = json.Unmarshal(raw, &info)
	}
	if err != nil {
		return Info{}, fmt.Errorf("appdir: %w", err)
	}
	return info, nil
}

// RemoveInfo forgets the daemon that is ending.
func RemoveInfo(dir string) error {
	if err := os.Remove(filepath.Join(dir, infoFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("appdir: %w", err)
	}
	return nil
}

// HookFolders is the file that tells the hooks, which read no configuration, in which
// folders they report sessions that the app did not start.
type HookFolders struct {
	Folders []string `json:"folders"`
}

// WriteHookFolders records the folders with their links resolved, as the hooks compare them.
func WriteHookFolders(dir string, folders []string) error {
	resolved := make([]string, len(folders))
	for i, folder := range folders {
		real, err := filepath.EvalSymlinks(folder)
		resolved[i] = real
		if err != nil {
			resolved[i] = folder // it does not exist yet
		}
	}
	return writeJSON(filepath.Join(dir, hooksFile), HookFolders{Folders: resolved})
}

func writeJSON(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("appdir: %w", err)
	}
	return write(path, raw)
}

// write replaces the file in one step, so that a reader never sees a part of it.
func write(path string, content []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*") // mode 0600
	if err != nil {
		return fmt.Errorf("appdir: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("appdir: %w", err), os.Remove(f.Name()))
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// ReadHookFolders returns the folders that WriteHookFolders recorded.
func ReadHookFolders(dir string) ([]string, error) {
	var folders HookFolders
	raw, err := os.ReadFile(filepath.Join(dir, hooksFile))
	if err == nil {
		err = json.Unmarshal(raw, &folders)
	}
	if err != nil {
		return nil, fmt.Errorf("appdir: %w", err)
	}
	return folders.Folders, nil
}

// setupFile is there once the user was through the first-run page, or left it.
const setupFile = "setup.json"

// setupOpenFile is there when a command wrote the first configuration, before the user was in the browser.
const setupOpenFile = "setup-open.json"

// SetupOpen reports whether WriteSetupOpen was called for this folder.
func SetupOpen(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, setupOpenFile))
	return err == nil
}

// WriteSetupOpen records that the first-run page is still to come, although there is a configuration.
func WriteSetupOpen(dir string, at time.Time) error {
	return writeJSON(filepath.Join(dir, setupOpenFile), map[string]time.Time{"since": at.UTC()})
}

// SetupDone reports whether WriteSetupDone was called for this folder.
func SetupDone(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, setupFile))
	return err == nil
}

// WriteSetupDone keeps the first-run page from opening by itself again.
func WriteSetupDone(dir string, at time.Time) error {
	return writeJSON(filepath.Join(dir, setupFile), map[string]time.Time{"done": at.UTC()})
}
