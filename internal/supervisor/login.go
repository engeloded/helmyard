package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

const (
	// sessionPathEnv pins the PATH of agents instead of asking the login shell.
	sessionPathEnv = "HELMYARD_SESSION_PATH"
	pathName       = "PATH"
	// profileTimeout keeps a profile that hangs from holding up the daemon.
	profileTimeout = 10 * time.Second
)

// loginNames are the variables that a session gets from the user's login shell and that the
// supervisor has to know.
var loginNames = []string{pathName, harness.ConfigDirEnv(store.HarnessClaude), harness.ConfigDirEnv(store.HarnessCodex)}

// loginMark comes before the answer of the login shell, and skips what a profile prints.
const loginMark = "helmyard-login:"

// loginCommand is what prints these variables as the login shell has them. On Linux that is bash,
// as for the panes. On macOS most have zsh, and set their PATH in a file that only an
// interactive one reads. Any other shell than these two has a syntax of its own.
func loginCommand(goos, shell string, names []string) []string {
	if goos != "darwin" {
		return append([]string{"bash", "-lc",
			`printf '\n` + loginMark + `'; for name; do printf '%s\0' "${!name-}"; done`, "helmyard-login"}, names...)
	}
	script := `printf '\n` + loginMark + `'; printf '%s\0'`
	for _, name := range names {
		script += ` "${` + name + `-}"`
	}
	switch filepath.Base(shell) {
	case "bash":
		return []string{shell, "-lc", script}
	case "zsh":
		return []string{shell, "-ilc", script}
	}
	return []string{"/bin/zsh", "-ilc", script}
}

// loginEnv is what the user has in a terminal for loginNames. A daemon started by systemd or
// launchd has a short PATH that lacks the folders agents are installed in, and does not see
// what a profile exports. The shell starts with the daemon's own variables, as those of the
// panes do.
func loginEnv() map[string]string {
	found, err := askLogin(runtime.GOOS, os.Getenv("SHELL"), nil, loginNames)
	if err == nil {
		return found
	}
	log.Printf("supervisor: the login shell did not answer, using the daemon's environment: %v", err)
	found = map[string]string{}
	for _, name := range loginNames {
		found[name] = os.Getenv(name)
	}
	return found
}

// LoginEnv is what sessions get for these variables, for a program that has to find the same agents
// and the same folders. The PATH can be pinned.
func LoginEnv() map[string]string {
	found := loginEnv()
	found[pathName] = cmp.Or(strings.TrimSpace(os.Getenv(sessionPathEnv)), found[pathName])
	return found
}

// LoginPath is the PATH that sessions get from a daemon with this one, for the installer.
func LoginPath(goos, shell, path string) (string, error) {
	found, err := askLogin(goos, shell, []string{pathName + "=" + path}, loginNames)
	return found[pathName], err
}

// askLogin asks the login shell, started with this environment on top of the process's own.
func askLogin(goos, shell string, env, names []string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), profileTimeout)
	defer cancel()
	argv := loginCommand(goos, shell, names)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), env...)
	if goos == "darwin" {
		// An interactive shell would take the terminal of a daemon that was started in one.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	cmd.WaitDelay = time.Second // for what a profile leaves running with our pipe
	out, err := cmd.Output()
	_, listed, _ := strings.Cut(string(out), "\n"+loginMark)
	values := strings.Split(listed, "\x00")
	if len(values) <= len(names) {
		return nil, fmt.Errorf("%s gave no answer: %w", argv[0], cmp.Or(err, errors.New("it printed something else")))
	}
	found := map[string]string{}
	for i, name := range names {
		found[name] = values[i]
	}
	return found, nil
}
