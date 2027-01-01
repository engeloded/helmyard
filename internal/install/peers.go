package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/authkeys"
)

const peerLines = "the lines that let other SessionBays in"

// peerKeys are the lines with SessionBay's mark in the user's authorized_keys.
type peerKeys struct {
	file string
	// ours are whole and run the program of this install. others may be anybody's, such as the user's
	// own login or a line of another install, and stay whatever is asked.
	ours, others []authkeys.Entry
	// unread says why the file could not be read, and unsafe why it is not changed.
	unread, unsafe error
}

func readPeerKeys(home, program string) peerKeys {
	k, programs := peerKeys{file: authkeys.Path(home)}, spellings(program)
	all, err := authkeys.List(k.file)
	if err != nil {
		k.unread = err
		return k
	}
	for _, one := range all {
		into := &k.others
		if one.Problem == "" && slices.Contains(programs, one.Program) {
			into = &k.ours
		}
		*into = append(*into, one)
	}
	k.ours, k.others = unique(k.ours), unique(k.others)
	if len(k.ours) > 0 {
		_, k.unsafe = authkeys.Check(k.file)
	}
	return k
}

// spellings are the paths with which a line runs the program: ours, and the one that the system tells,
// where folders are no links. A program that is a link itself is somebody else's, so then there is none.
func spellings(program string) []string {
	if info, err := os.Lstat(program); err == nil && !info.Mode().IsRegular() || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	out := []string{program}
	if folder, err := filepath.EvalSymlinks(filepath.Dir(program)); err == nil {
		out = append(out, filepath.Join(folder, filepath.Base(program)))
	}
	return slices.Compact(out)
}

func because(err error) string { return strings.TrimPrefix(err.Error(), "authkeys: ") }

func named(all []authkeys.Entry) string {
	out := make([]string, len(all))
	for i, one := range all {
		out[i] = one.Name + " (" + one.ID + ")"
	}
	return strings.Join(slices.Compact(out), ", ")
}

func withReasons(all []authkeys.Entry) string {
	out := make([]string, len(all))
	for i, one := range all {
		why := one.Problem
		if why == "" {
			why = fmt.Sprintf("it runs %q", one.Program)
		}
		out[i] = one.Name + " (" + one.ID + "): " + why
	}
	return strings.Join(out, "; ")
}

// show is what a purge asks about.
func (k peerKeys) show(h *Host) {
	if len(k.ours)+len(k.others) == 0 {
		return
	}
	switch {
	case k.unsafe != nil:
		h.say("  in %s: nothing, since %s", k.file, because(k.unsafe))
		h.say("    %s, so they stay: %s", peerLines, named(k.ours))
	case len(k.ours) == 0:
		h.say("  in %s: nothing", k.file)
	default:
		h.say("  in %s: %s: %s", k.file, peerLines, named(k.ours))
	}
	if len(k.others) > 0 {
		h.say("    not made by this SessionBay, so they stay: %s", withReasons(k.others))
	}
}

// removePeers takes out what a purge named, and no other line. A file that is not plainly the user's own
// stays as it is, and does not keep the rest from being removed.
func (u *removal) removePeers() {
	k := &u.peers
	if u.purge == nil || k.unsafe != nil || len(k.ours) == 0 {
		return
	}
	removed, err := authkeys.RemoveWhere(k.file, func(one authkeys.Entry) bool { return slices.Contains(k.ours, one) })
	if err != nil && removed == nil {
		k.unsafe = err
		return
	}
	// What is there now is told at the end, such as a line that was changed after the question.
	*k = readPeerKeys(u.h.Home, u.p.program)
	gone := slices.DeleteFunc(unique(removed), func(one authkeys.Entry) bool { return slices.Contains(k.ours, one) })
	if len(gone) > 0 {
		u.h.say("Removed from %s: %s: %s.", k.file, peerLines, named(gone))
	}
}

func unique(all []authkeys.Entry) (out []authkeys.Entry) {
	for _, one := range all {
		if !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	return out
}

// sayPeers names the lines that stay.
func (u *removal) sayPeers() {
	k := u.peers
	if k.unread != nil {
		u.h.say("Whether %s has lines that let other SessionBays in is not known: %s", k.file, because(k.unread))
		return
	}
	if len(k.ours) > 0 {
		kept, why := "Kept", ""
		if u.purge != nil {
			kept, why = "Left", " The file was changed by something else meanwhile."
			if k.unsafe != nil {
				why = " It was not changed: " + because(k.unsafe) + "."
			}
		}
		var runs []string
		for _, one := range k.ours {
			if program := fmt.Sprintf("%q", one.Program); !slices.Contains(runs, program) {
				runs = append(runs, program)
			}
		}
		u.h.say(`%s in %s: %s: %s.%s Without the program they are of no use. To remove them, delete the lines that run %s and have "sessionbay-peer" near their end.`,
			kept, k.file, peerLines, named(k.ours), why, strings.Join(runs, " or "))
	}
	if len(k.others) > 0 {
		u.h.say("Left in %s, as this SessionBay did not make them: %s. Look before you delete one: it can be your own login, or serve another SessionBay.",
			k.file, withReasons(k.others))
	}
}
