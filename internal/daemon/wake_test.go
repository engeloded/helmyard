package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// onlyWakes lets the loops run for nothing but a change.
func onlyWakes(t *testing.T) {
	watch, reconcile := watchEvery, reconcileEvery
	watchEvery, reconcileEvery = time.Hour, time.Hour
	t.Cleanup(func() { watchEvery, reconcileEvery = watch, reconcile })
}

// says writes what the Claude with that pid says of itself, in one step.
func (r *rig) says(pid int, change map[string]any) {
	r.t.Helper()
	path := filepath.Join(r.dir, ".claude", "sessions", fmt.Sprintf("%d.json", pid))
	raw, err := os.ReadFile(path)
	r.check(err)
	fields := map[string]any{}
	r.check(json.Unmarshal(raw, &fields))
	fields["statusUpdatedAt"] = time.Now().UnixMilli()
	for name, value := range change {
		fields[name] = value
	}
	raw, err = json.Marshal(fields)
	r.check(err)
	r.check(os.WriteFile(path+".new", raw, 0o600))
	r.check(os.Rename(path+".new", path))
}

func (r *rig) launch(d *Daemon, agent string) store.Session {
	r.t.Helper()
	spec, err := r.opts.Config.Resolve(r.t.Context(), agent)
	r.check(err)
	row, err := d.Supervisor().Launch(r.t.Context(), supervisor.LaunchRequest{Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "hello"})
	r.check(err)
	return row
}

// Each of these is the only thing that changes, and no loop comes by on its own.
func TestEachChangeShowsByItself(t *testing.T) {
	onlyWakes(t)
	r := newRig(t)
	d, _ := r.serve()
	u := &user{rig: r, daemon: d}
	row := r.launch(d, "wrapped")
	now := func() api.Live {
		for _, one := range u.snapshot().Sessions {
			if one.ID == row.ID {
				return one
			}
		}
		return api.Live{}
	}
	shows := func(what string, ok func(api.Live) bool) {
		t.Helper()
		r.waitFor(what, func() bool { return ok(now()) })
	}
	stands := func(as watcher.Activity) func(api.Live) bool {
		return func(one api.Live) bool { return one.Activity == as }
	}
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	agent := r.starts()[0]
	shows("the launch", func(one api.Live) bool { return one.State == store.StateRunning && one.SessionID == agent.Conversation })

	r.says(agent.PID, map[string]any{"status": "busy"})
	shows("a turn", stands(watcher.Working))

	r.says(agent.PID, map[string]any{"status": "waiting", "waitingFor": "permission prompt"})
	shows("a dialog", stands(watcher.NeedsYou))

	r.says(agent.PID, map[string]any{"status": "idle", "waitingFor": ""})
	shows("its answer", stands(watcher.Idle))

	payload, err := json.Marshal(map[string]any{"session_id": agent.Conversation, "cwd": row.Cwd, "hook_event_name": "Stop",
		"transcript_path": filepath.Join(r.dir, ".claude", "projects", "p", agent.Conversation+".jsonl")})
	r.check(err)
	r.check(marker.Report(store.HarnessClaude, payload, marker.Options{DataDir: r.opts.DataDir, SessionID: row.ID,
		ConfigDir: filepath.Join(r.dir, ".claude"), Now: time.Now}))
	shows("the end of a turn", stands(watcher.Finished))

	r.send(d, "PATCH", "/api/sessions/"+row.ID, `{"label":"renamed"}`)
	shows("a name", func(one api.Live) bool { return one.Label == "renamed" })

	const next = "0b8fd1f2-52e7-4d0c-9d6c-0c5c2f3d7a11"
	r.says(agent.PID, map[string]any{"sessionId": next})
	shows("another conversation", func(one api.Live) bool { return one.SessionID == next })

	r.check(syscall.Kill(agent.PID, syscall.SIGTERM))
	shows("the end of the agent", func(one api.Live) bool { return one.AgentExited })
}

