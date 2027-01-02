// Package loginshell finds the user's own login shell and asks it for what a terminal of the user has.
//
// Whatever that shell is, no script of ours is written in its syntax: it only starts /bin/sh, which runs
// the script. So nothing here depends on bash, zsh or any other shell being installed.
package loginshell

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// Sh is the shell that every system has. It runs our own scripts.
	Sh = "/bin/sh"
	// lookTimeout is for the program that looks an account up, which can ask a server.
	lookTimeout = 3 * time.Second
)

// Shell is a login shell and how it is started. The zero one is none.
type Shell struct {
	Path string
	// Flags make it a login shell.
	Flags []string
	// Silent says that it gave no answer. It may do better at another time, but is none to leave the user in.
	Silent bool
}

// takeLogin are the shells that are known to take -l together with a command.
var takeLogin = []string{"bash", "zsh", "fish", "sh", "dash", "ash", "ksh", "ksh93", "mksh", "yash", "busybox"}

// ways are the ways to start the shell, the best one first. zsh reads .zshrc only when it is interactive,
// and there many set their PATH. The files that the others read without that are the ones that count.
func ways(path string) []Shell {
	switch name := filepath.Base(path); {
	case name == "zsh":
		return []Shell{{Path: path, Flags: []string{"-l", "-i"}}, {Path: path, Flags: []string{"-l"}}}
	case likeCsh(path):
		return []Shell{{Path: path}} // takes -l only alone, see argv
	case slices.Contains(takeLogin, name):
		return []Shell{{Path: path, Flags: []string{"-l"}}}
	}
	return []Shell{{Path: path, Flags: []string{"-l"}}, {Path: path}}
}

func (s Shell) known() bool {
	return likeCsh(s.Path) || slices.Contains(takeLogin, filepath.Base(s.Path))
}

func likeCsh(path string) bool {
	name := filepath.Base(path)
	return name == "csh" || name == "tcsh"
}

// argv is the command line that has the shell run a command.
func (s Shell) argv(command string) []string {
	name := s.Path
	if likeCsh(s.Path) { // a name with a dash makes it a login shell
		name = "-" + filepath.Base(s.Path)
	}
	return append(append([]string{name}, s.Flags...), "-c", command)
}

// Args are the shell as arguments, which FromArgs reads.
func (s Shell) Args() []string {
	if s.Path == "" {
		return nil
	}
	return append([]string{s.Path}, s.Flags...)
}

// FromArgs is the shell of Args.
func FromArgs(args []string) Shell {
	if len(args) == 0 {
		return Shell{}
	}
	return Shell{Path: args[0], Flags: args[1:]}
}

// Interactive is the command line that leaves the user in the shell, at a terminal. It is sh where there is
// none that answers, as that one might end at once.
func (s Shell) Interactive() (path, flag string) {
	switch {
	case s.Path == "" || s.Silent:
		return Sh, ""
	case likeCsh(s.Path) || slices.Contains(s.Flags, "-l"):
		return s.Path, "-l" // csh takes it as the only flag
	}
	return s.Path, ""
}

// Plain is the shell without the files that only an interactive one reads.
func (s Shell) Plain() Shell {
	s.Flags = slices.DeleteFunc(slices.Clone(s.Flags), func(flag string) bool { return flag == "-i" })
	return s
}

// Users is the user's login shell in the best way to start it, without trying it.
func Users() Shell { return ways(Find(os.Getenv("SHELL")))[0] }

// Find is the path of the user's login shell. env is $SHELL. Where that is missing, or is none that runs
// commands, the account says it. An account without a shell, as services have, gets one that is there.
func Find(env string) string {
	if usable(env) {
		return env
	}
	if shell := ofAccount(); usable(shell) {
		return shell
	}
	return fallback(runtime.GOOS)
}

func fallback(goos string) string {
	usual := []string{"/bin/bash", "/usr/bin/bash"}
	if goos == "darwin" {
		usual = []string{"/bin/zsh"}
	}
	for _, shell := range usual {
		if usable(shell) {
			return shell
		}
	}
	return Sh
}

// noShells stand in an account that is not to log in.
var noShells = []string{"nologin", "false", "true", "sync", "halt", "shutdown", "git-shell"}

func usable(shell string) bool {
	if !filepath.IsAbs(shell) || slices.Contains(noShells, filepath.Base(shell)) {
		return false
	}
	info, err := os.Stat(shell)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// ofAccount is the shell in the user's account, "" when it cannot be told.
func ofAccount() string {
	uid := strconv.Itoa(os.Getuid())
	ctx, cancel := context.WithTimeout(context.Background(), lookTimeout)
	defer cancel()
	if runtime.GOOS == "darwin" {
		u, err := user.Current()
		if err != nil {
			return ""
		}
		out, err := exec.CommandContext(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+u.Username, "UserShell").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "UserShell:"))
	}
	if raw, err := os.ReadFile("/etc/passwd"); err == nil {
		if shell, found := inPasswd(string(raw), uid); found {
			return shell
		}
	}
	// An account of a directory service is not in the file.
	out, err := exec.CommandContext(ctx, "getent", "passwd", uid).Output()
	if err != nil {
		return ""
	}
	shell, _ := inPasswd(string(out), uid)
	return shell
}

func inPasswd(text, uid string) (shell string, found bool) {
	for line := range strings.Lines(text) {
		if fields := strings.Split(strings.TrimRight(line, "\r\n"), ":"); len(fields) == 7 && fields[2] == uid {
			return fields[6], true
		}
	}
	return "", false
}
