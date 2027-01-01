package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentconf"
	"github.com/engeloded/sessionbay/internal/store"
)

// The folder of Claude Code that the login shell names is the one that is read, and also the one that
// the program is run for, whatever the daemon's own environment says.
func TestClaudeIsAskedForTheFolderThatIsRead(t *testing.T) {
	for name, c := range map[string]struct{ profile, own, state string }{
		"only in the profile":       {"export CLAUDE_CONFIG_DIR=\"$HOME/named\"\n", "", "named/.claude.json"},
		"another in the profile":    {"export CLAUDE_CONFIG_DIR=\"$HOME/named\"\n", "own", "named/.claude.json"},
		"taken back in the profile": {"unset CLAUDE_CONFIG_DIR\n", "own", ".claude.json"},
		"nowhere":                   {"", "", ".claude.json"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			t.Setenv("SHELL", "/bin/bash") // which macOS asks, for .profile
			if c.own != "" {
				t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(r.dir, c.own))
			}
			r.check(os.Mkdir(filepath.Join(r.dir, "named"), 0o700))
			r.check(os.WriteFile(filepath.Join(r.dir, ".profile"), []byte(c.profile), 0o600))
			fake, err := filepath.Abs("../agentconf/testdata/fake-claude.py")
			r.check(err)
			program := filepath.Join(r.dir, "bin", "claude")
			r.check(os.Remove(program))
			r.check(os.Symlink(fake, program))
			d, _ := r.serve()
			setup, err := d.hookSetup(r.dir, r.opts.Config, nil)
			r.check(err)
			agents := d.agentConfig(r.dir, r.opts.Config, setup, nil)
			for _, server := range []agentconf.ServerChange{{Name: "docs", Do: "add", URL: "https://example.com/mcp"}, {Name: "docs", Do: "remove"}} {
				changes := agentconf.Changes{store.HarnessClaude: {MCP: []agentconf.ServerChange{server}}}
				plan, err := agents.Preview(t.Context(), changes)
				r.check(err)
				if err := agents.Save(t.Context(), changes, plan.ID); err != nil {
					t.Fatalf("%s: %v", server.Do, err)
				}
				raw, err := os.ReadFile(filepath.Join(r.dir, c.state))
				if err != nil || strings.Contains(string(raw), "example.com") != (server.Do == "add") {
					t.Errorf("%s: %s %v", server.Do, raw, err)
				}
			}
			for _, other := range []string{".claude.json", "named/.claude.json", "own/.claude.json"} {
				if _, err := os.Stat(filepath.Join(r.dir, other)); other != c.state && err == nil {
					t.Errorf("%s was written too", other)
				}
			}
		})
	}
}
