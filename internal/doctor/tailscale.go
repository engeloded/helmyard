package doctor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// tailscaleWait bounds all that doctor asks of tailscale, which can hang when its service does.
const tailscaleWait = 8 * time.Second

// tailscaleEntry looks at what Tailscale serves for this SessionBay now. It needs no daemon, and asks nothing
// of the program when SessionBay never had it serve anything.
func (h *Host) tailscaleEntry(ctx context.Context) []Check {
	if h.Tailscale == nil {
		return nil
	}
	record, err := remote.Load(h.DataDir)
	if err != nil {
		record = nil // what the daemon says of it is enough
	}
	var served *remote.Served
	if record != nil {
		served = record.Tailscale
	}
	places, listErr := remote.ToUndo(h.DataDir)
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(h.TailscaleWait, tailscaleWait))
	defer cancel()
	var out []Check
	if served != nil {
		out = h.lookAt(ctx, served.Place)
	}
	if listErr != nil {
		out = append(out, Check{remoteArea, Warn, listErr.Error(), "see what is served with tailscale serve status, then run sessionbay remote"})
	}
	for _, at := range places {
		if served == nil || served.Place != at {
			out = append(out, h.leftover(ctx, at)...)
		}
	}
	return out
}

func (h *Host) lookAt(ctx context.Context, at tailscale.Place) []Check {
	warn := func(message, fix string) []Check { return []Check{{remoteArea, Warn, message, fix}} }
	silent := func() []Check {
		return warn("Tailscale did not answer, so "+at.Origin()+" could not be looked at", "tailscale status")
	}
	machine, err := h.Tailscale.Machine(ctx)
	switch {
	case err != nil:
		return silent()
	case machine.State == tailscale.Missing:
		return warn("tailscale is not found, so "+at.Origin()+" does not work", "install Tailscale, or sessionbay remote off")
	case machine.State != tailscale.Ready:
		why, fix := h.notReady(machine.State)
		return warn(why+", so "+at.Origin()+" does not work", fix)
	case machine.Name != at.Name:
		return warn("this machine is "+machine.Name+" in Tailscale now, so "+at.Origin()+" leads nowhere", "sessionbay remote")
	}
	entry, err := h.Tailscale.Look(ctx, at)
	switch {
	case errors.Is(err, tailscale.ErrDenied), err != nil:
		return silent()
	case entry == tailscale.None:
		return warn("Tailscale does not serve "+at.Origin()+" any more", "sessionbay remote")
	case entry == tailscale.Foreign:
		return warn("Tailscale serves something else at "+at.Origin()+" now", "sessionbay remote, and take another port")
	case entry == tailscale.Public:
		return []Check{{remoteArea, Fail, "Tailscale Funnel opens " + at.Origin() + " to the whole internet, so SessionBay closes it",
			fmt.Sprintf("turn Funnel off for port %d; tailscale funnel status shows it", at.Port)}}
	}
	return nil
}

func (h *Host) notReady(state tailscale.State) (why, fix string) {
	in := func(command string) string {
		if h.mac() {
			return "open the Tailscale app"
		}
		return command
	}
	switch state {
	case tailscale.SignedOut:
		return "this computer is not signed in to Tailscale", in("sudo tailscale up")
	case tailscale.Stopped:
		return "Tailscale is turned off", in("sudo tailscale up")
	}
	return "the network has no HTTPS certificates for this machine",
		"turn on MagicDNS and HTTPS certificates: https://login.tailscale.com/admin/dns"
}

// leftover is an entry on the list of what is to be taken away. One that is gone meanwhile is not named.
func (h *Host) leftover(ctx context.Context, at tailscale.Place) []Check {
	view, err := h.Tailscale.View(ctx, at)
	switch {
	case err != nil:
		return []Check{{remoteArea, Warn, at.Origin() + " may still be served for an address that is gone", at.OffCommand()}}
	case view.Entry == tailscale.Ours || view.Entry == tailscale.Public:
		return []Check{{remoteArea, Warn, at.Origin() + " is still served for an address that is gone", at.OffCommand()}}
	case view.LeadsHere:
		return []Check{{remoteArea, Warn, at.Origin() + " is of an address that is gone. You changed what Tailscale serves there, and it still leads to SessionBay", at.OffCommand()}}
	}
	return nil
}
