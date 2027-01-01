package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/remote"
)

// wayNames are the ways that this program can set up, as the user reads them.
var wayNames = map[string]string{
	"tailscale":  "Tailscale    Private. Needs the Tailscale app on your phone too",
	"cloudflare": "Cloudflare   No app on the phone. Needs a domain at Cloudflare, which can read the traffic",
	"other":      "Other        An https address of my own, from a proxy or a tunnel that I run",
}

func remoteStatus(c *call, args []string) error {
	if len(args) > 0 {
		return errUsage
	}
	var got api.RemoteStatus
	if err := c.do(http.MethodGet, "/api/remote", nil, &got); err != nil {
		return err
	}
	c.printSetUp(got)
	c.remindNames(nil, got)
	c.printNext(got)
	return nil
}

// printSetUp says what is set up, and whether the daemon runs with it.
func (c *call) printSetUp(got api.RemoteStatus) {
	switch {
	case got.Problem != "":
		fmt.Fprintf(c.stdout, "Problem:  %s\n", plain(got.Problem))
	case got.Way != "":
		way := string(got.Way)
		switch got.Way {
		case remote.Other:
			way = "an address of your own"
		case remote.Tailscale:
			way = "Tailscale"
		case remote.Cloudflare:
			way = "Cloudflare"
		}
		state := "in force"
		if !got.InForce {
			state = "not in force yet: SessionBay needs a restart"
		}
		fmt.Fprintf(c.stdout, "Way:      %s\nAddress:  %s\nState:    %s\n", plain(way), plain(got.Origin), state)
		if got.Unproven {
			fmt.Fprintln(c.stdout, "Check:    it did not find this SessionBay there, and the address was saved all the same")
		}
	case !got.InForce:
		fmt.Fprintln(c.stdout, "The address was removed, but stays in force until SessionBay restarts.")
	default:
		fmt.Fprintln(c.stdout, "Nothing is set up here for your other devices.")
	}
	others := slices.DeleteFunc(slices.Clone(got.Origins), func(one string) bool { return strings.EqualFold(one, got.Origin) })
	if len(others) > 0 {
		fmt.Fprintf(c.stdout, "Other https addresses:  %s\n", plain(strings.Join(others, ", ")))
	}
	if got.Warning != "" {
		fmt.Fprintf(c.stdout, "Warning:  %s\n", plain(got.Warning))
	}
	if got.Changing {
		fmt.Fprintln(c.stdout, "A change is still under way. What it leaves is known in a minute.")
	}
	c.printLeftovers(got.Leftovers)
}

// printLeftovers names what is still there for an address that is gone, with the command that ends it.
func (c *call) printLeftovers(left []api.RemoteLeftover) {
	for _, one := range left {
		if one.Way == remote.Cloudflare {
			fmt.Fprintf(c.stdout, "Left:     the tunnel for %s may still be at Cloudflare. To delete it yourself: %s\n", plain(one.Origin), plain(one.Command))
			continue
		}
		fmt.Fprintf(c.stdout, "Left:     SessionBay could not take away %s. To do it yourself: %s\n", plain(one.Origin), plain(one.Command))
	}
}

func (c *call) printNext(got api.RemoteStatus) {
	var next string
	switch {
	case got.Newer:
		next = "sessionbay update, or go back to the version that made it"
	case got.Problem != "":
		next = "sessionbay remote off removes what cannot be used"
	case !got.InForce && got.Restart.How != "":
		next = plain(got.Restart.How)
	case !got.InForce && got.Way != "":
		next = "to restart, run sessionbay remote and give the same address again"
	case !got.InForce:
		next = "to restart, run sessionbay remote off"
	case got.Warning != "":
		next = "do what the warning says; sessionbay remote sets the address up again"
	case got.Way == "" && hasTunnel(got.Leftovers):
		next = "sessionbay remote goes on with the tunnel that is left; sessionbay remote off takes it away"
	case got.Way == "" && len(got.Leftovers) > 0:
		next = "sessionbay remote off tries again to take away what is left"
	case len(got.Origins) > 0:
		next = "sessionbay remote qr logs a phone in"
	default:
		next = "sessionbay remote sets up an address"
	}
	fmt.Fprintf(c.stdout, "Next:     %s\n", next)
}
