package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/remote"
)

// remoteQR makes a code for one more device, at one of the https addresses in force.
func remoteQR(c *call, args []string) error {
	if len(args) > 1 {
		return errUsage
	}
	var got api.RemoteStatus
	if _, err := c.ask(http.MethodGet, "/api/remote", nil, &got); err != nil {
		return err
	}
	if len(got.Origins) == 0 {
		if got.Way != "" && !got.InForce {
			return errors.New("the address is not in force yet: SessionBay needs a restart (sessionbay remote status)")
		}
		return errors.New("there is no https address yet, which a phone needs: set one up with sessionbay remote")
	}
	listed := plain(strings.Join(got.Origins, ", "))
	if len(args) == 1 {
		origin, ok := findOrigin(got.Origins, args[0])
		if !ok {
			return fmt.Errorf("%q is none of the https addresses in force: %s", plain(args[0]), listed)
		}
		return c.showCode(origin)
	}
	i := 0
	if len(got.Origins) > 1 {
		ask := c.asker()
		if ask == nil {
			return fmt.Errorf("there are several https addresses, so name one: sessionbay remote qr ADDRESS, one of %s", listed)
		}
		var names []string
		for _, one := range got.Origins {
			names = append(names, plain(one))
		}
		var ok bool
		if i, ok = ask.choose("Which address?", names); !ok {
			return nil
		}
	}
	return c.showCode(got.Origins[i])
}

// findOrigin is the one in force that the user means.
func findOrigin(origins []string, typed string) (string, bool) {
	parsed, err := remote.ParseOrigin(typed)
	if err != nil {
		parsed = typed
	}
	i := slices.IndexFunc(origins, func(one string) bool { return strings.EqualFold(one, parsed) || strings.EqualFold(one, typed) })
	if i < 0 {
		return "", false
	}
	return origins[i], true
}

type remoteCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
	Links     []string  `json:"links"`
	Squares   []string  `json:"squares"`
}

// showCode asks for a code and prints it: the picture on a terminal that is wide enough, and always the
// letters, since a sign-in page on the way may lose the code of a link.
func (c *call) showCode(origin string) error {
	var got remoteCode
	if err := c.do(http.MethodPost, "/api/login/code", map[string]string{"origin": origin}, &got); err != nil {
		return err
	}
	drawn := drawCode(c.stdout, got.Squares)
	fmt.Fprintf(c.stdout, "Code: %s\nIt logs in one device, once, until %s.\n", plain(got.Code), got.ExpiresAt.Local().Format("15:04"))
	if drawn {
		fmt.Fprintln(c.stdout, "Point the camera of the phone at the picture, or open this link there:")
	} else {
		fmt.Fprintln(c.stdout, "Open this link on the device:")
	}
	for _, link := range got.Links {
		fmt.Fprintln(c.stdout, " ", plain(link))
	}
	return nil
}

// drawCode draws the QR code where it can be read by a camera, and says why where it cannot.
func drawCode(w io.Writer, squares []string) bool {
	width, seen := screen()
	drawn, needs, ok := picture(squares)
	switch {
	case !seen:
		return false
	case !ok:
		fmt.Fprintln(w, "No QR code: the daemon sent none that can be drawn.")
		return false
	case width > 0 && width < needs:
		fmt.Fprintf(w, "No QR code: this terminal is %d columns wide and the code needs %d. Widen it and run\n"+
			"sessionbay remote qr again, or use the link.\n", width, needs)
		return false
	}
	fmt.Fprint(w, drawn)
	return true
}
