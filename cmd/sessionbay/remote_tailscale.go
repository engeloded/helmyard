package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// The way through Tailscale. What only the user can do is shown with its command and never run: the daemon
// only has Tailscale serve one port, and takes that away again.

const lookAgain = "Press Enter to look again, or q to leave: "

// afterRefusal is what the user does about a refusal of the daemon, besides what it says itself.
var afterRefusal = map[string]string{
	"tailscale_not_ready": "See what Tailscale says with: tailscale status",
	"tailscale_denied":    "Run that command once, then look again.",
	"port_taken":          "Look again and take the other port. What is served now: tailscale serve status",
	"funnel":              "What Funnel opens: tailscale funnel status. Turn it off for that port, or take the other one.",
}

// setUpTailscale asks until the address is set up or the user leaves. current is the one that it replaces.
func (c *call) setUpTailscale(ask *asker, current string) error {
	failed := false
	for {
		at, ok, err := c.choosePort(ask, current)
		var refused *client.Refusal
		if err == nil {
			failed = false
		}
		switch {
		case errors.As(err, &refused) && afterRefusal[refused.Reason] != "":
			c.sayRefused(refused)
			failed = true
		case err != nil:
			return err
		case ok:
			changed, err := c.putTailscale(ask, at)
			if errors.As(err, &refused) && afterRefusal[refused.Reason] != "" {
				c.sayRefused(refused)
				failed = true
				break
			}
			if err != nil {
				return err
			}
			return c.afterSaving(ask, at.Origin, changed,
				"Your phone needs the Tailscale app, signed in to the same account.")
		case at.Port != 0: // chosen, then left
			return c.leave(failed)
		}
		if !ask.again(lookAgain) {
			return c.leave(failed)
		}
	}
}

// leave ends a setup of which nothing came. One that was refused has failed.
func (c *call) leave(failed bool) error {
	fmt.Fprintln(c.stdout, "Nothing was changed.")
	if failed {
		return errNothingSaved
	}
	return nil
}

func (c *call) sayRefused(refused *client.Refusal) {
	fmt.Fprintf(c.stdout, "%s\n%s\n", plain(refused.Message), afterRefusal[refused.Reason])
}

// choosePort looks how far the machine is, says what the user has to do or which ports are free, and has one
// chosen. ok is false with a port of 0 when it is worth looking again, and with one when the user left.
func (c *call) choosePort(ask *asker, current string) (at api.TailscalePort, ok bool, err error) {
	var got api.TailscaleStatus
	if _, err := c.ask(http.MethodGet, "/api/remote/tailscale", nil, &got); err != nil {
		return at, false, err
	}
	if got.State != tailscale.Ready {
		c.printStep(got.Do, got.Command, got.Link)
		return at, false, nil
	}
	var free []api.TailscalePort
	var names []string
	for i, port := range got.Ports {
		switch port.Entry {
		case tailscale.None, tailscale.Ours:
			name := plain(port.Origin)
			if i == 0 {
				name += "  (suggested)"
			}
			if port.Entry == tailscale.Ours {
				name += "  (it leads to this SessionBay already)"
			}
			free, names = append(free, port), append(names, name)
		case tailscale.Public:
			fmt.Fprintf(c.stdout, "Port %d is open to the whole internet by Tailscale Funnel, so it is not used.\n", port.Port)
		default:
			fmt.Fprintf(c.stdout, "Port %d is taken: Tailscale serves something else there, which stays as it is.\n", port.Port)
		}
	}
	if len(free) == 0 {
		fmt.Fprintln(c.stdout, "No port is free. What is served now: tailscale serve status")
		return at, false, nil
	}
	i, chosen := ask.choose("Which port?", names)
	if !chosen {
		return free[0], false, nil
	}
	at = free[i]
	if current != "" && current != at.Origin {
		fmt.Fprintf(c.stdout, "This replaces %s. Devices that use it lose their connection, unless allowed_origins lists it too.\n", plain(current))
	}
	fmt.Fprintf(c.stdout, "Tailscale will serve %s and lead it to SessionBay (tailscale serve). Only your own network reaches it.\n"+
		"The login cookie goes to every service on that name, on any port.\n", plain(at.Origin))
	return at, ask.yes("Set it up?"), nil
}

// printStep says what the user does before there can be an address.
func (c *call) printStep(do, command, link string) {
	fmt.Fprintf(c.stdout, "%s.\n", plain(do))
	if command != "" {
		fmt.Fprintf(c.stdout, "Run this in another terminal:\n  %s\n", plain(command))
	}
	if link != "" {
		fmt.Fprintf(c.stdout, "  %s\n", plain(link))
	}
}

// putTailscale has the daemon set the address up, and after a refusal names what could not be taken away.
func (c *call) putTailscale(ask *asker, at api.TailscalePort) (remoteChange, error) {
	fmt.Fprintln(c.stdout, "Setting it up. The first time, the certificate can take a minute.")
	changed, err := c.putRemote(ask, map[string]any{"way": "tailscale", "port": at.Port, "anyway": false})
	var refused *client.Refusal
	if errors.As(err, &refused) {
		var now api.RemoteStatus
		if _, failed := c.ask(http.MethodGet, "/api/remote", nil, &now); failed == nil {
			c.printLeftovers(now.Leftovers)
		}
		if afterRefusal[refused.Reason] == "" && refused.Reason != halfDone {
			fmt.Fprintln(c.stdout, "Nothing was changed.")
		}
	}
	return changed, err
}
