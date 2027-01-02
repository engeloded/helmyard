package daemon

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (u *user) rename(id, label string) {
	u.t.Helper()
	req, err := http.NewRequest("PATCH", "http://"+u.daemon.Addr()+"/api/sessions/"+id, bytes.NewBufferString(`{"label":"`+label+`"}`))
	u.check(err)
	req.Header.Set("X-SessionBay-Token", u.token())
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	u.check(err)
	defer res.Body.Close()
	if res.StatusCode != 200 {
		u.t.Fatalf("rename: %d", res.StatusCode)
	}
}

// A name given here reaches the agent with its next message, and one given in the agent shows in the
// live list.
func TestNamesGoBothWays(t *testing.T) {
	goEnv := os.Environ() // before the rig moves the home, where Go keeps its caches
	r := newRig(t)
	u := &user{rig: r, program: buildProgram(t, r, goEnv)}
	var stop func()
	u.daemon, stop = r.serve()
	defer stop()
	id, _, _ := strings.Cut(u.cli("launch", "--agent", "wrapped", "--label", "first", "--", "hello"), "\n")
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	listed := func() string {
		for _, s := range u.snapshot().Sessions {
			if s.ID == id {
				return s.Label
			}
		}
		return ""
	}
	r.waitFor("the session", func() bool { return listed() == "first" })
	waiting := filepath.Join(r.opts.DataDir, "names", id+".json")

	u.rename(id, "second")
	r.waitFor("the name to wait for a message", func() bool { _, err := os.Stat(waiting); return err == nil })
	u.typeIn(id, "message")
	r.waitFor("Claude to take it", func() bool { _, err := os.Stat(waiting); return os.IsNotExist(err) })
	if got := listed(); got != "second" {
		t.Fatalf("label %q", got)
	}

	u.typeIn(id, "rename third")
	r.waitFor("the name of the agent in the live list", func() bool { return listed() == "third" })
}
