package doctor

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/engeloded/sessionbay/internal/remote"
)

// tunnelWait bounds what is asked of the service manager about the tunnel.
const tunnelWait = 8 * time.Second

// tunnel looks at what this machine has of a tunnel of Cloudflare. It needs no daemon, runs no cloudflared and
// asks nothing over the network. A cloudflared that the user set up themselves is not looked for: that would
// mean reading their files.
func (h *Host) tunnel(ctx context.Context, running *Running) []Check {
	if h.Cloudflared == nil || h.Tunnel == nil {
		return nil
	}
	record, err := remote.Load(h.DataDir)
	newer := errors.Is(err, remote.ErrNewer)
	if err != nil {
		record = nil // what the daemon says of it is enough
	}
	var out []Check
	if record != nil && record.Cloudflare != nil {
		out = h.tunnelInUse(ctx, record.Origin, running)
	}
	made, err := remote.MadeTunnel(h.DataDir)
	switch {
	case err != nil:
		out = append(out, Check{remoteArea, Warn, err.Error(), "see the tunnels with cloudflared tunnel list, then run sessionbay remote"})
	case made == nil || newer: // a newer record may name it
	case record == nil || record.Cloudflare == nil || record.Cloudflare.Tunnel.Name != made.Name:
		out = append(out, Check{remoteArea, Warn, "the tunnel made for https://" + made.Host + " may still be at Cloudflare, without an address here",
			"sessionbay remote off"})
	}
	return out
}

// tunnelInUse is at most one line: the first thing that keeps the address from working.
func (h *Host) tunnelInUse(ctx context.Context, origin string, running *Running) []Check {
	warn := func(why, fix string) []Check {
		return []Check{{remoteArea, Warn, why + ", so " + origin + " does not work", fix}}
	}
	if _, err := h.Cloudflared.Find(); err != nil {
		return warn("cloudflared is not found", "install cloudflared, or sessionbay remote off")
	}
	ctx, cancel := context.WithTimeout(ctx, tunnelWait)
	defer cancel()
	if !h.Tunnel.Active(ctx) {
		return warn("the service of the tunnel does not run (see "+h.Tunnel.LogCommand()+")", "sessionbay remote")
	}
	if running != nil && !h.hasTunnelSocket() {
		return warn("the daemon has no socket for the tunnel", h.restart())
	}
	return nil
}

func (h *Host) hasTunnelSocket() bool {
	path, err := remote.TunnelSocket(h.DataDir)
	if err != nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().Type() == fs.ModeSocket
}
