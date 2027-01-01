package servers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
)

// farBell is another SessionBay with a bell, sessions that wait, and nothing else.
type farBell struct {
	t    *testing.T
	http *httptest.Server

	mu    sync.Mutex
	bells []notifier.Bell
	waits []string
	rang  chan struct{}
}

func (f *farBell) Transport() http.RoundTripper { return toHost{f.http.Listener.Addr().String()} }
func (f *farBell) Dial(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", f.http.Listener.Addr().String())
}

type toHost struct{ host string }

func (h toHost) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Host = h.host
	return http.DefaultTransport.RoundTrip(r)
}

func (f *farBell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case bellsPath:
		_ = json.NewEncoder(w).Encode(map[string]any{"items": f.bells})
	case listPath:
		needs := []map[string]string{}
		for _, key := range f.waits {
			needs = append(needs, map[string]string{"key": key})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"needs_you": needs, "sessions": []any{}})
	case bellsPath + "/ws":
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		rang := f.rang
		go func() {
			defer conn.Close()
			for {
				select {
				case <-rang:
					if conn.WriteMessage(websocket.TextMessage, []byte(`{}`)) != nil {
						return
					}
				case <-f.t.Context().Done():
					return
				}
			}
		}()
	default:
		f.t.Errorf("asked for %s", r.URL.Path)
	}
}

// set says what is there now, and rings.
func (f *farBell) set(waits []string, bells ...notifier.Bell) {
	f.mu.Lock()
	f.waits, f.bells = waits, bells
	f.mu.Unlock()
	select {
	case f.rang <- struct{}{}:
	default:
	}
}

func bellOf(id uint64, key string) notifier.Bell {
	return notifier.Bell{ID: id, Key: key, Asks: marker.Question, Title: key + " needs you", SessionID: "conv", LedgerID: "row", Timestamp: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}
}

// here is this SessionBay: a real ledger, bell and notifier, and a device that notes what it is sent.
type here struct {
	t      *testing.T
	far    *farBell
	ledger *store.Store
	bell   *notifier.InApp
	note   *notifier.Notifier
	alerts *Alerts
	state  string

	mu   sync.Mutex
	sent []notifier.Event
}

func (h *here) Send(_ context.Context, ev notifier.Event) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sent = append(h.sent, ev)
	return nil
}

func newHere(t *testing.T) *here {
	t.Helper()
	far := &farBell{t: t, rang: make(chan struct{}, 1)}
	far.http = httptest.NewServer(far)
	t.Cleanup(far.http.Close)
	ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if err := ledger.AddServer(store.Server{Key: "boxbox", ServerID: thereID, Name: "my-vm", Transport: store.TransportSSH, Credential: store.CredentialOwnKey}); err != nil {
		t.Fatal(err)
	}
	h := &here{t: t, far: far, ledger: ledger, state: filepath.Join(t.TempDir(), "attention.json")}
	h.restart()
	return h
}

// restart is a new daemon with the same data.
func (h *here) restart() {
	h.t.Helper()
	var err error
	if h.bell, err = notifier.NewInApp(0, h.ledger); err != nil {
		h.t.Fatal(err)
	}
	h.note = notifier.New(notifier.Config{Transports: []notifier.Transport{h.bell, h}, StatePath: h.state})
	h.alerts = &Alerts{Bell: h.bell, Notify: h.note.ObserveServer, Mark: h.ledger.MarkBell, Soon: 50 * time.Millisecond, Gap: time.Millisecond, Settled: 50 * time.Millisecond}
}

// connected follows the other server while do runs.
func (h *here) connected(do func()) {
	h.t.Helper()
	ctx, cancel := context.WithCancel(h.t.Context())
	var work sync.WaitGroup
	work.Go(func() { h.note.Run(ctx) })
	rows, err := h.ledger.Servers()
	if err != nil {
		h.t.Fatal(err)
	}
	work.Go(func() { h.alerts.Follow(ctx, rows[0], h.far) })
	do()
	cancel()
	work.Wait()
}

