package agentconf

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/helmyard/internal/hooks"
	"github.com/engeloded/helmyard/internal/store"
)

const claudeTimeout = 20 * time.Second

// Claude is the installed program, run with Env. It reads the configuration that Env leads to.
type Claude struct {
	Program string
	Env     []string
}

func (c Claude) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Program, args...)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		cmd.Dir = dir // no project, whose settings would count
	} else {
		cmd.Dir = "/"
	}
	cmd.Env = hooks.EnvFor(c.Program, c.Env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd
}

// ChangeServer adds or removes an MCP server of all projects. What the program prints can hold
// parts of its file, so it is not passed on.
func (c Claude) ChangeServer(ctx context.Context, dir string, server ServerChange) error {
	ctx, cancel := context.WithTimeout(ctx, claudeTimeout)
	defer cancel()
	args := []string{"mcp", "remove", "--scope", "user", server.Name}
	if server.Do == "add" {
		args = []string{"mcp", "add-json", "--scope", "user", server.Name, show(server.entry(store.HarnessClaude))}
	}
	if err := c.command(ctx, dir, args...).Run(); err != nil {
		return fmt.Errorf("claude %s failed: %w", strings.Join(args[:2], " "), err)
	}
	return nil
}
