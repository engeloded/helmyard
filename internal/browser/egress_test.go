package browser

import (
	"context"
	"errors"
	"net/netip"
	"testing"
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
	public := scope{lookup: lookup, denied: Denied{Hosts: []string{"helmyard.test"}, Ports: []string{"7171"}}}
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
		{"https://helmyard.test.:9876", public, false},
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
