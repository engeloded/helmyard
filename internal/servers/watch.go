package servers

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"
)

const (
	// lookAround is how often it is looked whether this machine has slept or is in another network.
	lookAround = 5 * time.Second
	// answers is how long a link has after that to show that it lives.
	answers = 8 * time.Second
	// patience is how long an attempt has before a new reason to try ends it.
	patience = 3 * time.Second
)

// watch tries again at once when there is new hope: this machine was asleep, or a network or a VPN
// came or went.
func (h *Hub) watch(ctx context.Context) {
	addresses, at := h.cfg.Addresses(), h.cfg.Now()
	ticker := time.NewTicker(h.cfg.LookAround)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now, found := h.cfg.Now(), h.cfg.Addresses()
		// By the clock on the wall: the other one stands still during the sleep.
		slept := now.Round(0).Sub(at.Round(0)) > h.cfg.LookAround+10*time.Second
		if slept || found != addresses {
			h.stir(slept)
		}
		addresses, at = found, now
	}
}

func (h *Hub) stir(slept bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.members {
		switch {
		case m.link != nil:
			go m.link.Check(answers)
		case !m.status.needsUser():
			// The clock of an attempt stood still during the sleep.
			m.try(slept || time.Since(m.began) >= patience && !m.spared)
		}
	}
}

// needsUser says that trying again by itself is of no use, or does harm. Another host key is seen
// before any key of ours is shown, and can be that of a machine with the same address in the network
// of now.
func (s Status) needsUser() bool { return s.State == Attention && s.Reason != ReasonHostKey }

// try asks for an attempt now. An attempt that is under way goes on, unless it is to be given up. It
// needs the hub's lock.
func (m *member) try(giveUp bool) {
	select {
	case m.wake <- struct{}{}:
	default: // it was asked already
	}
	if m.giveUp != nil && giveUp {
		m.spared = true
		m.giveUp()
	}
}

// localAddresses are those of this machine by which others could reach it.
func localAddresses() string {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	var out []string
	for _, one := range all {
		if network, ok := one.(*net.IPNet); ok && network.IP.IsGlobalUnicast() {
			out = append(out, network.String())
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}
