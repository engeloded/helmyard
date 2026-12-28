package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/api"
)

// wayNames are the ways that this program can set up, as the user reads them.
var wayNames = map[string]string{
	"other": "An https address of my own, from a proxy or a tunnel that I run",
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
		if way == "other" {
			way = "an address of your own"
		}
		state := "in force"
		if !got.InForce {
			state = "not in force yet: Helmyard needs a restart"
		}
		fmt.Fprintf(c.stdout, "Way:      %s\nAddress:  %s\nState:    %s\n", plain(way), plain(got.Origin), state)
		if got.Unproven {
			fmt.Fprintln(c.stdout, "Check:    it did not find this Helmyard there, and the address was saved all the same")
		}
	case !got.InForce:
		fmt.Fprintln(c.stdout, "The address was removed, but stays in force until Helmyard restarts.")
	default:
		fmt.Fprintln(c.stdout, "Nothing is set up here for your other devices.")
	}
	others := slices.DeleteFunc(slices.Clone(got.Origins), func(one string) bool { return strings.EqualFold(one, got.Origin) })
	if len(others) > 0 {
		fmt.Fprintf(c.stdout, "Other https addresses:  %s\n", plain(strings.Join(others, ", ")))
	}
}

func (c *call) printNext(got api.RemoteStatus) {
	var next string
	switch {
	case got.Newer:
		next = "helmyard update, or go back to the version that made it"
	case got.Problem != "":
		next = "helmyard remote off removes what cannot be used"
	case !got.InForce && got.Restart.How != "":
		next = plain(got.Restart.How)
	case !got.InForce && got.Way != "":
		next = "to restart, run helmyard remote and give the same address again"
	case !got.InForce:
		next = "to restart, run helmyard remote off"
	case len(got.Origins) > 0:
		next = "helmyard remote qr logs a phone in"
	default:
		next = "helmyard remote sets up an address"
	}
	fmt.Fprintf(c.stdout, "Next:     %s\n", next)
}
