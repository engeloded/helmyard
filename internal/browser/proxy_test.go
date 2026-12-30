package browser

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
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
