package doctor

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/peer"
)

const (
	remoteArea = "remote access"
	// maxTold bounds what of the daemon's answer is printed.
	maxTold = 500
)

// remote says whether the address for the user's other devices works. Without one there is nothing to say.
func (r *run) remote(ctx context.Context) {
	var got struct {
		Way     string `json:"way"`
		Origin  string `json:"origin"`
		InForce bool   `json:"in_force"`
		Warning string `json:"warning"`
		Problem string `json:"problem"`
		Newer   bool   `json:"newer"`
		Restart struct {
			How string `json:"how"`
		} `json:"restart"`
	}
	err := r.call(ctx, http.MethodGet, "/api/remote", nil, &got)
	var refused *client.Refusal
	origin := peer.Plain(got.Origin, maxTold)
	switch {
	case errors.As(err, &refused) && refused.Status == http.StatusNotFound: // a daemon from before
	case err != nil:
		r.add(Check{Area: remoteArea, Level: Warn, Message: "could not be read: " + peer.Plain(err.Error(), maxTold)})
	case got.Newer:
		r.add(Check{remoteArea, Warn, peer.Plain(got.Problem, maxTold), "helmyard update, or go back to the version that made it"})
	case got.Problem != "":
		r.add(Check{remoteArea, Warn, peer.Plain(got.Problem, maxTold), "helmyard remote off"})
	case got.Way == "" && got.InForce:
	case got.Way == "":
		r.add(Check{remoteArea, Warn, "the address was removed, but stays in force until a restart",
			cmp.Or(peer.Plain(got.Restart.How, maxTold), r.o.Host.restart())})
	case !got.InForce:
		r.add(Check{remoteArea, Warn, origin + " is set up, but not in force until a restart",
			cmp.Or(peer.Plain(got.Restart.How, maxTold), r.o.Host.restart())})
	// The look at Tailscale on this machine has said what is wrong already.
	case slices.ContainsFunc(r.checks, func(c Check) bool { return c.Area == remoteArea && strings.Contains(c.Message+" ", got.Origin+" ") }):
	case got.Warning != "":
		r.add(Check{Area: remoteArea, Level: Warn, Message: peer.Plain(got.Warning, maxTold), Fix: "helmyard remote"})
	default:
		r.add(Check{Area: remoteArea, Level: OK, Message: "at " + origin})
	}
}