// want waits for these alerts in all and these bells, by their keys, and that no more come.
func (h *here) want(why, sent, bells string) {
	h.t.Helper()
	var gotSent, gotBells []string
	now := func() bool {
		gotSent, gotBells = nil, nil
		h.mu.Lock()
		for _, ev := range h.sent {
			gotSent = append(gotSent, ev.Key)
		}
		h.mu.Unlock()
		for _, bell := range h.bell.Recent(0) {
			gotBells = append(gotBells, bell.Key)
		}
		return strings.Join(gotSent, " ") == sent && strings.Join(gotBells, " ") == bells
	}
	for deadline := time.Now().Add(10 * time.Second); !now() && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	time.Sleep(150 * time.Millisecond) // time for what must not come
	if !now() {
		h.t.Fatalf("%s: sent %q, want %q; bells %q, want %q", why, gotSent, sent, gotBells, bells)
	}
}

func (h *here) marked(mark int64) {
	h.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		rows, err := h.ledger.Servers()
		if err != nil {
			h.t.Fatal(err)
		}
		if rows[0].BellMark == mark {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("the mark is %d, want %d", rows[0].BellMark, mark)
		}
	}
}

func TestAlertsOfAServerComeOnce(t *testing.T) {
	h := newHere(t)
	h.far.set([]string{"old"}, bellOf(1, "gone"), bellOf(2, "old"))
	h.connected(func() {
		h.marked(2)
		h.want("what waited before the server was added is in the bell and does not ring", "", "boxbox~old")
		h.far.set([]string{"old", "a"}, bellOf(1, "gone"), bellOf(2, "old"), bellOf(3, "a"))
		h.want("a new question", "boxbox~a", "boxbox~a boxbox~old")
	})
	if got := h.bell.Recent(1)[0]; got.Server != "boxbox" || got.Timestamp.Year() != 2020 || got.ID == 3 {
		t.Errorf("%+v", got)
	}
	if ev := h.sent[0]; ev.Server != "boxbox" || ev.ServerName != "my-vm" || ev.LedgerID != "row" {
		t.Errorf("%+v", ev)
	}

	// While the link was down, b was asked and answered, and c still waits.
	h.far.set([]string{"a", "c"}, bellOf(3, "a"), bellOf(4, "b"), bellOf(5, "c"))
	h.connected(func() {
		h.marked(5)
		h.want("after the link was down", "boxbox~a boxbox~c", "boxbox~c boxbox~a")
	})

	h.restart()
	h.connected(func() { h.want("after a restart", "boxbox~a boxbox~c", "boxbox~c boxbox~a") })

	// The user dismissed one here. It does not come back, and what was answered there goes.
	h.bell.Dismiss(h.bell.Recent(1)[0].ID)
	h.far.set([]string{"c"}, bellOf(3, "a"), bellOf(5, "c"))
	h.connected(func() { h.want("dismissed and answered", "boxbox~a boxbox~c", "") })

	h.alerts.Forget("boxbox")
	h.want("removed", "boxbox~a boxbox~c", "")
}

// A bell can ring a moment before the live list has what it tells of.
func TestABellThatIsAheadOfTheList(t *testing.T) {
	h := newHere(t)
	h.alerts.Soon = 300 * time.Millisecond
	h.connected(func() {
		h.marked(0)
		h.far.set(nil, bellOf(1, "a"))
		time.Sleep(100 * time.Millisecond)
		h.far.mu.Lock()
		h.far.waits = []string{"a"}
		h.far.mu.Unlock()
		h.want("ahead", "boxbox~a", "boxbox~a")
	})
}

