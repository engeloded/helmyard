package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/engeloded/helmyard/internal/api"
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
	// Without a record that is not in force yet, a removal still waits for its restart.
	nothing := got.Way == "" && got.Problem == "" && got.InForce
	if nothing && !*c.json {
		fmt.Fprintln(c.stdout, "Nothing is set up here, so there is nothing to remove.")
		return nil
	}
	if got.Newer {
		return errors.New(plain(got.Problem) + ": run helmyard update, or go back to the version that made it")
	}
	c.sayWhatGoes(got)
	if !yes {
		ask := c.asker()
		if ask == nil {
			return errors.New("no terminal to ask: give --yes")
		}
		if !ask.yes("Remove it?") {
			return errors.New("cancelled, nothing was changed")
		}
	}
	var changed remoteChange
	if err := c.do(http.MethodDelete, "/api/remote", nil, &changed); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "The address was removed.")
	_, err := c.applied(changed)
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
	fmt.Fprintf(c.stdout, "This removes %s from Helmyard. Devices that use that address lose their connection,\n"+
		"unless allowed_origins in your configuration lists it too. Your proxy or tunnel stays as it is.\n", what)
}
