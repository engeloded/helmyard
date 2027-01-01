package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
)

// viewing is one page at a terminal, in either view: it keeps what it was sent.
type viewing struct {
	t    *testing.T
	conn *websocket.Conn
	own  bool

	writing sync.Mutex

	mu        sync.Mutex
	acks      bool
	shown     strings.Builder
	received  int // bytes of the terminal
	unacked   int
	snapshots int
	ended     error
}

func (r *rig) view(t *testing.T, d *Daemon, session, query string, acks bool) *viewing {
	t.Helper()
	token, err := appdir.ReadToken(r.opts.DataDir)
	r.check(err)
	dialer := websocket.Dialer{Subprotocols: []string{"terminal", "sessionbay-token." + token}}
	conn, _, err := dialer.Dial("ws://"+d.Addr()+"/api/sessions/"+session+"/terminal?"+query, nil)
	r.check(err)
	v := &viewing{t: t, conn: conn, own: strings.Contains(query, "view=own"), acks: acks}
	done := make(chan struct{})
	go v.follow(done)
	t.Cleanup(func() {
		_ = conn.Close()
		<-done
	})
	return v
}

func (v *viewing) follow(done chan struct{}) {
	defer close(done)
	for {
		kind, data, err := v.conn.ReadMessage()
		v.mu.Lock()
		if err != nil {
			v.ended = err
			v.mu.Unlock()
			return
		}
		ack := 0
		if kind == websocket.BinaryMessage {
			v.shown.Write(data)
			v.received += len(data)
			if v.acks {
				ack = len(data)
			} else {
				v.unacked += len(data)
			}
		} else if strings.Contains(string(data), `"type":"snapshot"`) {
			v.snapshots++
		}
		v.mu.Unlock()
		if ack > 0 && v.own {
			v.say(fmt.Sprintf(`{"type":"ack","bytes":%d}`, ack))
		}
	}
}

// send is for input, say for the other messages. A connection that has ended shows in ended.
func (v *viewing) send(kind int, data string) {
	v.writing.Lock()
	defer v.writing.Unlock()
	_ = v.conn.WriteMessage(kind, []byte(data))
}

func (v *viewing) typed(data string) { v.send(websocket.BinaryMessage, data) }
func (v *viewing) say(data string)   { v.send(websocket.TextMessage, data) }

func (v *viewing) state() (shown string, received, snapshots int, ended error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.shown.String(), v.received, v.snapshots, v.ended
}

func (v *viewing) has(text string) func() bool {
	return func() bool {
		shown, _, _, _ := v.state()
		return strings.Contains(shown, text)
	}
}

// takes acks all that came, and all that comes.
func (v *viewing) takes() {
	v.mu.Lock()
	n := v.unacked
	v.unacked, v.acks = 0, true
	v.mu.Unlock()
	v.say(fmt.Sprintf(`{"type":"ack","bytes":%d}`, n))
}

// The terminal's WebSocket against a real tmux: both views of a shell.
func TestTheTerminalOverItsWebSocket(t *testing.T) {
	r := newRig(t)
	t.Setenv("SHELL", "/bin/bash")
	d, _ := r.serve()
	api, err := client.Open(r.opts.DataDir)
	r.check(err)
	raw, err := api.Do(context.Background(), "POST", "/api/sessions", map[string]any{"shell": true, "cwd": filepath.Join(r.dir, "work")})
	r.check(err)
	var made struct {
		Session struct {
			ID   string
			Tmux string `json:"tmux_session"`
		}
	}
	r.check(json.Unmarshal(raw, &made))
	id := made.Session.ID
	tmux := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", filepath.Join(r.dir, "run", "tmux.sock")}, args...)...).Output()
		r.check(err)
		return strings.TrimSpace(string(out))
	}
	width := func(want string) {
		t.Helper()
		r.waitFor("a width of "+want, func() bool {
			return tmux("display-message", "-p", "-t", "="+made.Session.Tmux+":", "#{window_width}") == want
		})
	}
	const desk = "view=own&cols=90&rows=30&viewer=desk-0123456789abcdef&idle_ms=0"

	page := r.view(t, d, id, desk, true)
	r.waitFor("a snapshot", func() bool { _, _, n, _ := page.state(); return n > 0 })
	width("90")
	page.typed("echo typed-$((6*7))\r")
	r.waitFor("what was typed", page.has("typed-42"))
	page.say(`{"type":"paste","text":"echo pasted-$((2+3))"}`)
	page.typed("\r")
	r.waitFor("what was pasted", page.has("pasted-5"))
	page.say(`{"type":"resize","cols":100,"rows":30,"claim":true}`)
	width("100")

	// Take-over between the views: the one used last has the window.
	old := r.view(t, d, id, "cols=60&rows=20&viewer=old-0123456789abcdef&idle_ms=0", false)
	width("60")
	page.typed("\r")
	width("100")
	old.typed("echo old-$((4+4))\r")
	width("60")
	r.waitFor("the old view's input in both", func() bool { return old.has("old-8")() && page.has("old-8")() })
	page.say(`{"type":"resize","cols":100,"rows":30,"claim":true}`)
	width("100")

	// A page that takes nothing gets no more than its window, and holds up neither the program
	// nor the others.
	slow := r.view(t, d, id, "view=own&cols=80&rows=24&viewer=slow-0123456789abcdef&idle_ms=3600000", false)
	r.waitFor("its snapshot", func() bool { _, _, n, _ := slow.state(); return n > 0 })
	page.typed("seq 1 300000; echo end-$((1+1))\r")
	r.waitFor("the end of the output", page.has("end-2"))
	time.Sleep(200 * time.Millisecond)
	if _, received, _, ended := slow.state(); received > 800<<10 || ended != nil {
		t.Fatalf("the slow page was sent %d bytes (%v)", received, ended)
	}
	slow.takes()
	r.waitFor("the slow page to catch up", slow.has("end-2"))

	// The page attaches again: its earlier connection ends, and it starts with a snapshot.
	again := r.view(t, d, id, desk, true)
	r.waitFor("the earlier connection's end", func() bool { _, _, _, ended := page.state(); return ended != nil })
	r.waitFor("a snapshot with the history", func() bool { _, _, n, _ := again.state(); return n > 0 && again.has("end-2")() })
	again.typed("echo back-$((5*5))\r")
	r.waitFor("typing after a reconnect", again.has("back-25"))
	width("90")

	tmux("kill-session", "-t", "="+made.Session.Tmux)
	for name, v := range map[string]*viewing{"own": again, "slow": slow, "old": old} {
		r.waitFor("the end of the "+name+" view", func() bool { _, _, _, ended := v.state(); return ended != nil })
		if _, _, _, ended := v.state(); !websocket.IsCloseError(ended, 4001) {
			t.Errorf("%s: %v", name, ended)
		}
	}
}