func TestWhatAServerSaysIsMadePlain(t *testing.T) {
	h := newHere(t)
	h.far.set(nil)
	bad := bellOf(3, "a")
	bad.LedgerID, bad.SessionID, bad.Title, bad.Prompt, bad.Asks = "../../x", "a b", "x\x1b[31m\u202e", strings.Repeat("é", 9000), "newer"
	third := bellOf(4, "third")
	third.Server = "abcdef"
	h.connected(func() {
		h.marked(0)
		h.far.set([]string{"a", "third", "big"}, bad, third, bellOf(1<<60, "big"))
		h.want("hostile", "boxbox~a", "boxbox~a")
	})
	got := h.bell.Recent(1)[0]
	if got.LedgerID != "" || got.SessionID != "" || strings.ContainsAny(got.Title, "\x1b\u202e") || len([]rune(got.Prompt)) > maxBellText || got.Asks != marker.Dialog {
		t.Errorf("%+v", got)
	}
}

// A server can have a long history. None of it holds up what is asked right after.
func TestOldBellsHoldNothingUp(t *testing.T) {
	h := newHere(t)
	h.alerts.Soon = time.Hour
	var bells []notifier.Bell
	for id := range uint64(50) {
		bells = append(bells, bellOf(id+1, "old"+strconv.FormatUint(id, 10)))
	}
	limit := bellOf(60, "old limit")
	limit.Asks = notifier.Limited
	bells = append(bells, limit)
	h.far.set(nil, bells...)
	h.connected(func() {
		h.marked(60)
		h.far.set([]string{"a"}, append(bells, bellOf(61, "a"))...)
		h.want("right after", "boxbox~a", "boxbox~a")
	})
}

// A wait leaves the list for a while when a file cannot be read, or a finished agent goes on in the
// background.
func TestAWaitThatComesBack(t *testing.T) {
	h := newHere(t)
	h.alerts.Settled = time.Hour
	h.connected(func() {
		h.marked(0)
		h.far.set([]string{"a"}, bellOf(1, "a"))
		h.want("asked", "boxbox~a", "boxbox~a")
		h.far.set(nil, bellOf(1, "a"), bellOf(2, "b"))
		h.marked(2)
		h.want("neither waits now", "boxbox~a", "boxbox~a")
		h.far.set([]string{"a", "b"}, bellOf(1, "a"), bellOf(2, "b"))
		h.want("both are back", "boxbox~a boxbox~b", "boxbox~b boxbox~a")
	})
}

// failing is a ledger that cannot be written now and then.
type failing struct {
	*store.Store
	mu   sync.Mutex
	left int // writes until one fails
}

func (f *failing) AddBellFrom(server string, mark, id uint64, body []byte, keep int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left--; f.left == 0 {
		return errors.New("the disk is full")
	}
	return f.Store.AddBellFrom(server, mark, id, body, keep)
}

func TestAFailedWriteDoublesNothing(t *testing.T) {
	h := newHere(t)
	bell, err := notifier.NewInApp(0, &failing{Store: h.ledger, left: 2})
	if err != nil {
		t.Fatal(err)
	}
	h.bell, h.alerts.Bell = bell, bell
	h.connected(func() { h.marked(0) })
	h.far.set([]string{"a", "b"}, bellOf(1, "a"), bellOf(2, "b"))
	h.connected(func() { h.marked(1) })
	h.connected(func() { h.want("again", "boxbox~a boxbox~b", "boxbox~b boxbox~a") })
}

func TestTwoBellsOfOneWaitAreOne(t *testing.T) {
	h := newHere(t)
	h.connected(func() {
		h.marked(0)
		h.far.set([]string{"a"}, bellOf(1, "a"), bellOf(2, "a"))
		h.marked(2)
		h.want("rang twice there", "boxbox~a", "boxbox~a")
	})
}