func TestATurnOfCodexShowsByItself(t *testing.T) {
	onlyWakes(t)
	r := newRig(t)
	d, _ := r.serve()
	u := &user{rig: r, daemon: d}
	row := r.launch(d, "wrapped-codex")
	stands := func() watcher.Activity {
		for _, one := range u.snapshot().Sessions {
			if one.ID == row.ID && one.SessionID != "" {
				return one.Activity
			}
		}
		return ""
	}
	r.waitFor("its conversation", func() bool { return stands() == watcher.Idle })
	files, err := filepath.Glob(filepath.Join(r.dir, ".codex", "sessions", "*", "*", "*", "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	event := func(kind string) {
		r.check(appendTo(files[0], fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":%q}}`, time.Now().UTC().Format(time.RFC3339Nano), kind)))
	}
	event("task_started")
	r.waitFor("a turn", func() bool { return stands() == watcher.Working })
	event("turn_aborted")
	r.waitFor("its end", func() bool { return stands() == watcher.Idle })
}

func TestAShellThatEndsGoesAwayByItself(t *testing.T) {
	onlyWakes(t)
	r := newRig(t)
	d, _ := r.serve()
	u := &user{rig: r, daemon: d}
	row, err := d.Supervisor().Launch(t.Context(), supervisor.LaunchRequest{Agent: r.opts.Config.ShellSpec(), Cwd: filepath.Join(r.dir, "work")})
	r.check(err)
	r.waitFor("the shell", func() bool { return len(u.snapshot().Sessions) == 1 })
	u.typeIn(row.ID, "exit")
	r.waitFor("its end", func() bool { return len(u.snapshot().Sessions) == 0 })
}

// A look writes to the ledger and adds files to watch. Neither may have it look again for ever.
func TestNothingChangesAndNobodyLooks(t *testing.T) {
	onlyWakes(t)
	r := newRig(t)
	d, err := Start(t.Context(), r.opts)
	r.check(err)
	var looks atomic.Int64
	read := d.claudes.read
	d.claudes.read = func(dir string) map[string]harness.ClaudeProcess { looks.Add(1); return read(dir) }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); r.check(<-done) }()
	r.launch(d, "wrapped")
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	r.says(r.starts()[0].PID, map[string]any{"status": "waiting", "waitingFor": "permission prompt"})
	r.waitFor("the dialog", func() bool { return len(d.Waits()) == 1 })
	// What the start set off comes to an end, and then it is quiet.
	r.waitFor("a rest", func() bool {
		before := looks.Load()
		time.Sleep(time.Second)
		return before > 0 && looks.Load() == before
	})
}

func TestWithoutWatchingFilesTheTickShowsIt(t *testing.T) {
	r := newRig(t)
	d, err := Start(t.Context(), r.opts)
	r.check(err)
	r.check(d.wake.close())
	d.wake.files = nil
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() { cancel(); r.check(<-done) }()
	row := r.launch(d, "wrapped")
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	u := &user{rig: r, daemon: d}
	r.says(r.starts()[0].PID, map[string]any{"status": "busy"})
	r.waitFor("a turn", func() bool {
		all := u.snapshot().Sessions
		return len(all) == 1 && all[0].ID == row.ID && all[0].Activity == watcher.Working && !all[0].ActivityHeld
	})
}

func TestABurstIsOneLook(t *testing.T) {
	onlyWakes(t)
	w := &waker{look: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	looks := make(chan time.Time, 1000)
	again := atomic.Int64{}
	go w.loop(ctx, nil, func() time.Duration {
		looks <- time.Now()
		return time.Duration(again.Swap(0))
	})
	time.Sleep(2 * lookPause) // it rests
	began := time.Now()
	for time.Since(began) < 4*lookPause {
		signal(w.look)
		time.Sleep(time.Millisecond)
	}
	first := <-looks
	if waited := first.Sub(began); waited >= lookPause {
		t.Errorf("the first change waited %s", waited)
	}
	time.Sleep(2 * lookPause)
	if n := 1 + len(looks); n < 3 || n > 6 {
		t.Errorf("%d looks", n)
	}
	for len(looks) > 0 {
		<-looks
	}
	// One can want another although nothing changes.
	again.Store(int64(time.Millisecond))
	signal(w.look)
	for range 2 {
		select {
		case <-looks:
		case <-time.After(10 * time.Second):
			t.Fatal("no look")
		}
	}
}

// A file that is replaced is another one, which is not watched yet.
func TestAReplacedFileIsWatchedAgain(t *testing.T) {
	dir := t.TempDir()
	w := newWaker(filepath.Join(dir, "markers"), filepath.Join(dir, "exits"))
	if w.files == nil {
		t.Fatal("files cannot be watched")
	}
	defer w.close()
	go w.run(t.Context())
	path := filepath.Join(dir, "t.jsonl")
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(name, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	told := func(what string) {
		t.Helper()
		select {
		case <-w.look:
		case <-time.After(10 * time.Second):
			t.Fatal("not told: " + what)
		}
	}
	paths := map[string]bool{path: true, filepath.Join(dir, "missing.jsonl"): true}
	w.want(paths) // not there yet
	write(path)
	w.want(paths)
	told("it is there now")
	write(path + ".new")
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	told("it was replaced")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		drain(w.look)
		w.want(paths)
		if w.mu.Lock(); w.watched[path] {
			w.mu.Unlock()
			break
		}
		w.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("it is not watched again")
		}
	}
	if w.warned {
		t.Error("a file that is missing is no reason to warn")
	}
	w.want(nil)
	if len(w.files.WatchList()) != 0 || errors.Is(w.files.Close(), os.ErrClosed) {
		t.Errorf("still watched: %v", w.files.WatchList())
	}
}

func TestAClaudeThatLeavesItsConversation(t *testing.T) {
	said := map[string]harness.ClaudeProcess{"one": {PID: 1}}
	c := &claudes{configDir: func(store.Session) string { return "dir" }, read: func(string) map[string]harness.ClaudeProcess { return said }}
	rows := []store.Session{{ID: "s", Harness: store.HarnessClaude, State: store.StateRunning, ConversationID: "one"},
		{ID: "x", Harness: store.HarnessCodex, State: store.StateRunning, ConversationID: "two"}}
	left := func() bool { c.begin(rows); return c.left(rows) }
	if left() {
		t.Error("it is there")
	}
	said = map[string]harness.ClaudeProcess{"next": {PID: 1}}
	if !left() || left() {
		t.Error("that it left is told once")
	}
}

// However long a look takes, the next one comes as soon as the tick would have it.
func TestSlowLooksAreNotFarApart(t *testing.T) {
	for took, want := range map[time.Duration]time.Duration{
		0: lookPause, 100 * time.Millisecond: 400 * time.Millisecond, 600 * time.Millisecond: time.Second, time.Minute: time.Second,
	} {
		if got := pauseAfter(took); got != want {
			t.Errorf("after %s: %s, want %s", took, got, want)
		}
	}
}

// Codex makes the folder of a day with its first conversation, which can be there before the folder is watched.
func TestTheFolderOfANewDayWakes(t *testing.T) {
	dir := t.TempDir()
	w := newWaker(filepath.Join(dir, "markers"), filepath.Join(dir, "exits"))
	defer w.close()
	go w.run(t.Context())
	w.want(map[string]bool{dir: true})
	drain(w.look)
	if err := os.Mkdir(filepath.Join(dir, "07"), 0o700); err != nil {
		t.Fatal(err)
	}
	for what, woken := range map[string]chan struct{}{"the look": w.look, "Reconcile": w.settle} {
		select {
		case <-woken:
		case <-time.After(10 * time.Second):
			t.Errorf("%s is not woken", what)
		}
	}
}

func TestAWakerWithoutItsFolderLeavesNothingOpen(t *testing.T) {
	watches := func() (n int) {
		files, _ := filepath.Glob("/proc/self/fd/*") // none on a Mac
		for _, file := range files {
			if to, err := os.Readlink(file); err == nil && to == "anon_inode:inotify" {
				n++
			}
		}
		return n
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before := watches()
	w := newWaker(filepath.Join(file, "markers"), "")
	if w.files != nil || !w.warned || watches() != before {
		t.Errorf("files %v, warned %t, %d watches, before %d", w.files, w.warned, watches(), before)
	}
}
