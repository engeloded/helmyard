package daemon

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// A shell lives on over a restart that applies a new configuration, and after a reboot a fresh
// one opens in its folder, with the program that is configured then.
func TestAShellSurvivesRestartAndReboot(t *testing.T) {
	r := newRig(t)
	t.Setenv("SHELL", "/bin/bash")
	_, stop := r.serve()
	ask := func(method, path string, in, out any) {
		t.Helper()
		c, err := client.Open(r.opts.DataDir)
		r.check(err)
		raw, err := c.Do(context.Background(), method, path, in)
		r.check(err)
		r.check(json.Unmarshal(raw, out))
	}
	var made struct {
		Session struct {
			ID      string
			Tmux    string `json:"tmux_session"`
			Harness store.Harness
		}
	}
	folder := filepath.Join(r.dir, "work")
	ask("POST", "/api/sessions", map[string]any{"shell": true, "cwd": folder}, &made)
	id := made.Session.ID
	typed := func(command string) string {
		t.Helper()
		out := filepath.Join(r.dir, "typed")
		_ = os.Remove(out)
		r.check(exec.Command("tmux", "-S", filepath.Join(r.dir, "run", "tmux.sock"), "send-keys", "-t", "="+made.Session.Tmux+":",
			"{ "+command+"; } > "+out+".new; mv "+out+".new "+out, "Enter").Run())
		r.waitFor("the shell", func() bool { _, err := os.Stat(out); return err == nil })
		raw, err := os.ReadFile(out)
		r.check(err)
		return strings.TrimSpace(string(raw))
	}
	pid := typed("kept=1; echo $$")

	var file struct {
		Text, Revision string
		Restart        struct {
			Needed, Available bool
			How               string
		}
	}
	ask("GET", "/api/config", nil, &file)
	ask("PUT", "/api/config", map[string]string{"text": file.Text + "shell: [bash, --norc]\n", "revision": file.Revision}, &file)
	if !file.Restart.Needed || file.Restart.Available || file.Restart.How == "" {
		t.Errorf("%+v", file.Restart)
	}
	stop()
	var err error
	r.opts.Config, err = config.Load(r.opts.ConfigPath, r.dir)
	r.check(err)
	d, stop := r.serve()
	if got := typed("echo $$ $kept"); got != pid+" 1" {
		t.Fatalf("after a restart %q, before %s", got, pid)
	}
	ask("GET", "/api/config", nil, &file)
	if file.Restart.Needed {
		t.Error("still not applied")
	}
	r.check(d.observe(context.Background()))
	if waits := d.Waits(); len(waits) != 0 {
		t.Errorf("a shell waits for the user: %+v", waits)
	}
	stop()

	r.killTmux()
	r.opts.Boot = procfs.Boot{ID: "second", StartedAt: time.Now()}
	d, stop = r.serve()
	r.waitFor("the shell again", func() bool {
		row, err := d.Store().GetSession(id)
		run, runErr := d.Store().LatestRun(id)
		return err == nil && runErr == nil && row.State == store.StateRunning && run.Kind == store.RunResume && len(run.Argv) == 2
	})
	if got := typed("echo [$kept]; pwd -P"); got != "[]\n"+folder {
		t.Errorf("%q", got)
	}
	stop()
}
