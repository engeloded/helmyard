package agentconf

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

const claudeTimeout = 20 * time.Second

// Claude is the installed program. It runs with Env, but always for the folder that is read here.
type Claude struct {
	Program string
	Env     []string
}

// env has the folder only where .claude.json is in it: without the variable that file is beside the
// usual folder, and with it inside, even when both name the same folder.
func (c Claude) env(dir, state string) []string {
	key := harness.ConfigDirEnv(store.HarnessClaude) + "="
	out := slices.DeleteFunc(slices.Clone(c.Env), func(kv string) bool { return strings.HasPrefix(kv, key) })
	if filepath.Dir(state) == filepath.Clean(dir) {
		out = append(out, key+dir)
	}
	return hooks.EnvFor(c.Program, out)
}

func (c Claude) command(ctx context.Context, dir, state string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Program, args...)
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		cmd.Dir = dir // no project, whose settings would count
	} else {
		cmd.Dir = "/"
	}
	cmd.Env = c.env(dir, state)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	return cmd
}

// ChangeServer adds or removes an MCP server of all projects. What the program prints can hold
// parts of its file, so it is not passed on.
func (c Claude) ChangeServer(ctx context.Context, dir, state string, server ServerChange) error {
	ctx, cancel := context.WithTimeout(ctx, claudeTimeout)
	defer cancel()
	args := []string{"mcp", "remove", "--scope", "user", server.Name}
	if server.Do == "add" {
		args = []string{"mcp", "add-json", "--scope", "user", server.Name, show(server.entry(store.HarnessClaude))}
	}
	if err := c.command(ctx, dir, state, args...).Run(); err != nil {
		return fmt.Errorf("claude %s failed: %w", strings.Join(args[:2], " "), err)
	}
	return nil
}
