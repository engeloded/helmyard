package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

const maxSecret = 64 << 10

// secretTimeout bounds the command that prints a secret.
var secretTimeout = 10 * time.Second

// SecretRef says where a secret is. Exactly one field is set.
type SecretRef struct {
	Env     string
	File    string
	Command []string
	// At is where in the file the reference stands, such as agents.a.api_key.
	At string
}

// String names the reference. It leaves out a command's arguments and a variable's name,
// which could hold a secret: many keys pass for a name when pasted there.
func (s SecretRef) String() string {
	switch {
	case s.Env != "":
		return "the variable named at " + cmp.Or(s.At, "its reference")
	case s.File != "":
		return "file " + s.File
	case len(s.Command) > 0:
		return "command " + s.Command[0]
	}
	return "no reference"
}

// GoString keeps %#v to what String shows.
func (s SecretRef) GoString() string { return "config.SecretRef(" + s.String() + ")" }

// Read returns the secret as it is now. One newline at its end is cut. No error holds any
// of it, or anything that a command printed.
func (s SecretRef) Read(ctx context.Context) (string, error) {
	var raw []byte
	var err error
	switch {
	case s.Env != "":
		value, ok := os.LookupEnv(s.Env)
		if !ok {
			err = errors.New("the variable is not set for the daemon")
		}
		raw = []byte(value)
	case s.File != "":
		raw, err = readSecretFile(s.File)
	case len(s.Command) > 0:
		raw, err = runSecretCommand(ctx, s.Command)
	default:
		err = errors.New("nothing to read")
	}
	if err == nil {
		raw, err = cleanSecret(raw)
	}
	if err != nil {
		return "", fmt.Errorf("secret of %s: %w", s, err)
	}
	return string(raw), nil
}

func cleanSecret(raw []byte) ([]byte, error) {
	if cut, ok := bytes.CutSuffix(raw, []byte("\n")); ok {
		raw = bytes.TrimSuffix(cut, []byte("\r"))
	}
	switch {
	case len(raw) == 0:
		return nil, errors.New("it is empty")
	case bytes.IndexByte(raw, 0) >= 0:
		return nil, errors.New("it holds a zero byte")
	}
	return raw, nil
}

func readSecretFile(path string) ([]byte, error) {
	// Without O_NONBLOCK a pipe would hold up the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !info.Mode().IsRegular():
		return nil, errors.New("it is not a regular file")
	case !ok || info.Mode().Perm()&0o077 != 0 || int(owner.Uid) != os.Geteuid():
		return nil, errors.New("the file must be yours and private: chmod 600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSecret+1))
	if err == nil && len(raw) > maxSecret {
		err = fmt.Errorf("it is larger than %d bytes", maxSecret)
	}
	return raw, err
}

// limited keeps the first bytes that are written to it, up to one more than a secret has.
type limited struct{ kept bytes.Buffer }

func (l *limited) Write(p []byte) (int, error) {
	l.kept.Write(p[:min(len(p), maxSecret+1-l.kept.Len())])
	return len(p), nil
}

// runSecretCommand runs the command without a shell, and drops what it says on stderr.
func runSecretCommand(ctx context.Context, command []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, secretTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	// In a group of its own, so that what it started ends with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out := &limited{}
	cmd.Stdout = out
	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("the command took longer than %s", secretTimeout)
	case err != nil:
		return nil, err
	case out.kept.Len() > maxSecret:
		return nil, fmt.Errorf("it is larger than %d bytes", maxSecret)
	}
	return out.kept.Bytes(), nil
}

var (
	secretKeys = []string{"env", "file", "command"}
	validEnv   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// secret reads a reference. Nothing of the file is repeated in a problem with one.
func (r *reader) secret(n *yaml.Node, f field) SecretRef {
	f.secret = true
	ref := SecretRef{At: f.path}
	before := len(r.problems)
	r.mapping(n, f, keys{
		"env": func(n *yaml.Node, f field) {
			if value, ok := r.text(n, f); ok && !validEnv.MatchString(value) {
				r.fail(n, f, "is not the name of a variable")
			} else if ok {
				ref.Env = value
			}
		},
		"file": func(n *yaml.Node, f field) {
			if value, ok := r.text(n, f); ok {
				ref.File, _ = r.folder(n, f, value)
			}
		},
		"command": func(n *yaml.Node, f field) { ref.Command = r.command(n, f) },
	})
	given := 0
	if n.Kind == yaml.MappingNode {
		given = len(n.Content) / 2
	}
	if len(r.problems) == before && given != 1 {
		r.fail(n, f, "needs exactly one of %s", strings.Join(secretKeys, ", "))
	}
	return ref
}
