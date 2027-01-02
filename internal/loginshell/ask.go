package loginshell

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	// scriptEnv holds the script of ours for /bin/sh. In the command line of the shell it would have to
	// be quoted in that shell's own syntax.
	scriptEnv = "SESSIONBAY_LOGIN_SCRIPT"
	// command is read the same by bash, zsh, fish, sh, csh and others.
	command = `exec /bin/sh -c 'eval "$` + scriptEnv + `"'`

	// What a profile prints comes before the first mark, and what it left running may print after the second.
	beginMark = "\nsessionbay-login:"
	endMark   = ":sessionbay-login-end\x00"
	// begin and end print them.
	begin = `printf '\nsessionbay-login:'; `
	end   = `printf ':sessionbay-login-end\0'`

	maxAnswer = 16 << 20
	// closeDelay is for an answer that is still in the pipe when the shell has ended.
	closeDelay = time.Second
)

var errNoAnswer = errors.New("it printed something else")

// question is what a login shell is asked.
type question struct {
	script string
	env    []string // what the shell starts with
	stdin  *os.File // nil is nothing
	// timeout is for each way to start the shell.
	timeout time.Duration
}

// ask asks the shell in the first way that gives an answer. With an error, it is that of the best way.
func ask(ctx context.Context, from []Shell, q question) (answer string, by Shell, err error) {
	for _, shell := range from {
		out, failed := run(ctx, shell, q)
		if failed == nil {
			return out, shell, nil
		}
		err = cmp.Or(err, fmt.Errorf("%s gave no answer: %w", strings.Join(shell.Args(), " "), failed))
		if ctx.Err() != nil {
			break
		}
	}
	return "", Shell{}, cmp.Or(err, errors.New("no login shell"))
}

func run(ctx context.Context, shell Shell, q question) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, q.timeout)
	defer cancel()
	r, w, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer r.Close()
	cmd := exec.Command(shell.Path)
	cmd.Args = shell.argv(command)
	cmd.Env = append(without(q.env, scriptEnv), scriptEnv+"="+q.script)
	cmd.Stdout = w
	if q.stdin != nil {
		cmd.Stdin = q.stdin
	}
	// An interactive shell would take the terminal, and all that a profile hangs in has to end with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		return "", err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	read := make(chan string, 1)
	go func() { read <- answerIn(r) }()

	kill := func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var failed error
	gone := (<-chan error)(ended)
	var closed <-chan time.Time
	for {
		select {
		case answer := <-read:
			if answer != "" {
				if gone != nil { // what asks may be about to become another program, which reaps nothing
					select {
					case <-gone:
					case <-time.After(closeDelay):
					}
				}
				return answer, nil
			}
			if gone != nil { // it ends about now, or prints without end
				select {
				case failed = <-gone:
				case <-time.After(closeDelay):
					kill()
				}
			}
			return "", cmp.Or(failed, errNoAnswer)
		case failed = <-gone:
			gone, closed = nil, time.After(closeDelay) // something that it left may hold the pipe
		case <-closed:
			return "", cmp.Or(failed, errNoAnswer)
		case <-ctx.Done():
			if gone != nil { // else its number may be another's by now
				kill()
			}
			return "", ctx.Err()
		}
	}
}

// answerIn reads what stands between the marks, "" when that does not come.
func answerIn(r io.Reader) string {
	var all []byte
	chunk := make([]byte, 64<<10)
	for len(all) < maxAnswer {
		n, err := r.Read(chunk)
		from := max(0, len(all)-len(endMark))
		all = append(all, chunk[:n]...)
		if at := bytes.Index(all[from:], []byte(endMark)); at >= 0 {
			said := all[:from+at]
			if start := bytes.LastIndex(said, []byte(beginMark)); start >= 0 {
				return string(said[start+len(beginMark):])
			}
			return ""
		}
		if err != nil {
			return ""
		}
	}
	return ""
}

func without(env []string, names ...string) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		keep := true
		for _, drop := range names {
			keep = keep && name != drop
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}

// Variables are these variables as the login shell $SHELL or the account names has them, "" for one that it does
// not have. The shell starts with env on top of this process's own variables. by is how it answered.
// Errors wrap context.DeadlineExceeded when it hung.
func Variables(env, names []string, timeout time.Duration) (found map[string]string, by Shell, err error) {
	script := begin
	for _, name := range names { // some are of the configuration of an agent
		value := ""
		if isName(name) {
			value = "${" + name + "-}"
		}
		script += `printf '%s\0' "` + value + `"; `
	}
	answer, by, err := ask(context.Background(), ways(Find(os.Getenv("SHELL"))),
		question{script: script + end, env: append(os.Environ(), env...), timeout: timeout})
	if err != nil {
		return nil, Shell{}, err
	}
	values := strings.Split(answer, "\x00")
	if len(values) != len(names)+1 {
		return nil, Shell{}, errNoAnswer
	}
	found = map[string]string{}
	for i, name := range names {
		found[name] = values[i]
	}
	return found, by, nil
}

func isName(name string) bool {
	for i, c := range name {
		if c != '_' && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return name != ""
}
