package daemon

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

// user is what a person has: the command line, the API with its token and a browser's
// WebSockets. The daemon is used through nothing else.
type user struct {
	*rig
	program string
	daemon  *Daemon
}

func (u *user) cli(args ...string) string {
	u.t.Helper()
	cmd := exec.Command(u.program, args...)
	cmd.Dir = filepath.Join(u.dir, "work")
	cmd.Env = []string{"HOME=" + u.dir, "SESSIONBAY_DATA_DIR=" + u.opts.DataDir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		u.t.Fatalf("sessionbay %v: %v: %s", args, err, out)
	}
	return string(out)
}

func (u *user) token() string {
	u.t.Helper()
	token, err := appdir.ReadToken(u.opts.DataDir)
	u.check(err)
	return token
}

func (u *user) get(path string, into any) {
	u.t.Helper()
	req, err := http.NewRequest("GET", "http://"+u.daemon.Addr()+path, nil)
	u.check(err)
	req.Header.Set("X-SessionBay-Token", u.token())
	res, err := http.DefaultClient.Do(req)
	u.check(err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	u.check(err)
	if res.StatusCode != 200 || json.Unmarshal(raw, into) != nil {
		u.t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
	}
}

func (u *user) snapshot() (out api.Snapshot) {
	u.t.Helper()
	u.get("/api/sessions/derived", &out)
	return out
}

func (u *user) bells() int {
	u.t.Helper()
	var out struct{ Items []any }
	u.get("/api/notifications", &out)
	return len(out.Items)
}

func (u *user) session(id string) (out api.Session) {
	u.t.Helper()
	var got struct{ Session api.Session }
	u.get("/api/sessions/"+id, &got)
	return got.Session
}

func (u *user) socket(path, protocol string) *websocket.Conn {
	u.t.Helper()
	dialer := websocket.Dialer{Subprotocols: []string{protocol, "sessionbay-token." + u.token()}}
	conn, _, err := dialer.Dial("ws://"+u.daemon.Addr()+path, nil)
	u.check(err)
	u.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// typeIn types a line into the session's terminal, as the web terminal does.
func (u *user) typeIn(id, line string) {
	u.t.Helper()
	conn := u.socket("/api/sessions/"+id+"/terminal?cols=100&rows=30&viewer=acceptance-viewer&idle_ms=0", "terminal")
	var drawn atomic.Bool
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
			drawn.Store(true)
		}
	}()
	u.waitFor("the terminal", drawn.Load)
	u.check(conn.WriteMessage(websocket.BinaryMessage, []byte(line+"\r")))
	// The answer to a ping says that the input before it has reached the terminal.
	u.check(conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`)))
}

// feed is what /api/ws said last.
func (u *user) feed() func() api.Snapshot {
	u.t.Helper()
	conn := u.socket("/api/ws", "sessionbay")
	var last atomic.Pointer[api.Snapshot]
	go func() {
		for {
			var message struct{ Data api.Snapshot }
			if conn.ReadJSON(&message) != nil {
				return
			}
			last.Store(&message.Data)
		}
	}()
	return func() api.Snapshot {
		if got := last.Load(); got != nil {
			return *got
		}
		return api.Snapshot{}
	}
}

// The plan's "done when": a wrapped agent starts, asks a question that shows as "needs
// you", and resumes after a daemon restart.
func TestAcceptance(t *testing.T) {
	goEnv := os.Environ() // before the rig moves the home, where Go keeps its caches
	for name, c := range map[string]struct {
		agent  string
		asks   marker.Kind
		resume string
	}{
		"claude": {"wrapped", marker.Question, "--resume"},
		"codex":  {"wrapped-codex", marker.Dialog, "resume"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			u := &user{rig: r, program: buildProgram(t, r, goEnv)}
			t.Setenv(cliEnv, u.program)
			u.cli("hooks", "install", "--claude-settings", filepath.Join(r.dir, ".claude", "settings.json"),
				"--codex-hooks", filepath.Join(r.dir, ".codex", "hooks.json"))
			var stop func()
			u.daemon, stop = r.serve()

			id, _, _ := strings.Cut(u.cli("launch", "--agent", c.agent, "--label", "mine", "--", "hello"), "\n")
			r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
			first := r.starts()[0]
			r.waitFor("its conversation", func() bool { return u.session(id).SessionID == first.Conversation })
			said := u.feed()

			u.typeIn(id, "ask")
			r.waitFor("needs you", func() bool { return len(u.snapshot().NeedsYou) == 1 })
			wait := u.snapshot().NeedsYou[0]
			if wait.LedgerID != id || wait.Asks != c.asks || wait.Outside || wait.Name != "mine" || !strings.Contains(wait.Prompt, "Merge now?") ||
				wait.GroupKey != "folder:"+filepath.Join(r.dir, "work") {
				t.Fatalf("wait = %+v", wait)
			}
			r.waitFor("the bell", func() bool { return u.bells() == 1 })
			r.waitFor("the feed", func() bool { return len(said().NeedsYou) == 1 && said().NeedsYou[0].Key == wait.Key })

			stop()
			u.daemon, _ = r.serve()
			after := u.snapshot()
			if len(after.NeedsYou) != 1 || after.NeedsYou[0].Key != wait.Key || len(after.Sessions) != 1 || after.Sessions[0].ID != id ||
				after.Sessions[0].State != store.StateRunning {
				t.Fatalf("after a restart: %+v", after)
			}
			said = u.feed()
			r.waitFor("the feed again", func() bool { return len(said().NeedsYou) == 1 })
			time.Sleep(2 * watchEvery)
			if u.bells() != 1 || len(r.starts()) != 1 {
				t.Fatalf("%d alerts and %d starts after a restart", u.bells(), len(r.starts()))
			}

			u.typeIn(id, "answer")
			r.waitFor("the answer", func() bool { return len(u.snapshot().NeedsYou) == 0 && len(said().NeedsYou) == 0 })

			u.typeIn(id, "exit")
			r.waitFor("the end of the agent", func() bool { return u.session(id).AgentExited })
			if !u.session(id).Resumable {
				t.Fatal("not resumable")
			}
			u.cli("resume", id)
			r.waitFor("the agent again", func() bool { return len(r.starts()) == 2 })
			second := r.starts()[1]
			if i := slices.Index(second.Args, c.resume); i < 0 || second.Args[i+1] != first.Conversation {
				t.Fatalf("resumed with %q", second.Args)
			}
			r.waitFor("a running session", func() bool { s := u.session(id); return s.State == store.StateRunning && !s.AgentExited })

			// A helper, started from inside the session, arranges itself.
			u.typeIn(id, "cli launch --agent "+c.agent+" --label helper -- hi")
			r.waitFor("the helper", func() bool { return len(r.starts()) == 3 })
			var helper api.Live
			r.waitFor("the helper in the snapshot", func() bool {
				for _, s := range u.snapshot().Sessions {
					if s.Label == "helper" && s.SessionID != "" {
						helper = s
						return true
					}
				}
				return false
			})
			if helper.ParentID != id || helper.HelperOf != id || helper.GroupKey != "parent_session:"+id {
				t.Fatalf("helper = %+v", helper)
			}
			u.typeIn(helper.ID, "cli group team")
			r.waitFor("its group", func() bool { return u.session(helper.ID).GroupKey == "name:team" })
			u.typeIn(helper.ID, "cli recovery continue")
			r.waitFor("its setting", func() bool { return u.session(helper.ID).Recovery == store.RecoveryContinue })

			if out := u.cli("list"); !strings.Contains(out, "helper") || !strings.Contains(out, "mine") {
				t.Errorf("list: %s", out)
			}
			u.cli("stop", helper.ID)
			u.cli("stop", id)
			if len(u.snapshot().NeedsYou) != 0 || u.bells() != 1 {
				t.Errorf("something waits at the end")
			}
		})
	}
}
