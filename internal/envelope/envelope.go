// Package envelope hands a launch to the process that becomes the agent. The command line,
// the environment and the secrets go through a private file instead of tmux's arguments,
// which every user of the host can list, and which are limited in length.
//
// The file is also the permission to start: it is used once, and removing it first means
// the agent of that run can never start, however late its pane appears.
package envelope

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/loginshell"
)

// ExecCommand is the subcommand of the daemon's own program that runs Exec.
const ExecCommand = "launch-exec"

const (
	maxSize = 8 << 20
	// maxArg is the longest single argument Linux passes to a program.
	maxArg = 128<<10 - 1
	// profileTimeout keeps a profile that hangs from holding up the agent.
	profileTimeout = 30 * time.Second
	// patience is how long nothing is said of waiting for it.
	patience = 3 * time.Second
	// oomScoreStep makes the kernel end an agent before the tmux server that holds them all.
	oomScoreStep = 250
)

// ErrRevoked means the launch was already used or was called off.
var ErrRevoked = errors.New("envelope: this launch was used or called off")

// Launch is what the agent's process is given.
type Launch struct {
	RunID string            `json:"run_id"`
	Argv  []string          `json:"argv"`
	Cwd   string            `json:"cwd"`
	Env   map[string]string `json:"env"`
	// Unset are variables of the login shell that the agent must not see.
	Unset []string `json:"unset,omitempty"`
}

var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func path(dir, runID string) (string, error) {
	if !validID.MatchString(runID) {
		return "", fmt.Errorf("envelope: invalid run id %q", runID)
	}
	return filepath.Join(dir, runID+".json"), nil
}

func (l Launch) check() error {
	if len(l.Argv) == 0 || !filepath.IsAbs(l.Argv[0]) || !filepath.IsAbs(l.Cwd) {
		return errors.New("envelope: a launch needs an absolute program and folder")
	}
	for _, arg := range l.Argv {
		if len(arg) > maxArg {
			return fmt.Errorf("envelope: an argument of %d bytes is too long, the limit is %d", len(arg), maxArg)
		}
		if strings.ContainsRune(arg, 0) {
			return errors.New("envelope: an argument holds a zero byte")
		}
	}
	for key, value := range l.Env {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, 0) {
			return fmt.Errorf("envelope: invalid environment variable %q", key)
		}
		if len(key)+len(value)+1 > maxArg {
			return fmt.Errorf("envelope: environment variable %q is too long", key)
		}
	}
	return nil
}

// Write stores the launch in dir and returns the arguments for ExecCommand.
func Write(dir string, l Launch) ([]string, error) {
	file, err := path(dir, l.RunID)
	if err != nil {
		return nil, err
	}
	if err := l.check(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return nil, fmt.Errorf("envelope: encode: %w", err)
	}
	if len(raw) > maxSize {
		return nil, errors.New("envelope: the launch is too large")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	_, err = f.Write(raw)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, errors.Join(fmt.Errorf("envelope: write: %w", err), os.Remove(file))
	}
	return []string{ExecCommand, dir, l.RunID}, nil
}

// Revoke makes sure that the run's agent cannot start any more. It may already have.
func Revoke(dir, runID string) error {
	file, err := path(dir, runID)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil { // no taker can read it either
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("envelope: revoke: %w", err)
		}
		return nil
	}
	defer f.Close()
	if _, err := useUp(f); err != nil {
		return fmt.Errorf("envelope: revoke: %w", err)
	}
	return nil
}

// useUp removes the open file and says whether this call was the one that did. That the removal
// succeeded is no proof: on macOS it can for several at the same time. So it is done under a lock on
// the file itself, and who gets that later sees that the file has no name any more.
func useUp(f *os.File) (bool, error) {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX) // until f is closed
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EINTR) {
			return false, fmt.Errorf("lock: %w", err)
		}
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &stat); err != nil {
		return false, err
	}
	if stat.Nlink == 0 {
		return false, nil
	}
	if err := os.Remove(f.Name()); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// Leftovers returns the runs whose launch was written and neither used nor revoked.
