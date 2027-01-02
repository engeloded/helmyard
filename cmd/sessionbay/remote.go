package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/peer"
)

const (
	shortID = 8  // how much of a login's id is shown, unless two begin alike
	maxName = 60 // of a device's name in a terminal
	// maxSentence bounds any other text that the daemon sends, such as why it refuses.
	maxSentence = 500
)

// remoteCommands are what "sessionbay remote" can do, each with what follows its name. Alone, it sets up.
var remoteCommands = map[string]func(c *call, args []string) error{
	"status":  remoteStatus,
	"qr":      remoteQR,
	"off":     remoteOff,
	"devices": remoteDevices,
}

// remoteCommand is about reaching this SessionBay from the user's other devices.
func remoteCommand() func([]string, io.Writer, io.Writer) int {
	var yes *bool
	return sessionCommand("remote", func(f *flag.FlagSet) { yes = f.Bool("yes", false, "off: do not ask") }, func(c *call) error {
		name, args := "", c.args
		if len(args) > 0 {
			name, args = args[0], args[1:]
		}
		if len(c.tail) > 0 || *yes && name != "off" {
			return errUsage
		}
		if name == "" {
			return plainly(c.setUpRemote())
		}
		command, ok := remoteCommands[name]
		if !ok {
			return errUsage
		}
		return plainly(command(c, args))
	})
}

// plainly makes what the daemon refused safe for a terminal.
func plainly(err error) error {
	var refused *client.Refusal
	if errors.As(err, &refused) {
		refused.Message = plain(refused.Message)
	}
	return err
}

// plain is a text of the daemon or the user as it can be printed on a terminal.
func plain(text string) string { return peer.Plain(text, maxSentence) }

func remoteDevices(c *call, args []string) error {
	switch {
	case len(args) == 0, len(args) == 1 && args[0] == "list":
		return c.listDevices()
	case len(args) == 2 && args[0] == "remove" && args[1] != "":
		return c.removeDevice(args[1])
	}
	return errUsage
}

// login is one logged-in browser, as the daemon lists it.
type login struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	Active     bool      `json:"active"`
}

// shown is the name in a terminal. Whoever logged in chose it, so it is not trusted.
func (l login) shown() string {
	return cmp.Or(peer.Plain(l.Name, maxName), "Unknown browser")
}

type loginList struct {
	Items []login `json:"items"`
}

func (c *call) listDevices() error {
	var got loginList
	if err := c.do(http.MethodGet, "/api/logins", nil, &got); err != nil {
		return err
	}
	if len(got.Items) == 0 {
		fmt.Fprintln(c.stdout, "No browser is logged in. Log one in with: sessionbay login")
		return nil
	}
	ids := shortIDs(got.Items)
	table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tFIRST LOGIN\tLAST USED")
	for i, one := range got.Items {
		// The daemon notes a use once an hour at most, so only the day is told.
		used := one.LastUsedAt.Local().Format(time.DateOnly)
		if one.Active {
			used = "now"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", ids[i], one.shown(), one.CreatedAt.Local().Format(time.DateOnly), used)
	}
	return table.Flush()
}

// shortIDs gives the beginning of each id that no other one has.
func shortIDs(all []login) []string {
	short := make([]string, len(all))
	for i, one := range all {
		n := min(shortID, len(one.ID))
		for j, other := range all {
			for i != j && n < len(one.ID) && strings.HasPrefix(other.ID, one.ID[:n]) {
				n++
			}
		}
		short[i] = one.ID[:n]
	}
	return short
}

// removeDevice ends the one login whose id begins so. When that fits none or several, nothing is ended.
func (c *call) removeDevice(begins string) error {
	var all loginList
	if _, err := c.ask(http.MethodGet, "/api/logins", nil, &all); err != nil {
		return err
	}
	var found []login
	for _, one := range all.Items {
		if strings.HasPrefix(one.ID, strings.ToLower(begins)) {
			found = append(found, one)
		}
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("no login begins with %q: sessionbay remote devices lists them", begins)
	case len(found) > 1:
		return fmt.Errorf("%q fits %d logins, so none was ended: give more of the id", begins, len(found))
	}
	_, err := ask(http.MethodDelete, "/api/logins/"+url.PathEscape(found[0].ID), nil)
	var refused *client.Refusal
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		if *c.json {
			fmt.Fprintln(c.stdout, `{"ended":0}`)
			return nil
		}
		fmt.Fprintf(c.stdout, "%s was logged out already.\n", found[0].shown())
		return nil
	}
	if err != nil {
		return err
	}
	if *c.json {
		fmt.Fprintln(c.stdout, `{"ended":1}`)
		return nil
	}
	fmt.Fprintf(c.stdout, "%s was logged out. Its alerts ended with it.\n", found[0].shown())
	return nil
}
