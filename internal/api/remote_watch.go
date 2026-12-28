package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/remote"
	"github.com/engeloded/helmyard/internal/tailscale"
)

// An address that Tailscale serves is private only as long as Funnel is off for it, which the user can turn on
// at any time. So the entry is looked at again and again, and a public address is closed.

type remoteWatch struct {
	// looking is held for a whole look, so that an older answer never comes after a newer one.
	looking sync.Mutex

	mu    sync.Mutex
	entry tailscale.Entry // of the last answer, "" while there was none
	// shut is so from the start until tailscale has said that the address is private.
	shut bool
	// looked says that one look has ended, with an answer or without.
	looked bool
}

// funnelHeader is on each request that comes by Funnel. Tailscale takes away one that the sender wrote.
const funnelHeader = "Tailscale-Funnel-Request"

// startWatch is called once, before anything is served.
func (s *Server) startWatch() {
	s.remoteWatch.shut = s.watched() != nil
	places, err := remote.ToUndo(s.cfg.DataDir)
	s.noFunnel.Store(s.watched() != nil || len(places) > 0 || err != nil)
}

// watched is the entry of the record that the daemon runs with, nil when there is none to look at.
func (s *Server) watched() *remote.Served {
	if s.cfg.Tailscale == nil || s.cfg.Remote == nil {
		return nil
	}
	return s.cfg.Remote.Tailscale
}

// RemoteIsUnknown reports that the address is closed since tailscale has not answered yet.
func (s *Server) RemoteIsUnknown() bool {
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.shut && s.remoteWatch.entry == ""
}

// WatchRemote looks at the entry once.
func (s *Server) WatchRemote(ctx context.Context) error {
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	return s.look(ctx)
}

// firstLook waits for the look after the start, so that nobody is told of an address that is still being looked at.
func (s *Server) firstLook(ctx context.Context) {
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	s.remoteWatch.mu.Lock()
	looked := s.remoteWatch.looked
	s.remoteWatch.mu.Unlock()
	if !looked {
		_ = s.look(ctx) // the warning says it
	}
}

// look needs the lock on looking.
func (s *Server) look(ctx context.Context) error {
	served := s.watched()
	if served == nil {
		return nil
	}
	// Whoever has that port now would get what the devices send, the login's cookie too.
	if served.Made && served.To != s.cfg.Port {
		if _, err := s.cfg.Tailscale.Unserve(ctx, served.Place); err != nil && ctx.Err() == nil {
			log.Printf("api: the entry of tailscale that leads to the port from before is left: %v", err)
		}
	}
	entry, err := s.cfg.Tailscale.Look(ctx, served.Place)
	if ctx.Err() != nil {
		return nil // the daemon stops, or nobody waits any more
	}
	s.remoteWatch.mu.Lock()
	was := s.remoteWatch.entry
	s.remoteWatch.looked = true
	if err != nil {
		s.remoteWatch.mu.Unlock()
		return err // what was known last still counts
	}
	s.remoteWatch.entry, s.remoteWatch.shut = entry, entry == tailscale.Public
	s.remoteWatch.mu.Unlock()
	switch {
	case entry == tailscale.Public && was != tailscale.Public:
		log.Printf("api: Tailscale Funnel makes the address of the remote access public, so it is closed")
		s.gate.closeBrowsers() // each connects again, and by this address none can
		if s.cfg.Tell != nil {
			s.cfg.Tell(notifier.AddressEvent("Your remote address was public, so it is closed",
				fmt.Sprintf("Tailscale Funnel is on for port %d. Turn it off to use the address again.", served.Port)))
		}
	case was == tailscale.Public:
		log.Printf("api: the address of the remote access is private again, so it is open")
	}
	return nil
}

// lookAtRemote is for the user who has just put something right. What was found is in the status.
func (s *Server) lookAtRemote(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.WatchRemote(ctx); err != nil {
		refuseTailscale(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) isShutNow() bool {
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.shut
}

// isShut reports that a request comes by the closed address, or from a page of it. Whether allowed_origins has
// it as well does not matter.
func (s *Server) isShut(r *http.Request) bool {
	// With Helmyard's way through Tailscale nothing comes by Funnel, whatever address it names.
	if s.noFunnel.Load() && len(r.Header.Values(funnelHeader)) > 0 {
		return true
	}
	if s.cfg.Remote == nil || !s.isShutNow() {
		return false
	}
	return strings.EqualFold("https://"+r.Host, s.cfg.Remote.Origin) || strings.EqualFold(r.Header.Get("Origin"), s.cfg.Remote.Origin)
}

// openOrigins leaves the closed address out.
func (s *Server) openOrigins(all []string) []string {
	if !s.isShutNow() {
		return all
	}
	return slices.DeleteFunc(slices.Clone(all), func(one string) bool { return strings.EqualFold(one, s.cfg.Remote.Origin) })
}

// remoteWarning is what is wrong with the entry, "" for nothing that is known.
func (s *Server) remoteWarning() string {
	served := s.watched()
	if served == nil {
		return ""
	}
	s.remoteWatch.mu.Lock()
	entry, shut := s.remoteWatch.entry, s.remoteWatch.shut
	s.remoteWatch.mu.Unlock()
	switch {
	case shut && entry == "":
		return "Tailscale does not answer, so Helmyard does not know whether this address is private and keeps it closed: look at tailscale status"
	case entry == tailscale.Public:
		return fmt.Sprintf("Tailscale Funnel opens port %d to the whole internet, so Helmyard has closed this address: turn Funnel off for it", served.Port)
	case served.To != s.cfg.Port && !served.Made:
		return fmt.Sprintf("your own entry of Tailscale leads to port %s, and Helmyard has port %s now: change it, or set up another port here", served.To, s.cfg.Port)
	case served.To != s.cfg.Port:
		return "Helmyard has another port now, so this address does not lead to it any more: set it up again"
	case entry == tailscale.None:
		return "Tailscale does not serve this address any more: set it up again"
	case entry == tailscale.Foreign:
		return "Tailscale serves something else at this address now: set it up again with another port"
	}
	return ""
}
