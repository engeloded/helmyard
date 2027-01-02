package servers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

// valve is a network between two ends. Shut, it passes nothing on and says nothing: every connection
// stays open, as when a VPN goes off.
type valve struct {
	at    net.Addr
	shut  atomic.Bool
	taken atomic.Int32
}

func newValve(t *testing.T, to string) *valve {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v := &valve{at: listener.Addr()}
	var mu sync.Mutex
	open := []io.Closer{listener}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, one := range open {
			_ = one.Close()
		}
	})
	go func() {
		for {
			here, err := listener.Accept()
			if err != nil {
				return
			}
			v.taken.Add(1)
			there, err := net.Dial("tcp", to)
			if err != nil {
				_ = here.Close()
				continue
			}
			mu.Lock()
			open = append(open, here, there)
			mu.Unlock()
			// What was under way when it was shut is lost, and that connection stays dead.
			dead := &atomic.Bool{}
			go v.pass(here, there, dead)
			go v.pass(there, here, dead)
		}
	}()
	return v
}

func (v *valve) pass(from, to net.Conn, dead *atomic.Bool) {
	raw := make([]byte, 32<<10)
	for {
		n, err := from.Read(raw)
		if v.shut.Load() {
			dead.Store(true)
		}
		if dead.Load() {
			if err != nil {
				return
			}
			continue
		}
		if n > 0 {
			_, _ = to.Write(raw[:n])
		}
		if err != nil {
			_ = to.Close()
			return
		}
	}
}

// The VPN goes off: nothing ends the connection, and nothing comes through it any more.
func TestASilentNetworkIsNoticedAndComesBack(t *testing.T) {
	r := newRealSSH(t)
	t.Parallel()
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == peer.ConnectPath {
			_, _ = io.WriteString(w, `{"secret":"s","hello":{"level":1,"server_id":"`+thereID+`"}}`+"\n")
			_ = http.NewResponseController(w).Flush()
			<-q.Context().Done()
			return
		}
		_, _ = io.WriteString(w, "from there")
	}))
	t.Cleanup(daemon.Close)
	program := r.write("sessionbay", fmt.Sprintf("#!/bin/sh\n%s=%s exec %s\n", bridgeEnv, daemon.Listener.Addr(), must(os.Executable())), 0o700)
	key, public := r.key("key")
	if err := authkeys.Add(r.keys, must(authkeys.Line(program, authkeys.Entry{ID: "0123456789abcdef", Name: "laptop"}, public))); err != nil {
		t.Fatal(err)
	}
	// ssh takes the way through the valve to the same server.
	config := string(must(os.ReadFile(filepath.Join(r.dir, "ssh_config"))))
	_, rest, _ := strings.Cut(config, " Port ")
	port, _, _ := strings.Cut(rest, "\n")
	way := newValve(t, "127.0.0.1:"+port)
	r.write("ssh_config", strings.Replace(config, " Port "+port, fmt.Sprintf(" HostKeyAlias [127.0.0.1]:%s\n Port %d", port, way.at.(*net.TCPAddr).Port), 1), 0o600)

	h := runHub(t, Config{Transport: func(store.Server) (Transport, error) {
		return SSH{Program: r.client, Address: "box", KeyFile: key}, nil
	}})
	h.wait(t, Online)

	way.shut.Store(true)
	began := time.Now()
	asked := make(chan time.Duration, 1)
	go func() { // something the user did meanwhile
		through, err := h.Open("boxbox", false)
		if err == nil {
			var response *http.Response
			if response, err = (&http.Client{Transport: through}).Get("http://server/api/sessions"); err == nil {
				_ = response.Body.Close()
			}
		}
		if err == nil {
			t.Error("an answer through a dead link")
		}
		asked <- time.Since(began)
	}()
	for h.Status()[0].State == Online && time.Since(began) < 2*noticed {
		time.Sleep(10 * time.Millisecond)
	}
	h.wait(t, Offline)
	if took := time.Since(began); took > noticed {
		t.Errorf("noticed only after %v", took)
	}
	if took := <-asked; took > noticed+2*time.Second {
		t.Errorf("a request hung for %v", took)
	}
	if _, err := h.Open("boxbox", false); err != ErrOffline {
		t.Errorf("%v", err)
	}

	// An attempt hangs now. A click does not wait for its end.
	for tries := way.taken.Load(); way.taken.Load() == tries; time.Sleep(10 * time.Millisecond) {
		if time.Since(began) > time.Minute {
			t.Fatal("it does not try again")
		}
	}
	time.Sleep(patience)
	way.shut.Store(false)
	back := time.Now()
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, Online)
	if took := time.Since(back); took > 5*time.Second {
		t.Errorf("a click took %v", took)
	}
}

