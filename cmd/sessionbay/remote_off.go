package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/remote"
)

// remoteOff removes what was set up here, after asking.
func remoteOff(c *call, args []string) error {
	if len(args) > 0 {
		return errUsage
	}
	yes := c.flags.Lookup("yes").Value.String() == "true"
	var got api.RemoteStatus
	if _, err := c.ask(http.MethodGet, "/api/remote", nil, &got); err != nil {
		return err
	}
	if got.Changing && got.Way == "" {
		return errors.New("a change of the remote access is still under way: try again in a minute")
	}
	// Without a record that is not in force yet, a removal still waits for its restart.
	nothing := got.Way == "" && got.Problem == "" && got.InForce
	if nothing && len(got.Leftovers) > 0 {
		return c.clearLeftovers(got.Leftovers, yes)
	}
	if nothing && len(got.Names) > 0 && !*c.json {
		var ask *asker
		if !yes {
			ask = c.asker()
		}
		c.remindNames(ask, got)
		return nil
	}
	if nothing && !*c.json {
		fmt.Fprintln(c.stdout, "Nothing is set up here, so there is nothing to remove.")
		return nil
	}
	if got.Newer {
		return errors.New(plain(got.Problem) + ": run sessionbay update, or go back to the version that made it")
	}
	if got.Way == remote.Tailscale {
		// The last look can be older than another name or account, which decides what a removal can take away.
		if _, err := ask(http.MethodPost, "/api/remote/look", nil); err == nil {
			got = api.RemoteStatus{}
			if _, err := c.ask(http.MethodGet, "/api/remote", nil, &got); err != nil {
				return err
			}
		}
	}
	c.sayWhatGoes(got)
	var ask *asker
	if !yes {
		if ask = c.asker(); ask == nil {
			return errors.New("no terminal to ask: give --yes")
		}
		if !ask.yes("Remove it?") {
			return errors.New("cancelled, nothing was changed")
		}
	}
	var changed remoteChange
	err := c.do(http.MethodDelete, "/api/remote", nil, &changed)
	if forgot, failed := c.forgetList(ask, err); failed != nil {
		return failed
	} else if forgot {
		err = c.do(http.MethodDelete, "/api/remote", nil, &changed)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "The address was removed.")
	if _, err := c.applied(changed); err != nil {
		return err
	}
	return c.sayWhatWasUndone(ask, got)
}

// sayWhatWasUndone looks whether what was made for the address is gone. was is the state before the removal.
func (c *call) sayWhatWasUndone(ask *asker, was api.RemoteStatus) error {
	if *c.json {
		return nil
	}
	var now api.RemoteStatus
	for until := time.Now().Add(undoWait); ; time.Sleep(restartEvery) {
		now = api.RemoteStatus{}
		if _, err := c.ask(http.MethodGet, "/api/remote", nil, &now); err != nil {
			return err
		}
		if !now.Changing || time.Now().After(until) {
			break
		}
	}
	tunnels := was.Leftovers
	if was.Way == remote.Cloudflare {
		tunnels = append(tunnels, api.RemoteLeftover{Way: was.Way, Origin: was.Origin})
	}
	switch {
	case now.Changing:
		what := "what it had Tailscale serve for it"
		if was.Way == remote.Cloudflare {
			what = "its tunnel"
		}
		fmt.Fprintf(c.stdout, "SessionBay is still taking away %s. sessionbay remote says later what is left.\n", what)
		return nil
	case len(now.Leftovers) > 0:
		c.printLeftovers(now.Leftovers)
	case was.OutOfReach != nil: // said before the question
	case was.Way == remote.Tailscale:
		fmt.Fprintln(c.stdout, "What SessionBay had Tailscale serve for it was taken away. tailscale serve status shows what is left there.")
	}
	c.sayTunnelsGone(tunnels, now.Leftovers)
	c.remindNames(ask, now)
	return nil
}

