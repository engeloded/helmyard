// Package jiratest is a fake Jira Cloud on this machine, strict about what it is asked, that
// can be made to fail in every way the app has to cope with.
package jiratest

import (
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Email is the login that the fake accepts.
const Email = "someone@example.com"

// Token is the one the fake accepts at first, made anew by every program that runs it.
var Token = rand.Text()

// Mode is how the fake behaves.
type Mode string

// The modes.
const (
	OK        Mode = "ok"
	Down      Mode = "down"         // nothing listens
	Slow      Mode = "slow"         // answers only when the mode changes
	Limited   Mode = "rate_limited" // 429, with Retry-After when one is set
	Denied    Mode = "unauthorized" // 401
	Header    Mode = "anonymous_header"
	Silent    Mode = "anonymous" // myself says 401, the others answer an empty list
	Refused   Mode = "forbidden"
	Scopeless Mode = "scopeless" // 401, as for a token with scopes that lacks one
	BadQuery  Mode = "bad_query"
	Broken    Mode = "server_error"
	Busy      Mode = "unavailable" // 503, with Retry-After when one is set
	Redirect  Mode = "redirect"
	HTML      Mode = "html"
	BadJSON   Mode = "broken_json"
	Huge      Mode = "oversized"
	Loop      Mode = "repeated_token"
)

const (
	myself = "/rest/api/3/myself"
	search = "/rest/api/3/search/jql"
	bulk   = "/rest/api/3/issue/bulkfetch"
	types  = "/rest/api/3/issuetype"
	states = "/rest/api/3/status"
)

var wantFields = []string{"summary", "issuetype", "status", "labels", "project", "parent", "priority", "assignee", "created", "updated", "issuelinks"}

// Ticket is one of the fake's.
type Ticket struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Type     string   `json:"type"`
	Level    int      `json:"level"`
	Status   string   `json:"status"`
	Category string   `json:"category"`
	Labels   []string `json:"labels"`
	Parent   string   `json:"parent"`
	Priority string   `json:"priority"`
	Assignee string   `json:"assignee"`
	// Text is the description, of which each line is a paragraph.
	Text string `json:"text"`
	// Doc is the description as it was sent, in place of Text.
	Doc map[string]any `json:"doc"`
	// BlockedBy are the keys of tickets that this one waits for.
	BlockedBy []string  `json:"blocked_by"`
	Comments  []Comment `json:"comments"`
	Log       []Step    `json:"log"`
}

// Comment is one on a ticket; Step is one of its changes.
type (
	Comment struct {
		Author string `json:"author"`
		At     string `json:"at"`
		Body   any    `json:"body"`
	}
	Step struct {
		Who   string `json:"who"`
		At    string `json:"at"`
		Field string `json:"field"`
		From  string `json:"from"`
		To    string `json:"to"`
	}
)

// Fake is a running fake Jira.
type Fake struct {
	// URL is its site, with https.
	URL string

	fail       func(string)
	other      *httptest.Server // where a redirect leads
	mu         sync.Mutex
	server     *httptest.Server // nil while down
	addr       string
	mode       Mode
	retryAfter int
	refusal    string
	changed    chan struct{}
	tickets    map[string]Ticket
	mine       []string
	moved      map[string]string
	pageSize   int
	token      string
	counts     map[string]int
	batches    [][]string
	jql        string
	siteTypes  []string
	siteStates []string
	limit      bool   // the next read is refused with a wait
	next       string // what happens to the next write
	writes     int
	readOnly   bool
	noWrite    bool // the token lacks the scope to write
	behind     map[string]Ticket
	hookPath   string
	hook       func(http.ResponseWriter) bool
	without    map[string][]string
	moreTypes  int

	moreStatuses, morePriorities []string
	reconciled                   []int64
}

// New starts a fake. fail is told of every request that a client should not have made.
func New(fail func(string)) *Fake {
	f := &Fake{fail: fail, mode: OK, changed: make(chan struct{}), tickets: map[string]Ticket{}, moved: map[string]string{},
		token: Token, counts: map[string]int{}}
	f.other = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.count("redirected")
		_, _ = io.WriteString(w, "{}")
	}))
	f.server = httptest.NewTLSServer(f)
	f.URL, f.addr = f.server.URL, f.server.Listener.Addr().String()
	return f
}

