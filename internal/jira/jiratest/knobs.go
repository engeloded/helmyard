package jiratest

import (
	"hash/crc32"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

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

// lacks says whether the token lacks the scope for the request.
func (f *Fake) lacks(r *http.Request) bool {
	return f.readsOnly() && r.Method != http.MethodGet && r.URL.Path != search && r.URL.Path != bulk
}

// hooked runs what OnPath set, and reports that it has answered.
func (f *Fake) hooked(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	hook := f.hook
	if f.hookPath == "" || !strings.HasSuffix(r.URL.Path, f.hookPath) {
		hook = nil
	}
	f.mu.Unlock()
	return hook != nil && hook(w)
}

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
