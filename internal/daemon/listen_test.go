package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
)

func needIPv6(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback: %v", err)
	}
	_ = l.Close()
}

// A browser tries [::1] first for names below localhost, so the daemon must be there too.
func TestBothLoopbacksAreServedAndClosed(t *testing.T) {
	needIPv6(t)
	for given, other := range map[string]string{"127.0.0.1:0": "::1", "[::1]:0": "127.0.0.1"} {
		t.Run(given, func(t *testing.T) {
			r := newRig(t)
			r.opts.Addr = given
			d, stop := r.serve()
			_, port, err := net.SplitHostPort(d.Addr())
			r.check(err)
			name, err := appdir.BrowserHost(r.opts.DataDir)
			r.check(err)
			urls := []string{"http://" + d.Addr(), "http://" + net.JoinHostPort(other, port)}
			for _, url := range urls {
				for host, want := range map[string]int{"": 200, name + ":" + port: 200, "evil.example:" + port: 403} {
					req, err := http.NewRequest("GET", url+"/api/healthz", nil)
					r.check(err)
					req.Host = host
					res, err := http.DefaultClient.Do(req)
					r.check(err)
					r.check(res.Body.Close())
					if res.StatusCode != want {
						t.Errorf("%s as %q: %s", url, host, res.Status)
					}
				}
			}
			stop()
			for _, url := range urls {
				if _, err := http.Get(url); !errors.Is(err, syscall.ECONNREFUSED) {
					t.Errorf("%s still listens: %v", url, err)
				}
			}
		})
	}
}

