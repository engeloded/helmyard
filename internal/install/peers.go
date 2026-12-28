package install

import (
	"errors"
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/authkeys"
)

const peerLines = "the lines that let other Helmyards in"

// peerKeys are the lines of other Helmyards in the user's authorized_keys.
type peerKeys struct {
	file       string
	ids, names []string
	// changed are the names of lines that may let a key in for more than the bridge.
	changed []string
	// unread says why the file could not be read, and unsafe why it is not changed.
	unread, unsafe error
}

func readPeerKeys(home string) peerKeys {
	k := peerKeys{file: authkeys.Path(home)}
	var all []authkeys.Entry
	if all, k.unread = authkeys.List(k.file); k.unread != nil {
		return k
	}
	for _, one := range all {
		if !slices.Contains(k.ids, one.ID) {
			k.ids, k.names = append(k.ids, one.ID), append(k.names, one.Name)
		}
		if one.Problem != "" && !slices.Contains(k.changed, one.Name) {
			k.changed = append(k.changed, one.Name)
		}
	}
	if len(k.ids) > 0 {
		_, k.unsafe = authkeys.Check(k.file)
	}
	return k
}

func because(err error) string { return strings.TrimPrefix(err.Error(), "authkeys: ") }

// removePeers takes out what a purge named, and no other line. A file that is not plainly the user's own
// stays as it is, and does not keep the rest from being removed.
func (u *removal) removePeers() {
	if u.purge == nil || len(u.peers.ids) == 0 {
		return
	}
	for _, id := range u.peers.ids {
		if err := authkeys.Remove(u.peers.file, id); err != nil && !errors.Is(err, authkeys.ErrNone) {
			u.peers.unsafe = err
			return
		}
	}
	u.h.say("Removed from %s: %s: %s.", u.peers.file, peerLines, strings.Join(u.peers.names, ", "))
	u.peers = peerKeys{}
}

// sayPeers names the lines that stay.
func (u *removal) sayPeers() {
	k := u.peers
	if k.unread != nil {
		u.h.say("Whether %s has lines that let other Helmyards in is not known: %s", k.file, because(k.unread))
		return
	}
	if len(k.ids) == 0 {
		return
	}
	kept, why, use := "Kept", "", "Without the program they are of no use."
	if u.purge != nil && k.unsafe != nil {
		kept, why = "Left", " It was not changed: "+because(k.unsafe)+"."
	}
	if len(k.changed) > 0 {
		use = "Some were changed by hand, and SSH may still let the keys of " + strings.Join(k.changed, ", ") + " in."
	}
	u.h.say(`%s in %s: %s: %s.%s %s To remove them, delete the lines that have "helmyard-peer" and one of these names at their end.`,
		kept, k.file, peerLines, strings.Join(k.names, ", "), why, use)
}
