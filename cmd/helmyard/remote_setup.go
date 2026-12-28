package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/engeloded/helmyard/internal/api"
	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/remote"
)

// saveable are the outcomes of the check with which the address may be right all the same.
var saveable = map[string]bool{"sign_in": true, "unreachable": true, "untrusted_certificate": true}

// errNothingSaved ends a setup that was refused.
var errNothingSaved = errors.New("nothing was saved")

// setUpRemote asks for an address and saves it. Without somebody to ask it only tells what there is.
func (c *call) setUpRemote() error {
	var got api.RemoteStatus
	raw, err := c.ask(http.MethodGet, "/api/remote", nil, &got)
	if err != nil {
		return err
	}
	if err := c.printJSON(raw); err != nil {
		return err
	}
	c.printSetUp(got)
	ask := c.asker()
	if ask == nil {
		c.printNext(got)
		fmt.Fprint(c.stdout, "\nTo set an address up, run helmyard remote in a terminal. Also:\n"+remoteUsage)
		return nil
	}
	if got.Problem != "" {
		c.printNext(got)
		return errors.New("an address cannot be set up over this record")
	}
	c.warn(got.ConnectedServers)
	way, ok, err := c.chooseWay(ask, got)
	if err != nil || !ok {
		return err
	}
	return c.saveAddress(ask, way, got.Origin)
}

// warn says, before anything is asked, what an address for other devices gives away.
func (c *call) warn(servers int) {
	fmt.Fprint(c.stdout, "\nWhoever logs in at the address can run programs on this computer as you.\n"+
		"On a computer of an employer, you need its permission first.\n")
	if servers > 0 {
		many := "servers"
		if servers == 1 {
			many = "server"
		}
		fmt.Fprintf(c.stdout, "A login here also reaches the %d %s that you connected.\n", servers, many)
	}
	fmt.Fprintln(c.stdout)
}

func (c *call) chooseWay(ask *asker, got api.RemoteStatus) (remote.Way, bool, error) {
	var ways []remote.Way
	var names []string
	for _, way := range got.Ways {
		if name, known := wayNames[string(way)]; known {
			ways, names = append(ways, way), append(names, name)
		}
	}
	switch len(ways) {
	case 0:
		return "", false, errors.New("this program knows none of the ways that the daemon offers: restart the daemon after an update")
	case 1:
		fmt.Fprintf(c.stdout, "The way to set it up: %s.\n", names[0])
	}
	i, ok := ask.choose("Which way?", names)
	if !ok {
		fmt.Fprintln(c.stdout, "Nothing was changed.")
		return "", false, nil
	}
	return ways[i], true, nil
}

// saveAddress asks until an address is taken or the user leaves. current is the one that it replaces.
func (c *call) saveAddress(ask *asker, way remote.Way, current string) error {
	if current != "" {
		fmt.Fprintf(c.stdout, "This replaces %s. Devices that use it lose their connection, unless allowed_origins lists it too.\n", plain(current))
	}
	for {
		typed := ask.line("Address, such as https://helmyard.example.com (Enter to leave): ")
		if typed == "" {
			fmt.Fprintln(c.stdout, "Nothing was changed.")
			return nil
		}
		changed, err := c.putAddress(ask, way, typed)
		var refused *client.Refusal
		if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
			fmt.Fprintln(c.stdout, plain(refused.Message))
			continue
		}
		if err != nil {
			return err
		}
		return c.afterSaving(ask, typed, changed)
	}
}

// putAddress has the daemon check and save it, and asks about one that could not be checked.
func (c *call) putAddress(ask *asker, way remote.Way, typed string) (changed remoteChange, err error) {
	body := map[string]any{"way": way, "origin": typed, "anyway": false}
	fmt.Fprintln(c.stdout, "Checking the address. This can take some seconds.")
	_, err = c.ask(http.MethodPut, "/api/remote", body, &changed)
	var refused *client.Refusal
	if errors.As(err, &refused) && saveable[refused.Reason] {
		fmt.Fprintln(c.stdout, plain(refused.Message))
		if !ask.yes("Save it anyway?") {
			fmt.Fprintln(c.stdout, "Nothing was changed.")
			return changed, errNothingSaved
		}
		body["anyway"] = true
		_, err = c.ask(http.MethodPut, "/api/remote", body, &changed)
	}
	if errors.As(err, &refused) && refused.Status != http.StatusBadRequest && refused.Reason != "half_done" {
		fmt.Fprintln(c.stdout, "Nothing was changed.")
	}
	return changed, err
}

// afterSaving waits for the restart, and then offers the QR code.
func (c *call) afterSaving(ask *asker, typed string, changed remoteChange) error {
	fmt.Fprintln(c.stdout, "The address is saved.")
	if inForce, err := c.applied(changed); err != nil || !inForce {
		return err
	}
	if !ask.yes("Log a phone in now with a QR code?") {
		fmt.Fprintln(c.stdout, "Later: helmyard remote qr")
		return nil
	}
	// The daemon took it, so it can be read here as well.
	origin, err := remote.ParseOrigin(typed)
	if err != nil {
		return err
	}
	return c.showCode(origin)
}
