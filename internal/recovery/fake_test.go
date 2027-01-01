package recovery

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

var ctx = context.Background()

// host stands in for the supervisor: it keeps a real ledger, and its agents are entries in a
// map that a reboot empties.
type host struct {
	t     *testing.T
	path  string
	store *store.Store
	boot  int
	cfg   Config

	mu      sync.Mutex
	up      map[string]string // the live run of each session
	prompts map[string][]string
	tries   map[string]int
	fail    map[string]int // how many attempts fail; those after it succeed
	now     int
	most    int           // starts at the same time
	slow    time.Duration // how long a start takes
	reopen  func(id string)
	runs    int
}

func newHost(t *testing.T) *host {
	t.Helper()
	h := &host{t: t, path: filepath.Join(t.TempDir(), "ledger.db"), up: map[string]string{}, prompts: map[string][]string{},
		tries: map[string]int{}, fail: map[string]int{}}
	h.open()
	t.Cleanup(func() { h.store.Close() })
	return h
}

func (h *host) check(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *host) open() {
	h.t.Helper()
	var err error
	h.store, err = store.Open(h.path)
	h.check(err)
}

// daemon starts the daemon again, in the same boot.
func (h *host) daemon() *Recovery {
	h.t.Helper()
	h.check(h.store.Close())
	h.open()
	cfg := h.cfg
	cfg.Store, cfg.Supervisor = h.store, h
	cfg.Boot = procfs.Boot{ID: fmt.Sprint("boot-", h.boot), StartedAt: time.Now()}
	r, err := New(cfg)
	h.check(err)
	r.wait = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() == nil }
	return r
}

func (h *host) reboot() *Recovery {
	h.t.Helper()
	h.boot++
	h.up = map[string]string{}
	return h.daemon()
}

// noted is a daemon after a first start, in which nothing is recovered.
func (h *host) noted() {
	h.t.Helper()
	h.check(h.daemon().Note(ctx))
}

func (h *host) add(id string, change func(*store.Session)) {
	h.t.Helper()
	row := store.Session{ID: id, Agent: "any", Harness: store.HarnessClaude, PermissionMode: store.PermissionAsk, Cwd: "/", TmuxSession: id,
		ConversationID: "c-" + id, Label: "name of " + id}
	if change != nil {
		change(&row)
	}
	_, err := h.store.CreateLaunch(row, store.Run{ID: id + "-0", SessionID: id, Kind: store.RunLaunch, ConversationID: row.ConversationID}, nil)
	h.check(err)
	_, err = h.store.FinishStart(id, id+"-0")
	h.check(err)
	h.up[id] = id + "-0"
}

func (h *host) kill(id string) {
	h.t.Helper()
	_, err := h.store.AcceptKill(store.KillRequest{SessionID: id, RequestID: "k-" + id, Owner: "o"})
	h.check(err)
	_, err = h.store.CompleteKill(id, "o")
	h.check(err)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.up, id)
}

func (h *host) Reconcile(ctx context.Context) error {
	rows, err := h.store.ListSessions(store.Filter{}, 0, 0)
	for _, row := range rows {
		_, one := h.Settle(ctx, row.ID)
		err = errors.Join(err, one)
	}
	return err
}

func (h *host) Settle(_ context.Context, id string) (store.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, err := h.store.GetSession(id)
	if err != nil || row.State == store.StateDead || h.up[id] != "" {
		return row, err
	}
	run, err := h.store.LatestRun(id)
	if err != nil {
		return row, err
	}
	return h.store.MarkMissing(id, run.ID, row.State)
}

func (h *host) Reopen(_ context.Context, id, runID, prompt string) (supervisor.ResumeResult, error) {
	h.mu.Lock()
	h.tries[id]++
	h.now++
	h.most = max(h.most, h.now)
	h.runs++
	run := store.Run{ID: fmt.Sprint(id, "-", h.runs), SessionID: id, Kind: store.RunResume}
	fails := h.tries[id] <= h.fail[id]
	h.mu.Unlock()
	defer func() { h.mu.Lock(); h.now--; h.mu.Unlock() }()
	if h.reopen != nil {
		h.reopen(id)
	}
	time.Sleep(h.slow)
	if latest, err := h.store.LatestRun(id); err != nil || latest.ID != runID {
		return supervisor.ResumeResult{}, errors.Join(err, store.ErrRunChanged)
	}
	if _, err := h.store.BeginResume(store.StateDead, run); err != nil {
		return supervisor.ResumeResult{}, err
	}
	if fails {
		_, err := h.store.FailStart(id, run.ID)
		return supervisor.ResumeResult{}, errors.Join(errors.New("not now"), err)
	}
	h.mu.Lock()
	h.up[id] = run.ID
	h.prompts[id] = append(h.prompts[id], prompt)
	h.mu.Unlock()
	row, err := h.store.FinishStart(id, run.ID)
	return supervisor.ResumeResult{Session: row, RunID: run.ID}, err
}

// states maps each session of the last reboot to what became of it.
func (h *host) states() map[string]store.RecoveryState {
	h.t.Helper()
	items, err := h.store.BootRecoveries(ctx)
	h.check(err)
	out := map[string]store.RecoveryState{}
	for _, item := range items {
		out[item.SessionID] = item.State
	}
	return out
}

func (h *host) want(want map[string]store.RecoveryState) {
	h.t.Helper()
	got := h.states()
	for id, state := range want {
		if got[id] != state {
			h.t.Errorf("%s is %q, want %q", id, got[id], state)
		}
		if opened := h.up[id] != ""; opened != (state == store.RecoveryBack) {
			h.t.Errorf("%s is %s, open: %v", id, state, opened)
		}
	}
	if len(got) != len(want) {
		h.t.Errorf("got %v, want %v", got, want)
	}
}

func listed(t *testing.T, r *Recovery) map[string]Entry {
	t.Helper()
	all, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Entry{}
	for _, entry := range all {
		if _, twice := out[entry.Session.ID]; twice {
			t.Fatalf("%s is listed twice", entry.Session.ID)
		}
		out[entry.Session.ID] = entry
	}
	return out
}

func ids(entries map[string]Entry) []string {
	var out []string
	for id := range entries {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
