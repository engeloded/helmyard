package browser

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestBrowserEgress(t *testing.T) {
	lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		answers := map[string][]netip.Addr{
			"app.test":   {netip.MustParseAddr("192.168.10.2")},
			"mixed.test": {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("::ffff:127.0.0.1")},
			"site.test":  {netip.MustParseAddr("93.184.216.34")},
		}
		if found := answers[host]; len(found) > 0 {
			return found, nil
		}
		return nil, errors.New("unknown test host")
	}
	public := scope{lookup: lookup, denied: Denied{Hosts: []string{"sessionbay.test"}, Ports: []string{"7171"}}}
	address, _ := parseAddress("http://app.test:3000")
	approved, ips, err := public.classify(t.Context(), address)
	if err != nil || !approved || len(ips) != 1 {
		t.Fatalf("development candidate: %v, %v, %v", approved, ips, err)
	}
	dev := public
	dev.approved = map[endpoint][]netip.Addr{address: ips}
	for _, tc := range []struct {
		address string
		policy  scope
		allow   bool
	}{
		{"https://site.test", public, true},
		{"http://mixed.test", public, false},
		{"http://[::ffff:127.0.0.1]", public, false},
		{"http://127.0.0.1:7171", dev, false},
		{"http://169.254.169.254", public, false},
		{"http://168.63.129.16", public, false},
		{"http://100.100.100.200", public, false},
		{"https://sessionbay.test.:9876", public, false},
		{"https://site.test:7171", public, true},
		{"http://app.test:3000", dev, true},
		{"https://app.test:3000", dev, false},
		{"http://app.test:3001", dev, false},
		{"http://site.test", dev, false},
	} {
		t.Run(tc.address, func(t *testing.T) {
			ep, err := parseAddress(tc.address)
			if err != nil {
				t.Fatal(err)
			}
			_, err = tc.policy.resolve(t.Context(), ep)
			if (err == nil) != tc.allow {
				t.Fatalf("allowed %t, want %t (%v)", err == nil, tc.allow, err)
			}
		})
	}
}

func TestRejectUnsafeBrowserAddresses(t *testing.T) {
	for _, value := range []string{
		"file:///tmp/sample", "chrome://settings", "https://user@example.test",
		"http://[fe80::1%25lo]:80", "http://example.test:0", "http://example.test:65536",
		"https://bad..test", "http://0177.0.0.1", "http://2130706433",
	} {
		if _, err := parseAddress(value); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
}

func TestBrowserDNSRetry(t *testing.T) {
	public := netip.MustParseAddr("93.184.216.34")
	publicV6 := netip.MustParseAddr("2606:4700::1111")
	privateV6 := netip.MustParseAddr("fd00::1")
	for _, tc := range []struct {
		name          string
		primaryErr    error
		primaryDelay  time.Duration
		retryDelay    time.Duration
		secondAddress netip.Addr
		wantErr       error
		wantCalls     int
	}{
		{name: "fast success", secondAddress: publicV6, wantCalls: 1},
		{name: "slow lookup recovers", primaryDelay: time.Hour, secondAddress: publicV6, wantCalls: 2},
		{name: "slow primary can still succeed", primaryDelay: 2 * time.Second, retryDelay: time.Hour, secondAddress: publicV6, wantCalls: 2},
		{name: "temporary error retries immediately", primaryErr: &net.DNSError{IsTemporary: true}, secondAddress: publicV6, wantCalls: 2},
		{name: "timeout retries immediately", primaryErr: &net.DNSError{IsTimeout: true}, secondAddress: publicV6, wantCalls: 2},
		{name: "permanent error stops", primaryErr: &net.DNSError{IsNotFound: true}, wantErr: errLookup, wantCalls: 1},
		{name: "retry still rejects mixed scope", primaryDelay: time.Hour, secondAddress: privateV6, wantErr: errNetwork, wantCalls: 2},
		{name: "deadline cancels both attempts", primaryDelay: time.Hour, retryDelay: time.Hour, wantErr: errLookup, wantCalls: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ep, err := parseAddress("https://site.test")
				if err != nil {
					t.Fatal(err)
				}
				var calls, canceled atomic.Int32
				start := time.Now()
				s := scope{lookup: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
					if network != "ip" || host != ep.host {
						t.Errorf("unexpected lookup %q %q", network, host)
					}
					delay := tc.retryDelay
					if calls.Add(1) == 1 {
						if tc.primaryErr != nil {
							return nil, tc.primaryErr
						}
						delay = tc.primaryDelay
					}
					if delay > 0 {
						select {
						case <-ctx.Done():
							canceled.Add(1)
							return nil, ctx.Err()
						case <-time.After(delay):
						}
					}
					return []netip.Addr{public, tc.secondAddress}, nil
				}}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				ips, err := s.resolve(ctx, ep)
				if !errors.Is(err, tc.wantErr) || err == nil && len(ips) != 2 {
					t.Errorf("resolve returned %v, %v, want error %v", ips, err, tc.wantErr)
				}
				synctest.Wait()
				if int(calls.Load()) != tc.wantCalls {
					t.Errorf("got %d lookups, want %d", calls.Load(), tc.wantCalls)
				}
				if tc.primaryErr != nil && time.Since(start) != 0 {
					t.Errorf("an immediate DNS response took %v to handle", time.Since(start))
				}
				if tc.primaryDelay == time.Hour && tc.retryDelay == time.Hour && canceled.Load() != 2 {
					t.Errorf("canceled %d of 2 pending DNS lookups", canceled.Load())
				}
			})
		})
	}
}

func TestEnteredAddressAllowsResolverRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager := New(t.TempDir())
		page := manager.newPane(randomSecret(), "login")
		page.policy.lookup = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
			select {
			case <-time.After(5100 * time.Millisecond):
				return []netip.Addr{netip.MustParseAddr("192.168.10.2")}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		page.child, page.root = &chromium{}, &pageTarget{}
		view := &View{ID: "view", p: page}
		page.views[view.ID], page.owner = view, view.ID
		view.Send(t.Context(), Command{Kind: "navigate", URL: "https://app.test"})
		if _, _, prompt, _ := view.Snapshot(); prompt == nil {
			t.Fatal("expected approval after delayed resolution")
		}
	})
}