// Close ends the fake.
func (f *Fake) Close() {
	f.Set(Down)
	f.other.Close()
}

// Transport trusts the fake's certificate.
func (f *Fake) Transport() http.RoundTripper { return f.other.Client().Transport }

// CertPEM is the certificate of the fake, for SSL_CERT_FILE.
func (f *Fake) CertPEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.other.Certificate().Raw})
}

// Set changes the mode, and lets the requests that hang go on.
func (f *Fake) Set(mode Mode) {
	f.mu.Lock()
	f.mode = mode
	close(f.changed)
	f.changed = make(chan struct{})
	old := f.server
	switch {
	case mode == Down:
		f.server = nil
	case old == nil:
		listener, err := net.Listen("tcp", f.addr)
		if err != nil {
			f.fail("jiratest: cannot listen again: " + err.Error())
			break
		}
		f.server = httptest.NewUnstartedServer(f)
		_ = f.server.Listener.Close()
		f.server.Listener = listener
		f.server.StartTLS()
	}
	f.mu.Unlock()
	if mode == Down && old != nil {
		old.CloseClientConnections()
		old.Close()
	}
}

// RetryAfter sets the header of the modes that send it, in seconds; 0 sends none.
func (f *Fake) RetryAfter(seconds int) { f.locked(func() { f.retryAfter = seconds }) }

// Refusal sets the message of the bad query mode.
func (f *Fake) Refusal(message string) { f.locked(func() { f.refusal = message }) }

// Accept changes the token that is accepted.
func (f *Fake) Accept(token string) { f.locked(func() { f.token = token }) }

// NoWriteScope gives the token the scopes to read alone.
func (f *Fake) NoWriteScope(yes bool) { f.locked(func() { f.noWrite = yes }) }

func (f *Fake) readsOnly() (yes bool) {
	f.locked(func() { yes = f.noWrite })
	return yes
}

// number is the one that Jira gives a ticket beside its key.
func number(key string) int64 { return int64(crc32.ChecksumIEEE([]byte(key)))%1_000_000_000 + 1 }

// named is the id that Jira gives a status or a priority.
func named(name string) string { return strconv.FormatInt(number(name), 10) }

// AlsoStatus and AlsoPriority add one that the workflow and the ticket's priorities have too.
func (f *Fake) AlsoStatus(name string) {
	f.locked(func() { f.moreStatuses = append(f.moreStatuses, name) })
}
func (f *Fake) AlsoPriority(name string) {
	f.locked(func() { f.morePriorities = append(f.morePriorities, name) })
}

// Lag has the search keep showing what tickets were before a write, as Jira's index does for a moment.
func (f *Fake) Lag() { f.locked(func() { f.behind = map[string]Ticket{} }) }

// Reconciled are the numbers that the last search asked to look up again.
func (f *Fake) Reconciled() (out []int64) {
	f.locked(func() { out = slices.Clone(f.reconciled) })
	return out
}

// OnPath has do run before a request for a path that ends like that is answered; "" ends it.
func (f *Fake) OnPath(suffix string, do func(w http.ResponseWriter) (answered bool)) {
	f.locked(func() { f.hookPath, f.hook = suffix, do })
}

// Without takes fields off a type of new tickets, by its id.
func (f *Fake) Without(id string, fields ...string) {
	f.locked(func() {
		if f.without == nil {
			f.without = map[string][]string{}
		}
		f.without[id] = fields
	})
}

// MoreTypes gives every project that many more ticket types.
func (f *Fake) MoreTypes(n int) { f.locked(func() { f.moreTypes = n }) }

// PageSize makes the search answer in pages of n; 0 answers all at once.
func (f *Fake) PageSize(n int) { f.locked(func() { f.pageSize = n }) }

// Put adds or replaces tickets.
func (f *Fake) Put(tickets ...Ticket) {
	f.locked(func() {
		for _, t := range tickets {
			f.tickets[t.Key] = t
		}
	})
}

// Site sets the names of the site's ticket types and statuses.
func (f *Fake) Site(types, statuses []string) {
	f.locked(func() { f.siteTypes, f.siteStates = types, statuses })
}

// Mine sets what the search answers, in order.
func (f *Fake) Mine(keys ...string) { f.locked(func() { f.mine = keys }) }

