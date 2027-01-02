package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	// sessionPathEnv pins the PATH of agents instead of asking the login shell.
	sessionPathEnv = "SESSIONBAY_SESSION_PATH"
	pathName       = "PATH"
	// profileTimeout keeps a profile that hangs from holding up the daemon.
	profileTimeout = 10 * time.Second
)

// loginNames are the variables that a session gets from the user's login shell and that the
// supervisor has to know.
var loginNames = append([]string{pathName, harness.ConfigDirEnv(store.HarnessClaude), harness.ConfigDirEnv(store.HarnessCodex)}, harness.ScreenEnv...)

// LoginEnv is what the user has in a terminal for loginNames, and so what sessions get. With an error
// it is what this process has, since the shell gave no answer. The PATH can be pinned.
//
// A daemon started by systemd or launchd has a short PATH that lacks the folders agents are installed in,
// and does not see what a profile exports. The shell starts with the daemon's own variables, as those of
// the panes do.
func LoginEnv(ctx context.Context) (map[string]string, error) {
	found, _, err := askLogin(ctx)
	return found, err
}

// askLogin is LoginEnv, and the shell that sessions ask. One that hung is none: each session would wait for it.
// Any other that failed may do better in a terminal.
func askLogin(ctx context.Context) (map[string]string, loginshell.Shell, error) {
	found, shell, err := loginshell.Variables(ctx, nil, loginNames, profileTimeout)
	if err != nil {
		found = ownEnv()
		if !errors.Is(err, context.DeadlineExceeded) {
			shell = loginshell.Users()
			shell.Silent = true
		}
	}
	return pinned(found), shell, err
}

// ownEnv are loginNames as this process has them.
func ownEnv() map[string]string {
	found := map[string]string{}
	for _, name := range loginNames {
		found[name] = os.Getenv(name)
	}
	return found
}

func pinned(found map[string]string) map[string]string {
	found[pathName] = cmp.Or(strings.TrimSpace(os.Getenv(sessionPathEnv)), found[pathName])
	return found
}

// loginState is what the login shell said, and how sessions ask it.
type loginState struct {
	env   map[string]string // loginNames
	shell loginshell.Shell
}

const (
	againPause = 5 * time.Minute
	againTries = 3
)

// AskLoginAgain is for a login shell that gave no answer in time when the daemon started. A computer that has just
// booted can be slow, and later sessions are not to go without the user's environment for that.
func (s *Supervisor) AskLoginAgain(ctx context.Context) {
	for try := range againTries {
		if s.login.Load().shell.Path != "" {
			return
		}
		if try > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(againPause):
			}
		}
		found, shell, err := loginshell.Variables(ctx, nil, loginNames, envelope.ProfileTimeout) // as each session will
		if err == nil {
			s.login.Store(&loginState{pinned(found), shell})
			log.Printf("supervisor: the login shell answered now: new sessions get its environment. The daemon itself gets it when it is restarted")
		}
	}
}

// LoginPath is the PATH that sessions get from a daemon with this one, for the installer.
func LoginPath(ctx context.Context, path string) (string, error) {
	found, _, err := loginshell.Variables(ctx, []string{pathName + "=" + path}, loginNames, profileTimeout)
	return found[pathName], err
}