// noticed is how long a dead link can look alive. The documentation says so.
const noticed = 21 * time.Second

func runHub(t *testing.T, cfg Config) *Hub {
	t.Helper()
	cfg.Ledger = &ledger{rows: []store.Server{{Key: "boxbox", ServerID: thereID, Name: "Box", Credential: store.CredentialOwnKey}}}
	cfg.SelfID, cfg.DataDir = selfID, t.TempDir()
	h, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("the hub does not end")
		}
	})
	return h
}

// surroundings are the addresses and the clock that a hub sees.
type surroundings struct {
	mu        sync.Mutex
	addresses string
	ahead     time.Duration
	takes     time.Duration // an attempt
	begun     int           // attempts
}

func (s *surroundings) set(addresses string, sleep time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addresses = addresses
	s.ahead += sleep
}
func (s *surroundings) Addresses() string { s.mu.Lock(); defer s.mu.Unlock(); return s.addresses }
func (s *surroundings) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Add(s.ahead)
}

func newMovingHub(t *testing.T) (*Hub, *pipeTransport, *surroundings) {
	t.Helper()
	_, through, stop := newHub(t, peer.Hello{Level: 1, ServerID: thereID})
	stop() // only its daemon is of use
	around := &surroundings{addresses: "a"}
	h := runHub(t, Config{FirstPause: time.Hour, LookAround: 5 * time.Millisecond, Addresses: around.Addresses, Now: around.Now,
		Transport: func(store.Server) (Transport, error) { return &slow{pipeTransport: through, around: around}, nil }})
	return h, through, around
}

// slow is a way whose attempts take as long as a test says.
type slow struct {
	*pipeTransport
	around *surroundings
}

func (s *slow) Open(ctx context.Context) (Stream, error) {
	s.around.mu.Lock()
	takes := s.around.takes
	s.around.begun++
	s.around.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(takes):
	}
	return s.pipeTransport.Open(ctx)
}

func (s *surroundings) slow(takes time.Duration) { s.mu.Lock(); defer s.mu.Unlock(); s.takes = takes }
func (s *surroundings) attempts() int            { s.mu.Lock(); defer s.mu.Unlock(); return s.begun }

// begin waits for the next attempt after do.
func (s *surroundings) begin(t *testing.T, do func()) {
	t.Helper()
	before := s.attempts()
	do()
	for deadline := time.Now().Add(10 * time.Second); s.attempts() == before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it does not try")
		}
	}
}

func TestARefusedKeyIsNotShownAgainForAChangeMeanwhile(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(keyRefused())
	h.wait(t, Offline)
	around.slow(200 * time.Millisecond)
	around.begin(t, func() { around.set("b", 0) })
	around.set("c", 0) // during the attempt
	h.wait(t, Attention)
	tries := through.tries()
	time.Sleep(500 * time.Millisecond)
	if got := through.tries(); got != tries {
		t.Errorf("shown %d more times", got-tries)
	}
}

func TestAClickIsUsedUp(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	through.set(nil)
	around.slow(200 * time.Millisecond)
	around.begin(t, func() { around.set("b", 0) })
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	if got := h.Status()[0]; got.State != Connecting || got.Problem == "" {
		t.Errorf("right after a click: %+v", got)
	}
	h.wait(t, Online)
	tries := around.attempts()
	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	time.Sleep(300 * time.Millisecond)
	if got := h.Status()[0]; got.State != Offline || around.attempts() != tries {
		t.Errorf("the click of before counts again: %+v", got)
	}
}

func TestASleepEndsAnAttemptOfBefore(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	through.set(nil)
	around.slow(time.Hour)
	around.begin(t, func() { around.set("b", 0) })
	around.slow(0)
	around.set("b", time.Hour)
	h.wait(t, Online)
}

// A network that changes all the time must not keep a slow connection from coming about.
func TestASlowConnectionComesAboutInAnUnsteadyNetwork(t *testing.T) {
	t.Parallel()
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	through.set(nil)
	around.slow(patience + time.Second)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(patience / 4):
				around.set(fmt.Sprint(i), 0)
			}
		}
	}()
	h.wait(t, Online)
}

func TestANetworkChangeAndAWakeTryAtOnce(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	for name, happens := range map[string]func(){
		"another address": func() { around.set(around.Addresses()+"b", 0) },
		"a wake":          func() { around.set(around.Addresses(), time.Hour) },
	} {
		through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
		h.wait(t, Offline)
		time.Sleep(50 * time.Millisecond)
		tries := through.tries()
		time.Sleep(50 * time.Millisecond)
		if got := through.tries(); got != tries {
			t.Errorf("%s: %d tries with nothing new", name, got-tries)
		}
		through.set(nil)
		happens()
		h.wait(t, Online)
	}
}