// Move makes the ticket of the old key answer under the new one.
func (f *Fake) Move(old, new string) {
	f.locked(func() {
		t := f.tickets[old]
		delete(f.tickets, old)
		t.Key = new
		f.tickets[new], f.moved[old] = t, new
	})
}

// Requests counts all requests, redirected ones included.
func (f *Fake) Requests() (n int) {
	f.locked(func() {
		for _, c := range f.counts {
			n += c
		}
	})
	return n
}

// Counts is how often each path was asked; "redirected" is the second host.
func (f *Fake) Counts() map[string]int {
	out := map[string]int{}
	f.locked(func() {
		for path, n := range f.counts {
			out[path] = n
		}
	})
	return out
}

// Batches are the keys of each bulkfetch.
func (f *Fake) Batches() (out [][]string) {
	f.locked(func() { out = slices.Clone(f.batches) })
	return out
}

// JQL is the query of the last search.
func (f *Fake) JQL() (jql string) {
	f.locked(func() { jql = f.jql })
	return jql
}

func (f *Fake) locked(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func (f *Fake) count(path string) { f.locked(func() { f.counts[path]++ }) }

type request struct {
	JQL        string   `json:"jql"`
	Keys       []string `json:"issueIdsOrKeys"`
	Fields     []string `json:"fields"`
	MaxResults int      `json:"maxResults"`
	Next       string   `json:"nextPageToken"`
	Reconcile  []int64  `json:"reconcileIssues"`
}

// check reads the request and reports what a client of Jira would not send.
func (f *Fake) check(r *http.Request) (body request) {
	wrong := func(what string) { f.fail(fmt.Sprintf("jiratest: %s %s: %s", r.Method, r.URL.Path, what)) }
	method := http.MethodPost
	switch r.URL.Path {
	case myself, types, states:
		method = http.MethodGet
	case search, bulk:
	default:
		if !f.knows(r) {
			wrong("no such path")
		}
		return body
	}
	if r.Method != method || r.URL.RawQuery != "" {
		wrong("wrong method or a query")
	}
	if method == http.MethodGet {
		return body
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		wrong("the body: " + err.Error())
	}
	if !slices.Equal(body.Fields, wantFields) {
		wrong("wrong fields")
	}
	if r.URL.Path == search && (body.JQL == "" || body.MaxResults != 100 || body.Keys != nil) {
		wrong("wrong search")
	}
	if r.URL.Path == bulk && (len(body.Keys) == 0 || len(body.Keys) > 100 || body.JQL != "" || body.MaxResults != 0) {
		wrong("wrong bulkfetch")
	}
	if body.Reconcile != nil && (r.URL.Path != search || len(body.Reconcile) == 0 || len(body.Reconcile) > 50 || slices.Min(body.Reconcile) <= 0) {
		wrong("wrong reconcileIssues")
	}
	return body
}

// ServeHTTP answers as the mode says.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body := f.check(r)
	f.count(r.URL.Path)
	f.mu.Lock()
	hook := f.hook
	if f.hookPath == "" || !strings.HasSuffix(r.URL.Path, f.hookPath) {
		hook = nil
	}
	f.mu.Unlock()
	if hook != nil && hook(w) {
		return
	}
	f.mu.Lock()
	mode, changed, retry, token, refusal := f.mode, f.changed, f.retryAfter, f.token, f.refusal
	f.mu.Unlock()
	if mode == Slow {
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
		f.locked(func() { mode = f.mode })
	}
	email, given, ok := r.BasicAuth()
	anonymous := !ok || email != Email || given != token
	if retry > 0 && (mode == Limited || mode == Busy) {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	switch {
	case mode == Limited:
		w.WriteHeader(http.StatusTooManyRequests)
	case mode == Denied:
		w.WriteHeader(http.StatusUnauthorized)
	case mode == Scopeless || f.readsOnly() && r.Method != http.MethodGet && r.URL.Path != search && r.URL.Path != bulk && !anonymous:
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":401,"message":"Unauthorized; scope does not match"}`)
	case mode == Refused:
		w.WriteHeader(http.StatusForbidden)
	case mode == Broken:
		w.WriteHeader(http.StatusInternalServerError)
	case mode == Busy:
		w.WriteHeader(http.StatusServiceUnavailable)
	case mode == Redirect:
		http.Redirect(w, r, f.other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	case mode == HTML:
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>Sign in</body></html>")
	case mode == BadJSON:
		_, _ = io.WriteString(w, `{"issues":[{"key":`)
	case mode == Huge:
		_, _ = io.WriteString(w, `{"issues":[],"pad":"`+strings.Repeat("x", 9<<20)+`"}`)
	case mode == Header || anonymous || mode == Silent:
		// As Jira does: who is not logged in is told so only by myself.
		if mode == Header {
			w.Header().Set("X-Seraph-LoginReason", "AUTHENTICATED_FAILED")
		} else if r.URL.Path == myself {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"issues":[]}`)
	case r.URL.Path == myself:
		_, _ = io.WriteString(w, `{"accountId":"fake"}`)
	case r.URL.Path == types || r.URL.Path == states:
		f.names(w, r.URL.Path)
	case r.URL.Path == search && mode == BadQuery:
		w.WriteHeader(http.StatusBadRequest)
		if refusal == "" {
			refusal = "Field 'nothing' does not exist."
		}
		_ = json.NewEncoder(w).Encode(map[string][]string{"errorMessages": {refusal, "second"}})
	case r.URL.Path == search:
		f.search(w, body, mode)
	case r.URL.Path == bulk:
		f.bulk(w, body)
	default:
		f.site(w, r)
	}
}

// names answers a list of the site; a name stands twice, as team-managed projects make it.
func (f *Fake) names(w http.ResponseWriter, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.siteTypes
	if path == states {
		list = f.siteStates
	}
	out := []map[string]string{}
	for _, name := range append(slices.Clone(list), list...) {
		out = append(out, map[string]string{"name": name, "self": f.URL + "/self"})
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *Fake) search(w http.ResponseWriter, body request, mode Mode) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jql = body.JQL
	from, _ := strconv.Atoi(body.Next)
	list := f.mine
	if ours, ok := f.find(body.JQL); ok {
		list = ours
	}
	from = max(0, min(from, len(list)))
	to := len(list)
	if f.pageSize > 0 {
		to = min(to, from+f.pageSize)
	}
	f.reconciled = body.Reconcile
	// An index that is behind shows what a ticket was, unless it is asked to look again.
	now := map[string]Ticket{}
	for key, old := range f.behind {
		if !slices.Contains(body.Reconcile, number(key)) {
			now[key], f.tickets[key] = f.tickets[key], old
		}
	}
	answer := map[string]any{"issues": f.wire(list[from:to])}
	for key, t := range now {
		f.tickets[key] = t
	}
	switch {
	case mode == Loop:
		answer["nextPageToken"] = "again"
	case to < len(list):
		answer["nextPageToken"] = strconv.Itoa(to)
	}
	_ = json.NewEncoder(w).Encode(answer)
}

func (f *Fake) bulk(w http.ResponseWriter, body request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches = append(f.batches, body.Keys)
	var keys []string
	for _, key := range body.Keys {
		if moved, ok := f.moved[key]; ok {
			key = moved
		}
		keys = append(keys, key)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"issues": f.wire(keys), "issueErrors": []any{}})
}

// wire is the tickets as Jira sends them; unknown keys are left out. The lock is held.
func (f *Fake) wire(keys []string) []any {
	out := []any{}
	for _, key := range keys {
		t, ok := f.tickets[key]
		if !ok {
			continue
		}
		project, _, _ := strings.Cut(t.Key, "-")
		fields := map[string]any{
			"summary":   t.Title,
			"issuetype": map[string]any{"name": t.Type, "hierarchyLevel": t.Level, "iconUrl": f.URL + "/icon"},
			"status":    map[string]any{"id": named(t.Status), "name": t.Status, "statusCategory": map[string]any{"key": t.Category}},
			"labels":    t.Labels,
			"project":   map[string]any{"key": project},
			"created":   "2026-01-01T03:04:05.000+0000",
			"updated":   "2026-01-02T03:04:05.000+0000",
		}
		f.more(t, fields)
		if t.Parent != "" {
			fields["parent"] = map[string]any{"key": t.Parent}
		}
		out = append(out, map[string]any{"id": strconv.FormatInt(number(t.Key), 10), "key": t.Key, "self": f.URL + "/self", "fields": fields})
	}
	return out
}
