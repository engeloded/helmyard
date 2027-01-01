package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
)

// The way through Cloudflare. The user makes the rule of Access on Cloudflare's page before there is an
// address, so each value for it is shown. The daemon does the rest, and never signs in by itself.

// afterCloudflare is what the user does about a refusal of the daemon, besides what it says itself.
var afterCloudflare = map[string]string{
	"cloudflare_not_ready":  "Put right what it says, then try again.",
	"team_unknown":          "The team name is under Zero Trust > Settings.",
	"tunnel_exists":         "For another name, first run: sessionbay remote off",
	"restart_first":         "sessionbay remote status says how.",
	"name_taken":            "Delete that DNS record at Cloudflare, or take another name.",
	"other_domain":          "Take a name in the domain that you picked at cloudflared tunnel login.",
	"no_access_rule":        "Look at it under Access controls > Applications: its hostname has to be exactly this name.",
	"something_else":        "Look at it under Access controls > Applications, and at the team name.",
	"unreachable":           "A new name can take some minutes.",
	"untrusted_certificate": "A new name can take some minutes.",
	"tunnel_gone":           "If the tunnel is deleted, run: sessionbay remote off",
}

const tryAgain = "Press Enter to try again, or q to leave: "

// cloudflareValues are what the user gave, kept for the next try.
type cloudflareValues struct{ origin, team, audience, email string }

// prefill takes what the tunnel that is there has, where the user has given nothing yet.
func (v *cloudflareValues) prefill(got api.CloudflareStatus) {
	rule := access.Rule{}
	if got.Rule != nil {
		rule = *got.Rule
	}
	for _, one := range []struct {
		to   *string
		from string
	}{{&v.origin, got.Origin}, {&v.team, rule.Team}, {&v.audience, rule.Audience}, {&v.email, rule.Email}} {
		if *one.to == "" {
			*one.to = one.from
		}
	}
}

// setUpCloudflare asks until the address is set up or the user leaves. current is the one that it replaces.
func (c *call) setUpCloudflare(ask *asker, current string) error {
	var values cloudflareValues
	failed, kept := false, false
	for {
		var got api.CloudflareStatus
		if _, err := c.ask(http.MethodGet, "/api/remote/cloudflare", nil, &got); err != nil {
			return err
		}
		if got.State != "ready" {
			c.printStep(got.Do, got.Command, got.Link)
			if !ask.again(lookAgain) {
				return c.leaveCloudflare(failed, kept)
			}
			continue
		}
		values.prefill(got)
		if !c.askCloudflare(ask, &values, current) {
			return c.leaveCloudflare(failed, kept)
		}
		changed, err := c.putCloudflare(ask, values)
		if err == nil {
			return c.afterSaving(ask, values.origin, changed, "Your phone meets Cloudflare's sign-in first. "+
				"If the link loses what stands behind its #, type the code in letters.")
		}
		if kept, err = c.refusedCloudflare(err); err != nil {
			return err
		}
		failed = true
		if !ask.again(tryAgain) {
			return c.leaveCloudflare(failed, kept)
		}
	}
}

// refusedCloudflare says what to do about a change that was not taken, and whether a tunnel is kept for the
// next try. It gives the error back when another try cannot help.
func (c *call) refusedCloudflare(err error) (kept bool, stop error) {
	var refused *client.Refusal
	switch {
	case errors.Is(err, errNothingSaved): // said already
	case !errors.As(err, &refused) || !mayTryAgain(refused):
		return false, err
	default:
		fmt.Fprintln(c.stdout, plain(refused.Message))
		if advice := afterCloudflare[refused.Reason]; advice != "" {
			fmt.Fprintln(c.stdout, advice)
		}
	}
	var now api.RemoteStatus
	if _, failed := c.ask(http.MethodGet, "/api/remote", nil, &now); failed != nil {
		return false, nil
	}
	c.printLeftovers(now.Leftovers)
	if kept = hasTunnel(now.Leftovers); kept {
		fmt.Fprintln(c.stdout, "Trying again goes on with that tunnel, or makes a new one. sessionbay remote off takes it away.")
	}
	return kept, nil
}

func mayTryAgain(refused *client.Refusal) bool {
	if refused.Reason == halfDone || refused.Reason == "own_address" || refused.Reason == "tunnel_gone" {
		return false
	}
	return refused.Status == http.StatusBadRequest || refused.Status == http.StatusConflict || refused.Reason == "no_restart"
}

// leaveCloudflare is leave, for a way where a failed setup can leave a tunnel behind.
func (c *call) leaveCloudflare(failed, kept bool) error {
	if !kept {
		return c.leave(failed)
	}
	fmt.Fprintln(c.stdout, "The address was not set up.")
	return errNothingSaved
}

func hasTunnel(left []api.RemoteLeftover) bool {
	return slices.ContainsFunc(left, func(one api.RemoteLeftover) bool { return one.Way == remote.Cloudflare })
}

