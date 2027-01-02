package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/loginshell"
)

const (
	// ExecCommand is the subcommand of the app's program that runs Exec.
	ExecCommand = "editor-exec"
	// profileTimeout keeps a profile that hangs from holding up VS Code.
	profileTimeout = 15 * time.Second
	ownPrefix      = "SESSIONBAY_"
)

// Exec replaces the process with VS Code and gives it what the user's login shell hands on, so that its
// terminals have what others have. What belongs to the app alone is taken out. VS Code makes a second socket,
// which asks for no token, in the folder for temporary files: whatever the profile says, that is the private one.
// args are that folder, the program and its arguments. It returns only when it failed.
func Exec(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: %s <private folder> <program> [<argument> ...]", ExecCommand)
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	var state loginshell.State
	loginshell.UntilSignal(func(ctx context.Context) {
		state, _, err = loginshell.Ask(ctx, program, loginshell.Shell{}, profileTimeout)
	})
	if err == nil {
		err = state.SetAll()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "sessionbay: VS Code starts without your login shell: %v\n", err)
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, ownPrefix) || strings.HasPrefix(kv, "TMPDIR=")
	})
	return &exec.Error{Name: args[1], Err: unix.Exec(args[1], args[1:], append(env, "TMPDIR="+args[0]))}
}

// program is the app's own, which the service starts: the installed one, or else this one.
func (e *Editor) program() (string, error) {
	installed := filepath.Join(e.Home, ".local", "bin", "sessionbay")
	if info, err := os.Stat(installed); err == nil && info.Mode().IsRegular() {
		return installed, nil
	}
	return os.Executable()
}

// keep returns the service definition that is there if it is one that an older version of the app wrote for this
// same VS Code. Both do the same, and a restart for the new one would end what runs in the editor's terminals.
func keep(old, before, wanted []byte) []byte {
	if string(old) != string(before) {
		return wanted
	}
	if _, err := os.Stat("/bin/bash"); errors.Is(err, os.ErrNotExist) { // the old one needs it
		return wanted
	}
	return old
}
