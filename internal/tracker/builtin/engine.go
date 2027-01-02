// Package builtin is the adapter for SessionBay Tasks. It asks the ticket engine, one command at a
// time, and never opens a board's database or files itself.
package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tracker"
)

const (
	engineTimeout = time.Minute
	maxAnswer     = 64 << 20
	exitNotFound  = 2
	maxReason     = 1000 // a reason can name a command to run
)

// Engine runs the ticket engine.
type Engine struct {
	// Start prepares a command, as tasks.Tasks does.
	Start func(ctx context.Context, args, environ []string) (tasks.Start, error)
	// Env is the environment of a program that belongs to no session.
	Env func() []string
	// Dir is where it runs. It says nothing about the project, which is always named.
	Dir string
}

// bounded keeps what a program prints up to a size. The buffer is not embedded: io.Copy would use
// its ReadFrom, which knows no bound.
type bounded struct {
	kept bytes.Buffer
	over bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if b.over || b.kept.Len()+len(p) > maxAnswer {
		b.over = true
		return len(p), nil
	}
	return b.kept.Write(p)
}

// ask runs one command and reads its data into into. input goes over standard input.
func (e *Engine) ask(ctx context.Context, project string, input []byte, into any, args ...string) error {
	command := []string{"--json"}
	if project != "" {
		command = append(command, "--project", project)
	}
	start, err := e.Start(ctx, append(command, args...), e.Env())
	if err != nil {
		return tracker.Fail(tracker.NotSetUp, "SessionBay Tasks cannot start. Run \"sessionbay tasks status\" on the machine that runs SessionBay.")
	}
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, start.Program, start.Args[1:]...)
	cmd.Env, cmd.Dir, cmd.Stdin = start.Env, e.Dir, bytes.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out := &bounded{}
	cmd.Stdout = out
	ran := cmd.Run()
	var answer struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
		// These are there when settings are refused.
		Code   string `json:"code"`
		Key    string `json:"key"`
		Reason string `json:"reason"`
	}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return tracker.Fail(tracker.Timeout, "SessionBay Tasks did not answer in time.")
	case out.over || json.Unmarshal(out.kept.Bytes(), &answer) != nil:
		return tracker.Fail(tracker.Broken, "The answer of SessionBay Tasks cannot be read.")
	case answer.OK && json.Unmarshal(answer.Data, into) == nil:
		return nil
	case answer.OK:
		return tracker.Fail(tracker.Broken, "The answer of SessionBay Tasks cannot be read.")
	case errors.As(ran, &exit) && exit.ExitCode() == exitNotFound:
		return tracker.Fail(tracker.NotFound, "This board has no such ticket.")
	}
	if answer.Code != "" {
		return &tracker.SettingsError{Code: answer.Code, SettingsFault: tracker.SettingsFault{Key: tracker.Clean(answer.Key, tracker.MaxTitle), Message: tracker.Clean(answer.Reason, maxReason)}}
	}
	return tracker.Fail(tracker.Invalid, tracker.Clean(answer.Error, tracker.MaxTitle))
}
