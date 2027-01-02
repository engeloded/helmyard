package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
)

// tunnelFile names the tunnel that SessionBay made or was about to make, in the data folder.
const tunnelFile = remote.TunnelFolder + "/tunnel.json"

// readTunnel notes the tunnels of the record and of the file of the tunnel, which can differ after a setup
// that stopped half way.
func (s *remoteSetup) readTunnel(data string) {
	if r := s.record; r != nil && r.Cloudflare != nil {
		s.tunnels = append(s.tunnels, r.Cloudflare.Tunnel)
	}
	made, err := remote.MadeTunnel(data)
	switch {
	case err != nil:
		s.unread = append(s.unread, tunnelFile)
	case made != nil && !slices.ContainsFunc(s.tunnels, func(t cloudflared.Tunnel) bool { return t.Name == made.Name }):
		s.tunnels = append(s.tunnels, *made)
	}
	names, err := remote.Names(data)
	if err != nil { // the address in use is known all the same
		for _, t := range s.tunnels {
			names = append(names, remote.Name{Host: t.Host})
		}
	}
	for _, one := range names {
		s.names = append(s.names, one.Host)
	}
	_, err = os.Lstat(remote.TunnelDir(data))
	s.tunnelSigns = len(s.tunnels) > 0 || !errors.Is(err, fs.ErrNotExist)
}

// undoTunnel takes away the service of the tunnel, then the tunnel at Cloudflare, and what this machine has of
// it at last. The service goes also when the rest cannot, or it would start again and again. While it may
// still run, nothing else is touched.
func (u *removal) undoTunnel(ctx context.Context) error {
	if u.endTunnelService(ctx); u.remote.stuck != "" {
		u.sayStuck()
		return ctx.Err()
	}
	var left []cloudflared.Tunnel
	for _, t := range u.remote.tunnels {
		err := u.deleteTunnel(ctx, t)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			left = append(left, t)
			u.h.say("warning: SessionBay could not delete the tunnel for %s at Cloudflare (%v). Do it yourself: %s",
				t.Host, err, t.DeleteCommand())
		default:
			u.h.say("The tunnel for %s was deleted at Cloudflare.", t.Host)
		}
	}
	u.remote.tunnelsLeft = left
	u.noteTunnel()
	return nil
}

// endTunnelService sets stuck to the command that stops the service, when its program may still run.
func (u *removal) endTunnelService(ctx context.Context) {
	if u.h.Tunnel == nil {
		return
	}
	service := u.h.Tunnel(remote.TunnelDir(u.p.data))
	err := service.Remove(ctx)
	if err == nil || !u.remote.tunnelSigns {
		return
	}
	u.h.say("warning: the service of the tunnel: %v", err)
	// Without a service manager that answers, nothing says that it stopped.
	if service.Reachable(ctx) != nil || service.Active(ctx) {
		u.remote.stuck = "systemctl --user disable --now " + cloudflared.UnitName
		if u.h.mac() {
			u.remote.stuck = fmt.Sprintf("launchctl bootout gui/%d/%s", u.h.UID, cloudflared.Label)
		}
	}
}

func (u *removal) sayStuck() {
	u.h.say("warning: the service of the tunnel may still run. Stop it with: %s", u.remote.stuck)
	for _, t := range u.remote.tunnels {
		u.h.say("Its tunnel for %s was not deleted. Once the service is stopped: %s", t.Host, t.DeleteCommand())
	}
}

func (u *removal) deleteTunnel(ctx context.Context, t cloudflared.Tunnel) error {
	if u.h.Cloudflared == nil {
		return cloudflared.ErrMissing
	}
	if err := remote.PrepareTunnel(u.p.data); err != nil {
		return err
	}
	return u.h.Cloudflared.Delete(ctx, remote.TunnelDir(u.p.data), t)
}

// noteTunnel forgets the tunnels that are gone. One that is left keeps its name and credentials here, unless
// the data goes.
func (u *removal) noteTunnel() {
	if len(u.remote.tunnels) == 0 {
		return
	}
	var err error
	if len(u.remote.tunnelsLeft) == 0 {
		err = remote.ForgetTunnel(u.p.data)
	}
	if r := u.remote.record; u.purge == nil && r != nil && r.Cloudflare != nil && !slices.Contains(u.remote.tunnelsLeft, r.Cloudflare.Tunnel) {
		err = errors.Join(err, remote.Remove(u.p.data))
	}
	if err != nil {
		u.h.say("warning: %v", err)
	}
}

// sayTunnel ends the uninstall with what only the user can delete.
func (u *removal) sayTunnel() {
	for _, name := range u.remote.names {
		u.h.say("Delete at Cloudflare yourself: the DNS record of %s, and its Access application if there is one (Zero\n"+
			"Trust > Access controls > Applications).", name)
	}
	switch {
	case len(u.remote.tunnelsLeft) > 0:
		u.h.say("Once the tunnel is deleted, ~/.cloudflared/cert.pem can go too, if nothing else uses it: whoever has it can\n" +
			"change tunnels and DNS names of your domain.")
	case len(u.remote.names) > 0 || len(u.remote.tunnels) > 0 || slices.Contains(u.remote.unread, tunnelFile):
		u.h.say("~/.cloudflared/cert.pem stays. Whoever has it can change tunnels and DNS names of your domain: delete it if\n" +
			"nothing else uses it.")
	}
	if u.purge == nil || len(u.remote.tunnelsLeft) == 0 {
		return
	}
	u.h.say("--purge deleted the data folder with the tunnel's credentials. Delete the tunnel yourself:")
	for _, t := range u.remote.tunnelsLeft {
		u.h.say("  %s", t.DeleteCommand())
	}
}