func TestAServerThatRingsALot(t *testing.T) {
	h := newHere(t)
	if err := h.bell.Send(t.Context(), notifier.Event{Key: "own"}); err != nil {
		t.Fatal(err)
	}
	h.connected(func() { h.marked(0) })
	var bells []notifier.Bell
	var waits []string
	for id := range uint64(500) {
		key := "k" + strconv.FormatUint(id, 10)
		bells, waits = append(bells, bellOf(id+1, key)), append(waits, key)
	}
	long := bellOf(501, strings.Repeat("x", maxKey+1))
	h.far.set(append(waits, long.Key), append(bells, long)...)
	h.connected(func() { h.marked(500) })
	all := h.bell.Recent(0)
	if len(all) != 26 || all[len(all)-1].Key != "own" {
		t.Errorf("%d bells, the last %q", len(all), all[len(all)-1].Key)
	}
	if len(h.sent) > maxBells+1 {
		t.Errorf("%d alerts", len(h.sent))
	}
}

// silent takes a connection and never answers.
type silent struct {
	*farBell
	dialed chan struct{}
}

func (s silent) Dial(context.Context) (net.Conn, error) {
	here, there := net.Pipe()
	s.t.Cleanup(func() { _ = there.Close() })
	go func() { _, _ = io.Copy(io.Discard, there) }()
	close(s.dialed)
	return here, nil
}

func TestTheEndDoesNotWaitForAServer(t *testing.T) {
	h := newHere(t)
	ctx, cancel := context.WithCancel(t.Context())
	link, done := silent{h.far, make(chan struct{})}, make(chan struct{})
	go func() { defer close(done); h.alerts.Follow(ctx, store.Server{Key: "boxbox"}, link) }()
	<-link.dialed
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it waits")
	}
}

func TestBellsOfAServerThatIsGone(t *testing.T) {
	h := newHere(t)
	if err := errors.Join(h.bell.Send(t.Context(), notifier.Event{Key: "own"}), h.bell.Import("boxbox", 1, notifier.Bell{Key: "boxbox~a"}), h.ledger.RemoveServer("boxbox")); err != nil {
		t.Fatal(err)
	}
	h.sent = nil
	if _, err := New(Config{Ledger: h.ledger, Alerts: h.alerts}); err != nil {
		t.Fatal(err)
	}
	h.want("removed, but not to the end", "", "own")
}

// Where the bell is off, the devices still hear of it.
func TestAlertsWithoutABell(t *testing.T) {
	h := newHere(t)
	h.alerts.Bell = nil
	h.connected(func() {
		h.marked(0)
		h.far.set([]string{"a"}, bellOf(1, "a"))
		h.want("no bell", "boxbox~a", "")
	})
}

// The user can look at a finished turn there before this one took its bell: the wait is gone from the
// live list, so it gives no alert and no bell here.
func TestAWaitSeenThereGivesNothingHere(t *testing.T) {
	h := newHere(t)
	h.far.set(nil, bellOf(1, "gone"))
	h.connected(func() {
		h.marked(1)
		seen := bellOf(2, "seen")
		seen.Asks = marker.Message
		h.far.set(nil, bellOf(1, "gone"), seen)
		h.marked(2)
		h.want("seen there", "", "")
	})
}

// A kind that is off here gets no bell. The mark moves all the same, so none appears later.
func TestAKindThatIsOffHere(t *testing.T) {
	h := newHere(t)
	var off atomic.Value
	off.Store(marker.Question)
	h.alerts.Wants = func(asks marker.Kind, _ string) bool { return asks != off.Load() }
	h.connected(func() {
		h.marked(0)
		h.far.set([]string{"a"}, bellOf(1, "a"))
		h.marked(1)
		h.want("off", "boxbox~a", "") // the device of this test is not the notifier's to gate
		off.Store(marker.Dialog)
		newer := bellOf(2, "b")
		newer.Asks = "newer"
		h.far.set([]string{"a", "b"}, bellOf(1, "a"), newer)
		h.marked(2)
		h.want("on again: no old bell, and an unknown kind is a dialog", "boxbox~a boxbox~b", "")
		h.far.set([]string{"a", "b", "c"}, bellOf(1, "a"), newer, bellOf(3, "c"))
		h.want("the next one", "boxbox~a boxbox~b boxbox~c", "boxbox~c")
	})
}
