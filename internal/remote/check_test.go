package remote

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func trusting(server *httptest.Server) func(*http.Transport) {
	return func(t *http.Transport) {
		t.TLSClientConfig.RootCAs = x509.NewCertPool()
		t.TLSClientConfig.RootCAs.AddCert(server.Certificate())
	}
}

// at runs a check against a server that answers with do, which gets the check itself.
func at(t *testing.T, do func(c *Check, w http.ResponseWriter, r *http.Request)) Outcome {
	t.Helper()
	var check *Check
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { do(check, w, r) }))
	defer server.Close()
	check = NewCheck(server.URL)
	return check.Run(t.Context(), trusting(server))
}

// daemon answers as the guard does.
func daemon(c *Check, w http.ResponseWriter, r *http.Request) {
	if answer := c.Answer(r); answer != "" {
		_, _ = io.WriteString(w, answer)
		return
	}
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, `{"error":"`+RefusedHost+`"}`)
}

func TestWhatStandsAtAnAddress(t *testing.T) {
	status := func(code int, body string) func(*Check, http.ResponseWriter, *http.Request) {
		return func(_ *Check, w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://sign-in.example/")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
	}
	for name, c := range map[string]struct {
		do   func(*Check, http.ResponseWriter, *http.Request)
		want Outcome
	}{
		"this daemon": {daemon, OutcomeHere},
		"the host is changed on the way": {func(c *Check, w http.ResponseWriter, r *http.Request) {
			r.Host = "127.0.0.1:7171"
			daemon(c, w, r)
		}, OutcomeHostChanged},
		"the host is changed and an error page made": {func(c *Check, w http.ResponseWriter, r *http.Request) {
			r.Host = "127.0.0.1:7171"
			c.Answer(r)
			w.WriteHeader(http.StatusBadGateway)
		}, OutcomeHostChanged},
		"what it gets comes back": {func(_ *Check, w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, strings.TrimPrefix(r.URL.Path, CheckPath))
		}, OutcomeOther},
		"the answer of another check": {func(c *Check, w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, NewCheck(c.origin).proof(c.host))
		}, OutcomeOther},
		"the answer for another host": {func(c *Check, w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, c.proof("127.0.0.1:7171"))
		}, OutcomeOther},
		"the right answer with a redirect": {func(c *Check, w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
			_, _ = io.WriteString(w, c.Answer(r))
		}, OutcomeSignIn},
		"another SessionBay":                {status(403, `{"error":"this host or origin is not allowed"}`), OutcomeOther},
		"another SessionBay, known by name": {status(401, `{"error":"not logged in"}`), OutcomeOther},
		"a page":                            {status(200, "<html>"), OutcomeOther},
		"nothing there":                     {status(404, ""), OutcomeOther},
		"a proxy with nothing behind":       {status(502, ""), OutcomeOther},
		"no client certificate":             {status(400, "<html>No required SSL certificate was sent</html>"), OutcomeSignIn},
		"a sign-in elsewhere":               {status(302, ""), OutcomeSignIn},
		"a password":                        {status(401, "<html>"), OutcomeSignIn},
		"a ban":                             {status(403, "<html>"), OutcomeSignIn},
		"an endless answer": {func(_ *Check, w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				if _, err := io.WriteString(w, strings.Repeat("a", 4096)); err != nil {
					return
				}
			}
		}, OutcomeOther},
		"endless headers": {func(_ *Check, w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Long", strings.Repeat("a", 2*maxHeaders))
		}, OutcomeUnreachable},
	} {
		t.Run(name, func(t *testing.T) {
			if got := at(t, c.do); got != c.want {
				t.Errorf("%s, not %s", got, c.want)
			}
		})
	}
}

func TestAnAddressThatIsNotReached(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer server.Close()
	if got := NewCheck(server.URL).Run(t.Context(), nil); got != OutcomeUntrusted {
		t.Errorf("a certificate that nobody signed: %s", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if got := NewCheck(server.URL).Run(ctx, trusting(server)); got != OutcomeUnreachable {
		t.Errorf("no answer in time: %s", got)
	}
	gone := httptest.NewTLSServer(nil)
	gone.Close()
	if got := NewCheck(gone.URL).Run(t.Context(), nil); got != OutcomeUnreachable {
		t.Errorf("nobody listens: %s", got)
	}
}

func TestOnlyTheChecksOwnRequestIsAnswered(t *testing.T) {
	c := NewCheck("https://yard.example")
	ask := func(method, host, path string) string {
		r := httptest.NewRequest(method, "http://"+host+path, nil)
		return c.Answer(r)
	}
	path := CheckPath + c.challenge
	if ask("GET", "Yard.example", path) == "" {
		t.Fatal("its own is refused")
	}
	if c.hostChanged.Load() {
		t.Error("the host was right")
	}
	for name, got := range map[string]string{
		"another method":    ask("POST", "yard.example", path),
		"another challenge": ask("GET", "yard.example", CheckPath+NewCheck(c.origin).challenge),
		"none":              ask("GET", "yard.example", CheckPath),
		"a path below":      ask("GET", "yard.example", path+"/x"),
		"another route":     ask("GET", "yard.example", "/api/sessions"),
	} {
		if got != "" {
			t.Errorf("%s is answered", name)
		}
	}
	if c.hostChanged.Load() {
		t.Error("only the challenge itself says that the host is changed")
	}
	for _, host := range []string{"127.0.0.1", "yard.example:443", "yard.example.evil.example"} {
		if ask("GET", host, path) != "" {
			t.Errorf("%s is answered", host)
		}
	}
	if !c.hostChanged.Load() {
		t.Error("the changed host is not noted")
	}
}

// With these the user may save all the same. The others say that the address cannot work.
func TestWhichOutcomesMayBeRight(t *testing.T) {
	for outcome, want := range map[Outcome]bool{
		OutcomeSignIn: true, OutcomeUnreachable: true, OutcomeUntrusted: true,
		OutcomeHere: false, OutcomeOther: false, OutcomeHostChanged: false,
	} {
		if outcome.MayBeRight() != want {
			t.Errorf("%s: %v", outcome, !want)
		}
	}
}

// Who asks for a change waits for the check, so it gives up by itself.
func TestACheckGivesUpByItself(t *testing.T) {
	before := checkTimeout
	t.Cleanup(func() { checkTimeout = before })
	checkTimeout = 100 * time.Millisecond
	got := at(t, func(_ *Check, w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if got != OutcomeUnreachable {
		t.Errorf("%s", got)
	}
}

// Only the start of an answer is read, so a proof behind a lot of padding is none.
func TestTheSizeOfAnAnswerIsBounded(t *testing.T) {
	got := at(t, func(c *Check, w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat(" ", 2*maxAnswer)+c.Answer(r))
	})
	if got != OutcomeOther {
		t.Errorf("%s", got)
	}
}