// bothTaken listens on the same port of both loopbacks. A port that is free on one need not be free on
// the other.
func bothTaken(t *testing.T, one, other string) (net.Listener, net.Listener) {
	t.Helper()
	for range 50 {
		l, err := net.Listen("tcp", net.JoinHostPort(one, "0"))
		if err != nil {
			t.Fatal(err)
		}
		_, port, err := net.SplitHostPort(l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if second, err := net.Listen("tcp", net.JoinHostPort(other, port)); err == nil {
			return l, second
		}
		_ = l.Close()
	}
	t.Fatalf("no port is free on both %s and %s", one, other)
	return nil, nil
}

// A tunnel, a program beside it and the command line go on over the loopbacks, whichever one address of
// the network is served.
func TestOneAddressKeepsTheLoopbacks(t *testing.T) {
	needIPv6(t)
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	at := func(host string) string { return net.JoinHostPort(host, strconv.Itoa(port)) }
	var asked []string
	listeners, err := listen(at("10.8.0.20"), func(network, address string) (net.Listener, error) {
		asked = append(asked, network+" "+address)
		if address == at("10.8.0.20") {
			return elsewhere{&net.TCPAddr{IP: net.ParseIP("10.8.0.20"), Port: port}}, nil
		}
		return net.Listen(network, address)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeAll(listeners) }()
	if want := []string{"tcp4 " + at("10.8.0.20"), "tcp4 " + at("127.0.0.1"), "tcp6 " + at("::1")}; !slices.Equal(asked, want) {
		t.Errorf("%q, not %q", asked, want)
	}
	if got := localAddr(listeners); got != at("127.0.0.1") {
		t.Errorf("the command line goes to %s", got)
	}
	to, err := net.Dial("tcp4", at("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	_ = to.Close()
}

// elsewhere is a listener at an address that this machine does not have.
type elsewhere struct{ at net.Addr }

func (elsewhere) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (elsewhere) Close() error              { return nil }
func (e elsewhere) Addr() net.Addr          { return e.at }

func TestATakenOtherLoopbackStopsTheStart(t *testing.T) {
	needIPv6(t)
	for host, other := range map[string]string{"127.0.0.1": "::1", "::1": "127.0.0.1"} {
		t.Run(host, func(t *testing.T) {
			r := newRig(t)
			// The daemon is given a listener that is there already. Between a look for a free port and the
			// start, and again after it, any program could take the port.
			foreign, first := bothTaken(t, other, host)
			defer foreign.Close()
			r.opts.Addr = first.Addr().String()
			r.opts.Listen = func(network, address string) (net.Listener, error) {
				if address == r.opts.Addr {
					return first, nil
				}
				return net.Listen(network, address)
			}
			d, err := Start(context.Background(), r.opts)
			if err == nil {
				r.check(d.Close())
				t.Fatal("started beside a foreign program")
			}
			if !errors.Is(err, syscall.EADDRINUSE) || !strings.Contains(err.Error(), foreign.Addr().String()) {
				t.Errorf("%v", err)
			}
			// What failed gave the first address back.
			if err := first.Close(); !errors.Is(err, net.ErrClosed) {
				t.Errorf("the first address was kept: %v", err)
			}
		})
	}
}

// Beyond this machine: every address, with both loopbacks, and the command line over one of them.
func TestEveryAddressIsServed(t *testing.T) {
	needIPv6(t)
	for _, given := range []string{"0.0.0.0:0", "[::]:0"} {
		listeners, err := listen(given, net.Listen)
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(listeners[0].Addr().String())
		for _, host := range []string{"127.0.0.1", "::1"} {
			c, err := net.Dial("tcp", net.JoinHostPort(host, port))
			if err != nil {
				t.Errorf("%s at %s: %v", given, host, err)
				continue
			}
			_ = c.Close()
		}
		host, _, _ := net.SplitHostPort(localAddr(listeners))
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			t.Errorf("%s is told as %s", given, localAddr(listeners))
		}
		if err := closeAll(listeners); err != nil {
			t.Error(err)
		}
	}
}

func TestWhereARestartedDaemonCanListen(t *testing.T) {
	needIPv6(t)
	mine, err := listen("127.0.0.1:0", net.Listen)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeAll(mine) }()
	foreign, free := bothTaken(t, "127.0.0.1", "::1")
	defer foreign.Close()
	_ = free.Close()
	_, port, _ := net.SplitHostPort(foreign.Addr().String())
	current := mine[0].Addr().String()
	_, own, _ := net.SplitHostPort(current)
	for next, ok := range map[string]bool{
		current: true, "[::1]:" + own: true, "0.0.0.0:" + own: true, "127.0.0.1:" + port: false, "0.0.0.0:" + port: false,
		"192.0.2.1:" + own: false, "192.0.2.1:" + port: false, "nowhere": false,
	} {
		if err := canListen(current, next); (err == nil) != ok {
			t.Errorf("%s: %v", next, err)
		}
	}
	if err := canListen("0.0.0.0:"+own, "192.0.2.1:"+own); err == nil {
		t.Error("an address that this machine does not have")
	}
}

// An address such as a VPN's can come after the daemon, which is there for this machine meanwhile.
func TestAMissingAddressIsTakenOnceItIsThere(t *testing.T) {
	was := retryEvery
	retryEvery = 10 * time.Millisecond
	defer func() { retryEvery = was }()
	r := newRig(t)
	var isThere atomic.Bool
	came := make(chan string, 1)
	r.opts.Addr = "192.0.2.1:0"
	r.opts.Listen = func(network, address string) (net.Listener, error) {
		if !strings.HasPrefix(address, "192.0.2.1:") {
			return net.Listen(network, address)
		}
		if !isThere.Load() {
			return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EADDRNOTAVAIL}
		}
		l, err := net.Listen("tcp4", "127.0.0.1:0") // it stands for the address
		if err == nil {
			came <- address + " " + l.Addr().String()
		}
		return l, err
	}
	r.opts.HasAddress = func(ip net.IP) bool { return ip.String() == "192.0.2.1" && isThere.Load() }
	d, stop := r.serve()
	_, port, _ := net.SplitHostPort(d.Addr())
	answers := func(address string) {
		t.Helper()
		res, err := http.Get("http://" + address + "/api/healthz")
		r.check(err)
		r.check(res.Body.Close())
		if res.StatusCode != 200 {
			t.Error(address, res.Status)
		}
	}
	if port == "0" || d.Addr() != "192.0.2.1:"+port {
		t.Fatal(d.Addr())
	}
	told := func(want bool) {
		t.Helper()
		says := ""
		if want {
			says = d.Addr()
		}
		var got struct {
			Listen struct {
				Address string `json:"address"`
				Waits   string `json:"waits_for"`
			} `json:"listen"`
		}
		api, err := client.Open(d.dataDir)
		r.check(err)
		raw, err := api.Do(t.Context(), "GET", "/api/setup", nil)
		r.check(err)
		r.check(json.Unmarshal(raw, &got))
		if d.WaitsFor() != says || got.Listen.Waits != says || got.Listen.Address != d.Addr() {
			t.Errorf("%q, %+v; want %q", d.WaitsFor(), got, says)
		}
	}
	answers("127.0.0.1:" + port)
	told(true)
	isThere.Store(true)
	select {
	case got := <-came:
		asked, at, _ := strings.Cut(got, " ")
		if asked != d.Addr() {
			t.Error(asked)
		}
		answers(at)
		told(false)
		// It goes away again under the listener, which stays, and comes back.
		isThere.Store(false)
		told(true)
		answers(at)
		isThere.Store(true)
		told(false)
		stop()
		if _, err := http.Get("http://" + at); !errors.Is(err, syscall.ECONNREFUSED) {
			t.Errorf("it still listens: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it was not tried again")
	}
}

func TestWhetherThisMachineHasAnAddress(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": true, "192.0.2.1": false} {
		if hasAddress(net.ParseIP(ip)) != want {
			t.Error(ip)
		}
	}
	if !hasAddress(nil) {
		t.Error("a look that fails says that an address is missing")
	}
}

func TestATakenAddressStillStopsTheStart(t *testing.T) {
	r := newRig(t)
	r.opts.Addr = "192.0.2.1:0"
	r.opts.Listen = func(network, address string) (net.Listener, error) {
		if strings.HasPrefix(address, "192.0.2.1:") {
			return nil, &net.OpError{Op: "listen", Net: network, Err: syscall.EADDRINUSE}
		}
		return net.Listen(network, address)
	}
	if d, err := Start(context.Background(), r.opts); !errors.Is(err, syscall.EADDRINUSE) {
		if err == nil {
			r.check(d.Close())
		}
		t.Fatal(err)
	}
}

func TestOnlyAMissingLoopbackIsSkipped(t *testing.T) {
	for cause, skipped := range map[syscall.Errno]bool{
		syscall.EADDRNOTAVAIL: true, syscall.EAFNOSUPPORT: true, syscall.EADDRINUSE: false, syscall.EACCES: false,
	} {
		listeners, err := listen("127.0.0.1:0", func(network, address string) (net.Listener, error) {
			if network == "tcp6" {
				return nil, &net.OpError{Op: "listen", Net: network, Err: cause}
			}
			return net.Listen(network, address)
		})
		if skipped != (err == nil) || skipped != (len(listeners) == 1) || (!skipped && !errors.Is(err, cause)) {
			t.Errorf("%v: %d listeners, %v", cause, len(listeners), err)
		}
		for _, l := range listeners {
			_ = l.Close()
		}
	}
}

// macOS lets a loopback be taken beside a listener on every address.
func TestLoopbacksToTakeToo(t *testing.T) {
	for _, c := range []struct {
		goos, ip string
		want     []string
	}{
		{"linux", "0.0.0.0", []string{"::1"}}, {"linux", "::", nil}, {"linux", "127.0.0.1", []string{"::1"}},
		{"darwin", "0.0.0.0", []string{"127.0.0.1", "::1"}}, {"darwin", "::", []string{"127.0.0.1", "::1"}},
		{"darwin", "::1", []string{"127.0.0.1"}}, {"darwin", "192.0.2.1", []string{"127.0.0.1", "::1"}},
	} {
		if got := missingLoopbacks(c.goos, net.ParseIP(c.ip)); !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %q", c.goos, c.ip, got)
		}
	}
}

func TestTheServiceOfEachSystem(t *testing.T) {
	for goos, want := range map[string]string{"linux": "systemctl --user show", "darwin": "launchctl print"} {
		var asked string
		self, look := ownService(goos, func(_ context.Context, name string, args ...string) (string, error) {
			asked = strings.Join(append([]string{name}, args...), " ")
			return "", nil
		}, "/a b")
		if err := self.Supervised(context.Background()); err == nil || !strings.HasPrefix(asked, want) {
			t.Errorf("%s: %v, %q", goos, err, asked)
		}
		if strings.Contains(look, "systemctl") != (goos == "linux") {
			t.Errorf("%s: %q", goos, look)
		}
	}
	if self, look := ownService("linux", nil, ""); self != nil || look == "" {
		t.Errorf("without commands: %v, %q", self, look)
	}
}