func Leftovers(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("envelope: %w", err)
	}
	var out []string
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), ".json"); ok && validID.MatchString(id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// RemoveBefore removes the launches written before that time, such as the last boot: no pane
// is left that could use them, and they can hold secrets.
func RemoveBefore(dir string, before time.Time) error {
	runs, err := Leftovers(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range runs {
		info, err := os.Lstat(filepath.Join(dir, id+".json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("envelope: %w", err))
		} else if info.ModTime().Before(before) {
			errs = append(errs, Revoke(dir, id))
		}
	}
	return errors.Join(errs...)
}

// take reads the launch and uses it up. Of several takers and a Revoke at the same time, one wins.
func take(dir, runID string) (Launch, error) {
	file, err := path(dir, runID)
	if err != nil {
		return Launch{}, err
	}
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return Launch{}, ErrRevoked
	}
	if err != nil {
		return Launch{}, fmt.Errorf("envelope: %w", err)
	}
	defer f.Close()
	if err := checkPrivate(f); err != nil {
		return Launch{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return Launch{}, fmt.Errorf("envelope: read: %w", err)
	}
	if mine, err := useUp(f); err != nil {
		return Launch{}, fmt.Errorf("envelope: use up: %w", err)
	} else if !mine {
		return Launch{}, ErrRevoked
	}
	var l Launch
	if err := json.Unmarshal(raw, &l); err != nil {
		return Launch{}, errors.New("envelope: the launch is damaged") // the cause could quote a secret
	}
	if l.RunID != runID {
		return Launch{}, errors.New("envelope: the launch is of another run")
	}
	return l, l.check()
}

func checkPrivate(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("envelope: %w", err)
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || int(owner.Uid) != os.Geteuid() {
		return errors.New("envelope: the launch file is not private")
	}
	return nil
}

// Exec replaces the process with the agent. args are those Write returned, without the
// subcommand, and after them the user's login shell, if its environment is to be had. It returns only
// when that failed.
func Exec(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: %s <folder> <run> [<login shell> [<flag> ...]]", ExecCommand)
	}
	if len(args) > 2 {
		if err := enter(loginshell.FromArgs(args[2:])); err != nil {
			return err
		}
	}
	l, err := take(args[0], args[1])
	if err != nil {
		return err
	}
	// Here and not only in tmux: a login profile may have changed the folder.
	if err := os.Chdir(l.Cwd); err != nil {
		return fmt.Errorf("open the session's folder: %w", err)
	}
	preferAsVictim()
	if err := unix.Exec(l.Argv[0], l.Argv, MergeEnv(os.Environ(), l.Env, l.Unset)); err != nil {
		return &exec.Error{Name: l.Argv[0], Err: err}
	}
	return nil
}

// enter takes over what the login shell hands on. An agent without that is better than none, so a shell that
// does not answer, or that the user does not want to wait for, is only told of.
func enter(shell loginshell.Shell) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), unix.SIGINT)
	defer stop() // before the agent, which gets the signals as they were
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, unix.SIGHUP, unix.SIGTERM)
	defer signal.Stop(ended)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	over := make(chan struct{})
	defer close(over)
	killed := make(chan struct{})
	go func() {
		select {
		case <-ended:
			close(killed)
			cancel()
		case <-over:
		}
	}()
	waiting := time.AfterFunc(patience, func() {
		fmt.Fprintln(os.Stderr, "[sessionbay] Waiting for your login shell. Ctrl+C goes on without it.")
	})
	state, _, err := loginshell.Ask(ctx, program, shell, profileTimeout)
	waiting.Stop()
	select {
	case <-killed:
		return errors.New("the session was ended")
	default:
	}
	if err == nil {
		err = errors.Join(state.SetAll(), nameTerminal())
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[sessionbay] Going on without your login shell: %v\n", err)
	}
	return nil
}

// nameTerminal repairs the variable by which gpg finds the terminal to ask at: many profiles set it from the
// command tty, and the shell that was asked had none.
func nameTerminal() error {
	const name = "GPG_TTY"
	if value, set := os.LookupEnv(name); !set || filepath.IsAbs(value) {
		return nil
	}
	tty := exec.Command("tty")
	tty.Stdin = os.Stdin
	out, err := tty.Output()
	if err != nil {
		return os.Unsetenv(name)
	}
	return os.Setenv(name, strings.TrimSpace(string(out)))
}

// MergeEnv lays the launch's variables over the login shell's, without those in unset.
func MergeEnv(base []string, over map[string]string, unset []string) []string {
	out := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		_, replaced := over[key]
		return replaced || slices.Contains(unset, key)
	})
	for key, value := range over {
		out = append(out, key+"="+value)
	}
	slices.Sort(out)
	return out
}

// preferAsVictim raises the chance that the kernel picks the agent when memory runs out.
// It is only a preference, so a failure changes nothing.
func preferAsVictim() {
	const file = "/proc/self/oom_score_adj"
	raw, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var score int
	if _, err := fmt.Sscan(string(raw), &score); err != nil {
		return
	}
	_ = os.WriteFile(file, fmt.Appendln(nil, min(score+oomScoreStep, 1000)), 0)
}
