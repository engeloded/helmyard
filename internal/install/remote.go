package install

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// remoteSetup is what was set up for the user's other devices, as it was before the uninstall began.
type remoteSetup struct {
	record *remote.Record
	// places are the entries of Tailscale that SessionBay made, or was about to make.
	places []tailscale.Place
	// unread are the files that say what was set up and cannot be understood.
	unread []string
	// proxy says that there is an address whose proxy or tunnel is the user's to remove.
	proxy bool
	// left are the entries that could not be taken away.
	left []tailscale.Place
	// tunnels are those of Cloudflare that SessionBay made, or was about to make, and tunnelsLeft those that
	// could not be deleted.
	tunnels, tunnelsLeft []cloudflared.Tunnel
	// names are those that the DNS may still lead to a tunnel of SessionBay.
	names []string
	// tunnelSigns says that there was a tunnel, and stuck how to stop its service when that may still run.
	tunnelSigns bool
	stuck       string
}

// readRemote looks before the data goes, since --purge deletes these files.
func readRemote(data string) remoteSetup {
	var out remoteSetup
	_, err := os.Lstat(filepath.Join(data, remote.RecordFile))
	there := !errors.Is(err, fs.ErrNotExist)
	if out.record, err = remote.Load(data); err != nil {
		out.unread = append(out.unread, remote.RecordFile)
	}
	out.proxy = there && (out.record == nil || out.record.Way == remote.Other)
	if out.places, err = remote.ToUndo(data); err != nil {
		out.unread = append(out.unread, remote.UndoFile)
	}
	if r := out.record; r != nil && r.Tailscale != nil && !r.Tailscale.Made {
		out.places = slices.DeleteFunc(out.places, func(at tailscale.Place) bool { return at == r.Tailscale.Place })
	}
	if at := out.madeEntry(); at != nil && !slices.Contains(out.places, *at) {
		out.places = append(out.places, *at)
	}
	out.readTunnel(data)
	return out
}

// madeEntry is that of the record, if SessionBay made it.
func (s *remoteSetup) madeEntry() *tailscale.Place {
	if s.record == nil || s.record.Tailscale == nil || !s.record.Tailscale.Made {
		return nil
	}
	return &s.record.Tailscale.Place
}

// sayUnread warns of files that name what is to undo and cannot be understood, before --purge is agreed to, with
// which they go.
func (u *removal) sayUnread(purge bool) {
	goes := ""
	if purge {
		goes = ", and --purge deletes it"
	}
	for _, file := range u.remote.unread {
		u.h.say("warning: %s cannot be read, so what it names is not undone%s. %s", filepath.Join(u.p.data, file), goes,
			u.lookAt(file))
	}
}

// lookAt is how the user finds what a file named. The record can have named either.
func (u *removal) lookAt(file string) string {
	const (
		served  = "Look at\nwhat Tailscale serves with: tailscale serve status"
		tunnels = "Look at\nthe tunnels at Cloudflare with: cloudflared tunnel list"
	)
	switch {
	case file == tunnelFile:
		return tunnels
	case file == remote.RecordFile && u.remote.tunnelSigns:
		return served + "\nLook at the tunnels at Cloudflare with: cloudflared tunnel list"
	}
	return served
}

// undoRemote takes away what SessionBay made for an address. The daemon has stopped, so it asks Tailscale and
// Cloudflare itself. What it cannot do never ends the uninstall here: the command for it is named.
func (u *removal) undoRemote(ctx context.Context) error {
	u.remote = readRemote(u.p.data) // an address can have been set up while the user was asked
	if err := u.undoEntries(ctx); err != nil {
		return err
	}
	return u.undoTunnel(ctx)
}

// undoEntries takes away the entries of Tailscale.
func (u *removal) undoEntries(ctx context.Context) error {
	if len(u.remote.places) == 0 {
		return nil
	}
	for _, at := range u.remote.places {
		left, err := false, error(tailscale.ErrMissing)
		if u.h.Tailscale != nil {
			left, err = u.h.Tailscale.Unserve(ctx, at)
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, tailscale.ErrOtherName):
			u.h.say("kept: %s is of another name or account of this machine in Tailscale. Nobody gets to it there now, but with\n"+
				"that name or account it works again. Take it away then: %s", at.Origin(), at.OffCommand())
		case errors.Is(err, tailscale.ErrChanged):
			u.remote.left = append(u.remote.left, at)
			u.h.say("kept: you changed what Tailscale serves at %s, and it still leads to SessionBay's port. To take it\naway: %s",
				at.Origin(), at.OffCommand())
		case err != nil:
			u.remote.left = append(u.remote.left, at)
			u.h.say("warning: SessionBay could not take away %s (%v). Do it yourself: %s", at.Origin(), err, at.OffCommand())
		case left:
			u.h.say("kept: Tailscale serves something else at %s now, so it stays.", at.Origin())
		default:
			u.h.say("Tailscale does not serve %s any more.", at.Origin())
		}
	}
	if u.purge == nil {
		u.noteRemote()
	}
	return nil
}

// noteRemote has the kept data say what is true now: only what is left is on the list, and an address whose
// entry is gone is no address any more.
func (u *removal) noteRemote() {
	err := remote.SaveUndo(u.p.data, u.remote.left)
	if at := u.remote.madeEntry(); at != nil && !slices.Contains(u.remote.left, *at) {
		err = errors.Join(err, remote.Remove(u.p.data))
	}
	if err != nil {
		u.h.say("warning: %v", err)
	}
}

// sayRemote ends the uninstall with what is left to the user.
func (u *removal) sayRemote() {
	if u.remote.proxy {
		u.h.say("Your own proxy or tunnel is not changed and still leads to this machine's port: remove it there.")
	}
	if r := u.remote.record; r != nil && r.Tailscale != nil && !r.Tailscale.Made {
		u.h.say("Tailscale served %s before SessionBay used it, so that stays. To take it away: %s",
			r.Origin, r.Tailscale.OffCommand())
	}
	u.sayTunnel()
	if u.purge == nil || len(u.remote.left) == 0 {
		return
	}
	u.h.say("--purge deleted SessionBay's list of what Tailscale still serves for it. Take it away yourself:")
	for _, at := range u.remote.left {
		u.h.say("  %s", at.OffCommand())
	}
}