// clearLeftovers tries again to take away what an earlier change could not.
func (c *call) clearLeftovers(left []api.RemoteLeftover, yes bool) error {
	var ask *asker
	if !*c.json {
		c.printLeftovers(left)
	}
	if !yes {
		if ask = c.asker(); ask == nil {
			return errors.New("no terminal to ask: give --yes")
		}
		if !ask.yes("Try again to take it away?") {
			return errors.New("cancelled, nothing was changed")
		}
	}
	err := dropLeftovers("")
	var refused *client.Refusal
	if errors.As(err, &refused) && ask != nil {
		// Without the program of that way the daemon can never do it, so the user may have it forgotten.
		fmt.Fprintln(c.stdout, plain(refused.Message))
		if !ask.yes("Have you taken it away yourself, so that SessionBay can forget it?") {
			return errNothingSaved
		}
		if err = dropLeftovers("?forget=true"); err == nil {
			fmt.Fprintln(c.stdout, "Forgotten.")
			return c.remindNow(ask)
		}
	}
	switch {
	case err != nil:
	case *c.json:
		fmt.Fprintln(c.stdout, `{"cleared":true}`)
	default:
		fmt.Fprintln(c.stdout, "Taken away.")
		return c.remindNow(ask)
	}
	return err
}

// remindNow is remindNames for the state that a change has just made.
func (c *call) remindNow(ask *asker) error {
	if *c.json {
		return nil
	}
	var now api.RemoteStatus
	if _, err := c.ask(http.MethodGet, "/api/remote", nil, &now); err != nil {
		return err
	}
	c.remindNames(ask, now)
	return nil
}

// forgetList offers to drop the list of what is left when the daemon refuses because it cannot read it.
// Nothing else mends that. forgot says that the change can be tried again.
func (c *call) forgetList(ask *asker, err error) (forgot bool, failed error) {
	var refused *client.Refusal
	if !errors.As(err, &refused) || refused.Reason != "leftover" {
		return false, nil
	}
	if ask == nil {
		if !*c.json {
			fmt.Fprintln(c.stdout, "To deal with it, run this in a terminal without --yes.")
		}
		return false, nil
	}
	about, question := unreadList(refused.Message)
	fmt.Fprintf(c.stdout, "%s\n%s\n", plain(refused.Message), about)
	if !ask.yes(question) {
		return false, nil
	}
	failed = dropLeftovers("?forget=true")
	return failed == nil, failed
}

// unreadList says what the file that the daemon cannot read is for, and how the user looks for what it named.
func unreadList(message string) (about, question string) {
	if strings.Contains(message, remote.TunnelFolder+"/tunnel.json") {
		return "It names the tunnel that SessionBay made at Cloudflare. Look first: cloudflared tunnel list\n" +
			"and delete the one whose name begins with sessionbay- with: cloudflared tunnel delete -f ID", "Forget the file?"
	}
	return "It is the list of what Tailscale may still serve for SessionBay. Look first: tailscale serve status\n" +
		"and take away what was for SessionBay with: tailscale serve --https=PORT off (with sudo on Linux)", "Forget the list?"
}

// dropLeftovers asks the daemon to take away what is left, or to forget it. It answers with nothing.
func dropLeftovers(query string) error {
	_, err := ask(http.MethodDelete, "/api/remote/leftovers"+query, nil)
	return err
}

// sayWhatGoes tells what a removal takes away. With --json nothing but the answer is printed.
func (c *call) sayWhatGoes(got api.RemoteStatus) {
	if *c.json {
		return
	}
	what := "the address " + plain(got.Origin)
	if got.Problem != "" {
		fmt.Fprintln(c.stdout, plain(got.Problem))
		what = "the record of it"
	} else if got.Way == "" {
		what = "the address that was removed before"
	}
	after := "Your proxy or tunnel stays as it is."
	switch got.Way {
	case remote.Cloudflare:
		after = "SessionBay also ends its tunnel and deletes it at Cloudflare. The DNS record of the name and\n" +
			"the Access application stay, for you to delete."
	case remote.Tailscale:
		after = "SessionBay also takes away what it had Tailscale serve for it. An entry that you made\n" +
			"or changed yourself stays."
		if old := got.OutOfReach; old != nil {
			after = fmt.Sprintf("What Tailscale serves for it stays: this computer has\nanother name or account there now, so nobody gets to it. "+
				"With the old one it works again. Take it away\nthen: %s", plain(old.Command))
		}
	}
	unless := ",\nunless allowed_origins in your configuration lists it too"
	if got.Way == remote.Cloudflare {
		unless = "" // the name leads nowhere without the tunnel
	}
	fmt.Fprintf(c.stdout, "This removes %s from SessionBay. Devices that use that address lose their connection%s. %s\n", what, unless, after)
}
