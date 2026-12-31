package browser

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestChildProxyAuthAndScope(t *testing.T) {
	var hits atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("proxy secret was forwarded")
		}
		_, _ = io.WriteString(w, "fixture response")
	}))
	defer fixture.Close()
	ep, err := parseAddress(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	allowed := scope{approved: map[endpoint][]netip.Addr{ep: {netip.MustParseAddr("127.0.0.1")}}}
	proxy, err := newChildProxy(allowed)
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.close()
	proxyURL := &url.URL{Scheme: "http", Host: proxy.address}
	challenge := proxyGET(t, proxyURL, fixture.URL)
	if challenge != http.StatusProxyAuthRequired || hits.Load() != 0 {
		t.Fatalf("unauthenticated request got %d", challenge)
	}
	proxyURL.User = url.UserPassword("browser", proxy.password)
	status := proxyGET(t, proxyURL, fixture.URL)
	if status != http.StatusOK || hits.Load() != 1 {
		t.Fatalf("approved request got %d, %d fixture hits", status, hits.Load())
	}
	other := strings.Replace(fixture.URL, "127.0.0.1", "localhost", 1)
	status = proxyGET(t, proxyURL, other)
	if status != http.StatusForbidden || hits.Load() != 1 {
		t.Fatalf("unapproved alias got %d, %d fixture hits", status, hits.Load())
	}
}

func proxyGET(t *testing.T, proxyURL *url.URL, address string) int {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	_, _ = io.Copy(io.Discard, answer.Body)
	return answer.StatusCode
}

func TestChildProxyRetriesSlowDNS(t *testing.T) {
	addresses := []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("2606:4700::1111")}
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "http://site.test/"},
		{http.MethodConnect, "site.test:443"},
	} {
		t.Run(tc.method, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls atomic.Int32
				p := &childProxy{password: "fixture", policy: scope{lookup: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
					if calls.Add(1) == 1 {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					return addresses, nil
				}}}
				forwarded := false
				forward := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					forwarded = true
					route, ok := r.Context().Value(checkedRouteKey{}).(checkedRoute)
					if !ok || route.endpoint.host != "site.test" || !slices.Equal(route.ips, addresses) {
						t.Errorf("unexpected checked route: %+v", route)
					}
				})
				req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.target, nil)
				req.SetBasicAuth("browser", p.password)
				req.Header.Set("Proxy-Authorization", req.Header.Get("Authorization"))
				writer := &proxyHijackRecorder{ResponseRecorder: httptest.NewRecorder()}
				p.serve(forward, writer, req)
				accepted := forwarded
				if tc.method == http.MethodConnect {
					accepted = writer.hijacked
				}
				if !accepted || calls.Load() != 2 {
					t.Errorf("accepted=%v, status=%d after %d lookups", accepted, writer.Code, calls.Load())
				}
			})
		})
	}
}

type proxyHijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (r *proxyHijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	r.hijacked = true
	return nil, nil, errors.ErrUnsupported
}
