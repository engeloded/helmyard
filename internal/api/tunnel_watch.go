package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/remote"
)

// Whether Access guards the address of a tunnel is only seen from outside, and the user can change it at any
// time. The door turns away whoever comes without it. This is so that the user knows.

const (
	// bareFor is how long the user is warned of a request that came without Access.
	bareFor = 24 * time.Hour
	// outsideEvery is how often the public address is asked at.
	outsideEvery = 15 * time.Minute
)

type tunnelWatch struct {
	mu sync.Mutex
	// bareAt is when a request last came without Access.
	bareAt time.Time
	// stopped says that the tunnel's program did not run at the last look.
	stopped bool
	// outside is what a stranger found at the address at outsideAt, "" before the first time.
	outside   remote.Outcome
	outsideAt time.Time
	// gone and unconnected are what Cloudflare last said of the tunnel. The sign-in answers a stranger all the same.
	gone, unconnected bool
}

// bare is told of each request without a token.
func (t *tunnelWatch) bare(s *Server) func() {
	return func() {
		now := s.now()
		t.mu.Lock()
		known := t.isRecent(now)
		t.bareAt = now
		t.mu.Unlock()
		if known {
			return
		}
		log.Print("api: a request came through the tunnel without a token of Cloudflare Access and was turned away")
		if s.cfg.Tell != nil {
			s.cfg.Tell(notifier.AddressEvent("Cloudflare does not guard your remote address",
				"A request came through without Cloudflare Access, and SessionBay turned it away. Look at the Access application of this address."))
		}
	}
}

func (t *tunnelWatch) isRecent(now time.Time) bool {
	return !t.bareAt.IsZero() && now.Sub(t.bareAt) < bareFor
}

// lookAtTunnel needs the lock on looking. The user who asks has just put something right, so the address is asked
// at in any case, and what it says now counts for more than what came before.
func (s *Server) lookAtTunnel(ctx context.Context, asked bool) {
	record, watch := s.cfg.Remote, &s.tunnelWatch
	if s.tunnel == nil || s.cfg.Tunnel == nil {
		return
	}
	active := s.cfg.Tunnel.Active(ctx)
	if ctx.Err() != nil {
		return
	}
	now := s.now()
	watch.mu.Lock()
	if watch.stopped == active {
		log.Printf("api: the program of the tunnel runs: %v", active)
	}
	watch.stopped = !active
	// What may only have been a moment without a network is looked at again soon.
	again := watch.unconnected || watch.outside == remote.OutcomeUnreachable || watch.outside == remote.OutcomeUntrusted
	due := active && (asked || again || watch.outsideAt.IsZero() || now.Sub(watch.outsideAt) >= outsideEvery)
	watch.mu.Unlock()
	if !due {
		return
	}
	outcome := remote.CheckAccess(ctx, record.Origin, record.Cloudflare.Rule.Host(), refusedTunnel, s.addressVia)
	there, link := s.lookAtConnection(ctx, record.Cloudflare.Tunnel)
	if ctx.Err() != nil {
		return
	}
	watch.mu.Lock()
	watch.outside, watch.outsideAt = outcome, now
	watch.gone, watch.unconnected = !there, link == cloudflared.LinkDown
	if asked && outcome == remote.OutcomeHere {
		watch.bareAt = time.Time{}
	}
	watch.mu.Unlock()
}

// lookAtConnection takes the tunnel for one that is well as long as nothing else is known: a user who has signed
// cloudflared out again still has a tunnel that runs.
func (s *Server) lookAtConnection(ctx context.Context, tunnel cloudflared.Tunnel) (there bool, link cloudflared.Link) {
	if s.cfg.Cloudflared == nil {
		return true, cloudflared.LinkUnknown
	}
	if _, err := s.cfg.Cloudflared.Cert(); err != nil {
		return true, cloudflared.LinkUnknown
	}
	there, link, err := s.cfg.Cloudflared.Look(ctx, s.cfg.Tunnel.Folder, tunnel)
	if err != nil {
		log.Printf("api: whether the tunnel is connected is not known: %v", err)
		return true, cloudflared.LinkUnknown
	}
	return there, link
}

// tunnelWarning is what is wrong with the address of the tunnel, "" for nothing that is known.
func (s *Server) tunnelWarning() string {
	watch := &s.tunnelWatch
	watch.mu.Lock()
	defer watch.mu.Unlock()
	switch {
	case watch.stopped:
		return "the program of the tunnel does not run, so this address does not work. See: " + s.tunnelLog()
	case watch.outside == remote.OutcomeOpen:
		return "Cloudflare Access does not guard this address. SessionBay turns away everybody who comes without it, you too: look at the Access application of this address"
	case watch.gone:
		return goneTunnel
	case watch.unconnected:
		return "cloudflared runs, but has no connection to Cloudflare, so this address does not work. A firewall may stop it: it needs port 7844 to the internet. See: " + s.tunnelLog()
	case watch.isRecent(s.now()):
		return "in the last 24 hours a request came through the tunnel without Cloudflare Access, and SessionBay turned it away: look at the Access application of this address"
	case watch.outside == remote.OutcomeOther:
		return "something else than the sign-in of your team answers at this address: look at the Access application, and at the DNS record of this name"
	case watch.outside == remote.OutcomeUnreachable, watch.outside == remote.OutcomeUntrusted:
		return "this address could not be reached from this machine at the last look. Is it online, and does the name still lead to the tunnel?"
	}
	return ""
}
