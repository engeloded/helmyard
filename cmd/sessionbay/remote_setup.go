package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/remote"
)

// saveable are the outcomes of the check with which the address may be right all the same.
var saveable = map[string]bool{"sign_in": true, "unreachable": true, "untrusted_certificate": true, "no_connection": true}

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
		c.remindNames(nil, got)
		c.printNext(got)
		fmt.Fprint(c.stdout, "\nTo set an address up, run sessionbay remote in a terminal. Also:\n"+remoteUsage)
		return nil
	}
	if got.Problem != "" {
		c.printNext(got)
		return errors.New("an address cannot be set up over this record")
	}
	c.remindNames(ask, got)
	c.warn(got.ConnectedServers)
	way, ok, err := c.chooseWay(ask, got)
	if err != nil || !ok {
		return err
	}
	switch way {
	case remote.Tailscale:
		return c.setUpTailscale(ask, got.Origin)
	case remote.Cloudflare:
		return c.setUpCloudflare(ask, got.Origin)
	}
	return c.saveAddress(ask, way, got)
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
		fmt.Fprintf(c.stdout, "The way to set it up: %s.\n", strings.Join(strings.Fields(names[0])[1:], " "))
	}
	i, ok := ask.choose("Which way?", names)
	if !ok {
		fmt.Fprintln(c.stdout, "Nothing was changed.")
		return "", false, nil
	}
	return ways[i], true, nil
}

// saveAddress asks until an address is taken or the user leaves. was is what it replaces.
func (c *call) saveAddress(ask *asker, way remote.Way, was api.RemoteStatus) error {
	switch was.Way {
	case "":
	case remote.Cloudflare: // the name leads nowhere without the tunnel
		fmt.Fprintf(c.stdout, "This replaces %s and deletes its tunnel. Devices that use it lose their connection.\n", plain(was.Origin))
	default:
		fmt.Fprintf(c.stdout, "This replaces %s. Devices that use it lose their connection, unless allowed_origins lists it too.\n", plain(was.Origin))
	}
	for {
		typed := ask.line("Address, such as https://sessionbay.example.com (Enter to leave): ")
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
		// The daemon took it, so it can be read here as well.
		origin, err := remote.ParseOrigin(typed)
		if err != nil {
			return err
		}
		return c.afterSaving(ask, origin, changed, "")
	}
}

// halfDone is the reason of a change that the daemon could neither finish nor put back.
const halfDone = "half_done"

// putAddress has the daemon check and save an address of the user's own.
func (c *call) putAddress(ask *asker, way remote.Way, typed string) (remoteChange, error) {
	fmt.Fprintln(c.stdout, "Checking the address. This can take some seconds.")
	changed, err := c.putRemote(ask, map[string]any{"way": way, "origin": typed, "anyway": false})
	var refused *client.Refusal
	if errors.As(err, &refused) && refused.Status != http.StatusBadRequest && refused.Reason != halfDone {
		fmt.Fprintln(c.stdout, "Nothing was changed.")
	}
	return changed, err
}

// putRemote asks the daemon for the change, and asks the user about what only they can decide: an address
// that could not be checked, and a list of the daemon that cannot be read.
func (c *call) putRemote(ask *asker, body map[string]any) (changed remoteChange, err error) {
	_, err = c.ask(http.MethodPut, "/api/remote", body, &changed)
	if forgot, failed := c.forgetList(ask, err); failed != nil {
		return changed, failed
	} else if forgot {
		_, err = c.ask(http.MethodPut, "/api/remote", body, &changed)
	}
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
	return changed, err
}

// afterSaving waits for the restart, and then offers the QR code. before is what the phone needs first.
func (c *call) afterSaving(ask *asker, origin string, changed remoteChange, before string) error {
	fmt.Fprintln(c.stdout, "The address is saved.")
	if inForce, err := c.applied(changed); err != nil || !inForce {
		return err
	}
	if err := c.remindNow(ask); err != nil { // the way before can have been a tunnel
		return err
	}
	if before != "" {
		fmt.Fprintln(c.stdout, before)
	}
	if !ask.yes("Log a phone in now with a QR code?") {
		fmt.Fprintln(c.stdout, "Later: sessionbay remote qr")
		return nil
	}
	return c.showCode(origin)
}