// Many wrong keys can lock an account. That the machine is not the right one is found before any key
// is shown, and passes when the VPN is on again.
func TestWhatIsTriedAgainAfterANetworkChange(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(keyRefused())
	h.wait(t, Offline)
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, Attention)
	tries := through.tries()
	around.set("b", time.Hour)
	time.Sleep(100 * time.Millisecond)
	if got := through.tries(); got != tries {
		t.Errorf("a refused key was shown %d more times", got-tries)
	}
	through.set(&Problem{Reason: ReasonHostKey, NeedsUser: true})
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); h.Status()[0].Reason != ReasonHostKey; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%+v", h.Status())
		}
	}
	through.set(nil)
	around.set("c", 0)
	h.wait(t, Online)
}

// After a wake the link can be dead already, and nobody waits for the next ping.
func TestAWakeLooksWhetherTheLinkLives(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	tries := through.tries()
	around.set("a", time.Hour)
	time.Sleep(50 * time.Millisecond)
	if h.wait(t, Online); through.tries() != tries {
		t.Error("a link that lives was ended")
	}
}

func TestPlainWordsForANetworkThatIsAway(t *testing.T) {
	for said, want := range map[string]string{
		"ssh: connect to host 10.0.0.5 port 22: Operation timed out":                              "VPN",
		"ssh: connect to host 10.0.0.5 port 22: Connection timed out":                             "VPN",
		"ssh: connect to host box port 22: No route to host":                                      "VPN",
		"ssh: connect to host box port 22: Network is unreachable":                                "VPN",
		"ssh: Could not resolve hostname box: nodename nor servname provided, or not known":       "name",
		"ssh: connect to host box port 22: Connection refused":                                    "takes no SSH",
		"Connection to 10.0.0.5 port 22 timed out\r\nConnection timed out during banner exchange": "VPN",
	} {
		got := explain(exitSSH, said, true)
		if got.Reason != ReasonUnreachable || got.NeedsUser || !strings.Contains(got.Text, want) || strings.Contains(got.Text, "\n") {
			t.Errorf("%q: %+v", said, got)
		}
	}
}

// First comes the Wi-Fi, and then the VPN, while the attempt for the Wi-Fi hangs.
func TestASecondChangeOfTheNetworkCountsToo(t *testing.T) {
	t.Parallel()
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	through.set(nil)
	around.slow(time.Hour)
	around.begin(t, func() { around.set("wifi", 0) })
	around.begin(t, func() { around.set("other wifi", 0) }) // ends the one before
	around.slow(0)
	around.set("vpn", 0) // the attempt is young
	h.wait(t, Online)
}

func TestAClickDuringAnAttemptThatIsRefusedShowsTheKeyOnce(t *testing.T) {
	h, through, around := newMovingHub(t)
	h.wait(t, Online)
	through.set(keyRefused())
	h.wait(t, Offline)
	around.slow(200 * time.Millisecond)
	tries := through.tries()
	around.begin(t, func() { around.set("b", 0) })
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, Attention)
	time.Sleep(500 * time.Millisecond)
	if got := through.tries() - tries; got != 1 {
		t.Errorf("shown %d times", got)
	}
}

// refusing is a stream that ends with a refusal while the attempt is given up.
type refusing struct {
	net.Conn
	why error
}

func (r refusing) Why() error { return r.why }

type openWith func(context.Context) (Stream, error)

func (o openWith) Open(ctx context.Context) (Stream, error) { return o(ctx) }

func TestARefusalCountsAlsoWhenTheAttemptWasGivenUp(t *testing.T) {
	for _, why := range []error{keyRefused(), nil} {
		ctx, giveUp := context.WithCancel(t.Context())
		_, err := Connect(ctx, openWith(func(context.Context) (Stream, error) {
			here, there := net.Pipe()
			_ = there.Close()
			giveUp()
			return refusing{here, why}, nil
		}))
		var problem *Problem
		if why != nil && (!errors.As(err, &problem) || problem.Reason != ReasonKeyRefused) {
			t.Errorf("a refusal became %v", err)
		}
		if why == nil && !errors.Is(err, context.Canceled) {
			t.Errorf("without one: %v", err)
		}
	}
}

func TestPatienceGrowsUpToAnEnd(t *testing.T) {
	for ended, want := range map[int]time.Duration{0: patience, 1: 3 * patience, 2: mostPatience, 3: mostPatience, 20: mostPatience, 40: mostPatience} {
		if got := patienceAfter(ended); got != want {
			t.Errorf("after %d: %s, not %s", ended, got, want)
		}
	}
}
