package daemon

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/client"
)

// A restart of the daemon, as each update does one: once it has ended, all streams are detached
// and the tmux server goes on, also while a program writes all the time.
func TestARestartDetachesTheStreamsBeforeTheDaemonEnds(t *testing.T) {
	r := newRig(t)
	t.Setenv("SHELL", "/bin/bash")
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-S", filepath.Join(r.dir, "run", "tmux.sock")}, args...)...).Output()
		r.check(err)
		return strings.TrimSpace(string(out))
	}
	d, stop := r.serve()
	api, err := client.Open(r.opts.DataDir)
	r.check(err)
	raw, err := api.Do(context.Background(), "POST", "/api/sessions", map[string]any{"shell": true, "cwd": filepath.Join(r.dir, "work")})
	r.check(err)
	var made struct{ Session struct{ ID string } }
	r.check(json.Unmarshal(raw, &made))
	server := tmux("display-message", "-p", "#{pid}")
	for round := range 3 {
		for i, name := range []string{"a", "b", "c", "slow"} {
			page := r.view(t, d, made.Session.ID, "view=own&cols=90&rows=30&viewer="+name+"-0123456789abcdef&idle_ms=0", name != "slow")
			r.waitFor("a snapshot", func() bool { _, _, n, _ := page.state(); return n > 0 })
			if round == 0 && i == 0 {
				page.typed("yes 0123456789012345678901234567890123456789\r")
			}
		}
		if got := len(strings.Fields(tmux("list-clients", "-F", "#{client_name}"))); got != 4 {
			t.Fatalf("round %d: %d clients", round, got)
		}
		stop()
		if left := tmux("list-clients", "-F", "#{client_name}"); left != "" {
			t.Fatalf("round %d: the daemon has ended, and tmux still has %q", round, left)
		}
		if now := tmux("display-message", "-p", "#{pid}"); now != server {
			t.Fatalf("round %d: tmux is %s and not %s", round, now, server)
		}
		d, stop = r.serve()
	}
}
