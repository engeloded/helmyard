// Package gitview looks at the git repository of a folder: its branch, what changed and how. It
// only reads. A repository is not trusted to be harmless, since its own configuration can name
// programs that git would run: none of them is.
package gitview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// runTime bounds one command, and maxOutput what is read of its answer. One that names the files
	// that changed may say more, up to maxNames, so that they can be counted.
	runTime   = 8 * time.Second
	maxOutput = 1 << 20
	maxNames  = 16 << 20
	maxStderr = 4 << 10
)

// ErrTooLarge means that git had more to say than is read.
var ErrTooLarge = errors.New("gitview: git's answer is too long")

// setting is one of git's own, set over that of the repository.
type setting struct{ key, value string }

// always holds for each command. A hook, a monitor of the files, a signature check and a fetch would
// each run a program.
var always = []setting{
	{"core.fsmonitor", "false"},
	{"core.hooksPath", "/dev/null"},
	{"core.pager", "cat"},
	{"core.quotePath", "false"},
	{"log.showSignature", "false"},
	{"protocol.allow", "never"},
	{"color.ui", "false"},
	{"diff.noprefix", "false"},
	{"diff.mnemonicPrefix", "false"},
	{"status.renames", "true"},
	{"status.showStash", "false"},
}

// bounded keeps the first bytes and lets the command end by itself on more.
type bounded struct {
	buf  bytes.Buffer
	max  int
	over bool
	stop context.CancelFunc
}

func (b *bounded) Write(p []byte) (int, error) {
	room := b.max - b.buf.Len()
	if len(p) <= room {
		return b.buf.Write(p)
	}
	b.buf.Write(p[:max(room, 0)])
	if b.over = true; b.stop != nil {
		b.stop()
	}
	return len(p), nil
}

// git runs one command in the folder. ErrTooLarge comes with the start of the answer. No argument may
// come from a user without standing behind "--".
func git(ctx context.Context, dir string, more []setting, limit int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = environment(append(append([]setting{}, always...), more...))
	out, said := &bounded{max: limit, stop: cancel}, &bounded{max: maxStderr}
	cmd.Stdout, cmd.Stderr = out, said
	// A group of its own, so that whatever git started ends with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if out.over {
		return out.buf.Bytes(), ErrTooLarge
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("gitview: git %s: %w", args[0], ctx.Err())
		}
		// What git says can name files, so it stays out of the error, which is logged.
		return nil, &failure{command: args[0], err: err, said: said.buf.String()}
	}
	return out.buf.Bytes(), nil
}

// failure is a command that git ended with an error.
type failure struct {
	command, said string
	err           error
}

func (f *failure) Error() string { return "gitview: git " + f.command + ": " + f.err.Error() }
func (f *failure) Unwrap() error { return f.err }

// environment is all that git gets: none of the daemon's variables, some of which would lead it to
// another repository or hold a secret.
func environment(settings []setting) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LC_ALL=C.UTF-8",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_LITERAL_PATHSPECS=1",
		// No protocol at all, whatever the repository allows: "ext" runs a program.
		"GIT_ALLOW_PROTOCOL=",
		"GIT_CONFIG_COUNT=" + strconv.Itoa(len(settings)),
	}
	if at := os.Getenv("XDG_CONFIG_HOME"); at != "" {
		env = append(env, "XDG_CONFIG_HOME="+at)
	}
	for i, s := range settings {
		n := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+s.key, "GIT_CONFIG_VALUE_"+n+"="+s.value)
	}
	return env
}

// harmless turns off the filters that the repository's own configuration names: git runs them to
// compare a file. Those of the user's own configuration, such as git-lfs, stay, but the extensions
// that the repository names for git-lfs to run only copy: git-lfs fails on one without a program.
func harmless(ctx context.Context, dir string) ([]setting, error) {
	raw, err := git(ctx, dir, nil, maxOutput, "config", "--show-scope", "--includes", "--name-only", "-z", "--get-regexp", `^(filter|lfs\.extension)\.`)
	var failed *exec.ExitError
	if errors.As(err, &failed) && failed.ExitCode() == 1 {
		return nil, nil // there is none
	}
	if err != nil {
		return nil, err
	}
	var out []setting
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		scope, key := fields[i], fields[i+1]
		if scope != "local" && scope != "worktree" {
			continue
		}
		value := ""
		switch {
		case strings.HasPrefix(key, "lfs."):
			if !strings.HasSuffix(key, ".clean") && !strings.HasSuffix(key, ".smudge") {
				continue // the order of the extensions, which has to differ
			}
			value = "cat"
		case strings.HasSuffix(key, ".required"):
			value = "false"
		}
		out = append(out, setting{key, value})
	}
	return out, nil
}

// Branch reads the name of the branch that is checked out in the folder's repository, without
// starting git. It is "" outside of one, and the start of the commit when none is checked out.
func Branch(folder string) string {
	for dir := filepath.Clean(folder); ; dir = filepath.Dir(dir) {
		if head, ok := headOf(dir); ok {
			if name, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
				return name
			}
			return head[:min(len(head), 7)]
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// headOf is the text of HEAD of a repository whose top is dir. In a worktree .git is a file that
// says where the rest is.
func headOf(dir string) (string, bool) {
	at := filepath.Join(dir, ".git")
	info, err := os.Stat(at)
	if err != nil {
		return "", false
	}
	if info.Mode().IsRegular() {
		text, err := firstLine(at)
		where, ok := strings.CutPrefix(text, "gitdir: ")
		if err != nil || !ok {
			return "", false
		}
		if at = where; !filepath.IsAbs(at) {
			at = filepath.Join(dir, at)
		}
	}
	head, err := firstLine(filepath.Join(at, "HEAD"))
	return head, err == nil && head != ""
}

func firstLine(path string) (string, error) {
	// Not blocking, should it be a pipe.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, 4<<10)
	n, err := f.Read(buf)
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(buf[:n]), "\n")
	return strings.TrimSpace(line), nil
}