// askCloudflare asks for the address first, so that the steps at Cloudflare can name it. It is false when the
// user leaves.
func (c *call) askCloudflare(ask *asker, v *cloudflareValues, current string) bool {
	fmt.Fprintln(c.stdout, "Take a name with one part before your domain: Cloudflare's usual certificate covers no deeper one.")
	host, ok := c.askName(ask, v)
	if !ok {
		return false
	}
	if current != "" && current != v.origin {
		fmt.Fprintf(c.stdout, "This replaces %s. Devices that use it lose their connection, unless allowed_origins lists it too.\n", plain(current))
	}
	c.printAccessSteps(host)
	for _, one := range []struct {
		question string
		to       *string
	}{
		{"Team name", &v.team},
		{"Application Audience (AUD) Tag", &v.audience},
		{"Your e-mail address, as in the policy", &v.email},
	} {
		if *one.to, ok = ask.value(one.question, *one.to); !ok {
			return false
		}
	}
	return true
}

func (c *call) askName(ask *asker, v *cloudflareValues) (host string, ok bool) {
	for {
		typed, ok := ask.value("Address, such as https://sessionbay.example.com", v.origin)
		if !ok {
			return "", false
		}
		origin, err := remote.ParseOrigin(typed)
		if err != nil {
			fmt.Fprintln(c.stdout, plain(err.Error()))
			continue
		}
		if host = strings.TrimPrefix(origin, "https://"); !cloudflared.IsHost(host) {
			fmt.Fprintln(c.stdout, "A tunnel has the name of a host without a port, such as https://sessionbay.example.com")
			continue
		}
		v.origin = origin
		return host, true
	}
}

func (c *call) printAccessSteps(host string) {
	fmt.Fprintf(c.stdout, "\nNow make the Access application, before the address exists. In https://one.dash.cloudflare.com\n"+
		"  1  Access controls > Applications > Create new application > Self-hosted and private >\n"+
		"     Add public hostname\n"+
		"  2  Hostname, exactly: %s\n"+
		"  3  Policy: Action Allow, Include > Emails > only your own e-mail address\n"+
		"  4  A One-time PIN by e-mail needs no other provider to sign in (Integrations > Identity providers)\n"+
		"Then give these. The team name is under Zero Trust > Settings. The AUD tag is under Access controls >\n"+
		"Applications > Edit > Additional settings. None of them is a secret.\n", plain(host))
}

// value asks for one value, with the one from before for Enter. ok is false when the user leaves: with Enter
// where there is none, and with Ctrl-D, which takes nothing by itself.
func (a *asker) value(question, before string) (string, bool) {
	hint := " (Enter to leave)"
	if before != "" {
		hint = " [" + plain(before) + "]"
	}
	fmt.Fprint(a.out, question+hint+": ")
	if !a.lines.Scan() {
		fmt.Fprintln(a.out)
		return "", false
	}
	if typed := strings.TrimSpace(a.lines.Text()); typed != "" {
		return typed, true
	}
	return before, before != ""
}

// putCloudflare has the daemon set the address up, or change who comes through it.
func (c *call) putCloudflare(ask *asker, v cloudflareValues) (remoteChange, error) {
	fmt.Fprintln(c.stdout, "Setting it up. This can take a minute.")
	return c.putRemote(ask, map[string]any{"way": "cloudflare", "origin": v.origin, "team": v.team,
		"audience": v.audience, "email": v.email, "anyway": false})
}

// remindNames tells what Cloudflare still has for former names, which only the user can delete, and lets them say
// that it is done. Without somebody to ask it only tells.
func (c *call) remindNames(ask *asker, got api.RemoteStatus) {
	if len(got.Names) == 0 || *c.json {
		return
	}
	fmt.Fprintln(c.stdout, "Delete these at Cloudflare yourself, since SessionBay cannot:")
	for _, name := range got.Names {
		fmt.Fprintf(c.stdout, "  the DNS record of %s, in the DNS of your domain, and its Access application if there is one,\n"+
			"  under Zero Trust > Access controls > Applications\n", plain(name))
	}
	if got.Way != remote.Cloudflare && !hasTunnel(got.Leftovers) {
		fmt.Fprintln(c.stdout, "~/.cloudflared/cert.pem stays on this computer. Whoever has it can change tunnels and DNS names of your\n"+
			"domain: delete it if nothing else uses it.")
	}
	if ask == nil {
		fmt.Fprintln(c.stdout, "Once that is done, run sessionbay remote in a terminal and say so.")
		return
	}
	if !ask.yes("Is that done, so that SessionBay need not remind you?") {
		return
	}
	if err := forgetNames(); err != nil {
		fmt.Fprintln(c.stdout, plain(err.Error()))
	}
}

// forgetNames is answered with nothing.
func forgetNames() error {
	_, err := ask(http.MethodDelete, "/api/remote/names", nil)
	return err
}

// sayTunnelsGone is for the tunnels that there were before a removal and are not left now.
func (c *call) sayTunnelsGone(before, left []api.RemoteLeftover) {
	for _, one := range before {
		if one.Way == remote.Cloudflare && !slices.ContainsFunc(left, func(l api.RemoteLeftover) bool { return l.Way == one.Way && l.Origin == one.Origin }) {
			fmt.Fprintln(c.stdout, "The tunnel was deleted at Cloudflare.")
		}
	}
}
