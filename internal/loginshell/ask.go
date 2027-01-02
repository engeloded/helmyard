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
	// programEnv holds our own program. The shells that take its name from a variable start it themselves:
	// some /bin/sh drop variables on the way, such as the functions that bash exports.
	programEnv    = "SESSIONBAY_LOGIN_PROGRAM"
	reportCommand = `exec "$` + programEnv + `" ` + ReportCommand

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
	// script runs in /bin/sh, or program runs ReportCommand.
	script, program string
	env             []string // what the shell starts with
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
	if q.program != "" {
		q.script = reportCommand
		if shell.known() {
			cmd.Args = shell.argv(reportCommand)
		}
	}
	cmd.Env = append(without(q.env, scriptEnv, programEnv), scriptEnv+"="+q.script, programEnv+"="+q.program)
	cmd.Stdout = w
	// All that a profile hangs in has to end with the shell. So it gets no terminal: with one, an interactive
	// shell puts each command in a group of its own, and what is left of them would take the user's keys.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		return "", err
	}
	ended := make(chan struct{})
	var status error // once it ended
	go func() { status = cmd.Wait(); close(ended) }()
	read := make(chan string, 1)
	go func() { read <- answerIn(r) }()

	kill := func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select { // as below
		case <-ended:
		case <-time.After(closeDelay):
		}
	}
	gone := ended // nil after that
	var closed <-chan time.Time
	for {
		select {
		case answer := <-read:
			// The shell ends about now, if it does not print without end. What asks may be about to become
			// another program, which reaps nothing.
			select {
			case <-ended:
			case <-time.After(closeDelay):
				if answer != "" {
					return answer, nil
				}
				kill()
				return "", errNoAnswer
			}
			if answer != "" {
				return answer, nil
			}
			return "", cmp.Or(status, errNoAnswer)
		case <-gone:
			gone, closed = nil, time.After(closeDelay) // something that it left may hold the pipe
		case <-closed:
			return "", cmp.Or(status, errNoAnswer)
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
func Variables(ctx context.Context, env, names []string, timeout time.Duration) (found map[string]string, by Shell, err error) {
	script := begin
	for _, name := range names { // some are of the configuration of an agent
		value := ""
		if isName(name) {
			value = "${" + name + "-}"
		}
		script += `printf '%s\0' "` + value + `"; `
	}
	answer, by, err := ask(ctx, ways(Find(os.Getenv("SHELL"))),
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
