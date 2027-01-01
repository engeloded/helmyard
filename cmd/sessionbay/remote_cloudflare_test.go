package main

import (
	"slices"
	"strings"
	"testing"
)

// The daemon is a fake: nothing here runs a cloudflared.
const (
	cloudWays  = `{"way":"","origin":"","in_force":true,"ways":["cloudflare","other"],"origins":[],"restart":{"available":true},"started_at":"%START%"}`
	cloudSet   = `{"way":"cloudflare","origin":"https://sessionbay.example.com","in_force":true,"ways":["cloudflare","other"],"origins":["https://sessionbay.example.com"],"restart":{"available":true},"started_at":"%START%"}`
	tunnelLeft = `"leftovers":[{"way":"cloudflare","origin":"https://sessionbay.example.com","command":"cloudflared tunnel delete -f 1111"}]`
	cloudKept  = `{"way":"","origin":"","in_force":true,` + tunnelLeft + `,"ways":["cloudflare","other"],"origins":[],"restart":{"available":true},"started_at":"%START%"}`

	cloudReady  = `{"state":"ready"}`
	noProgram   = `{"state":"missing","do":"Install cloudflared","link":"https://developers.cloudflare.com/x"}`
	notSignedIn = `{"state":"signed_out","do":"Sign cloudflared in","command":"cloudflared tunnel login"}`

	audTag      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	cloudRule   = `{"state":"ready","origin":"https://sessionbay.example.com","rule":{"team":"my-team","audience":"` + audTag + `","email":"me@example.com"}}`
	fourValues  = "https://sessionbay.example.com\nmy-team\n" + audTag + "\nme@example.com\n"
	fourEnters  = "\n\n\n\n"
	putCloudArg = `"audience":"` + audTag + `","email":"me@example.com","origin":"https://sessionbay.example.com","team":"my-team","way":"cloudflare"}`
	putCloud    = `PUT /api/remote {"anyway":false,` + putCloudArg
	putCloudAny = `PUT /api/remote {"anyway":true,` + putCloudArg
	cloudCode   = `POST /api/login/code {"origin":"https://sessionbay.example.com"}`
)

func TestRemoteSetsUpCloudflare(t *testing.T) {
	ready := []string{cloudReady}
	team := refusedFor("team_unknown", "Cloudflare gave no keys for the team")
	for _, c := range []struct {
		name, typed, status string
		tail, refusals      []string
		code                int
		asked, said, unsaid []string
	}{
		{name: "set up, then a code", typed: "1\n" + fourValues + "y\n", tail: ready, asked: []string{putCloud, cloudCode},
			said: []string{"No app on the phone", "can read the traffic", "Create new application", "Self-hosted and private",
				"Hostname, exactly: sessionbay.example.com", "Action Allow", "Include > Emails", "One-time PIN", "Zero Trust > Settings",
				"Additional settings", "sign-in first", "code in letters", "ABCD-EFGH"}},
		{name: "not installed, left", typed: "1\nq\n", tail: []string{noProgram},
			said: []string{"Install cloudflared", "https://developers.cloudflare.com/x", "look again", "Nothing was changed"}},
		{name: "Ctrl-D while not ready", typed: "1\n", tail: []string{noProgram}, said: []string{"Nothing was changed"}},
		{name: "signed out, then ready", typed: "1\n\n" + fourValues + "n\n", tail: []string{notSignedIn, cloudReady}, asked: []string{putCloud},
			said: []string{"cloudflared tunnel login"}},
		{name: "no address", typed: "1\n\n", tail: ready, said: []string{"Nothing was changed"}},
		{name: "no team", typed: "1\nhttps://sessionbay.example.com\n\n", tail: ready, said: []string{"Nothing was changed"}},
		{name: "Ctrl-D keeps nothing by itself", typed: "1\n", tail: []string{cloudRule}, said: []string{"Nothing was changed"}},
		{name: "Ctrl-D at the last value", typed: "1\n\n\n\n", tail: []string{cloudRule}, said: []string{"Nothing was changed"}},
		{name: "a bad address is asked again", typed: "1\nsessionbay\nhttps://sessionbay.example.com:8443\n" + fourValues + "n\n", tail: ready,
			asked: []string{putCloud}, said: []string{"begins with https://", "without a port"}},
		{name: "what there is, on Enter", typed: "1\n" + fourEnters + "n\n", tail: []string{cloudRule}, asked: []string{putCloud},
			said: []string{"[https://sessionbay.example.com]", "[my-team]", "[me@example.com]"}},
		{name: "a wrong value, then again with what was typed", typed: "1\n" + fourValues + "\n" + fourEnters + "n\n", tail: ready,
			refusals: []string{`400 {"error":"the team is a name"}`}, asked: []string{putCloud, putCloud},
			said: []string{"the team is a name", "try again", "[my-team]"}},
		{name: "a wrong value, and left", typed: "1\n" + fourValues + "q\n", tail: ready,
			refusals: []string{`400 {"error":"the team is a name"}`}, code: exitFailed, asked: []string{putCloud}},
		{name: "an unknown team", typed: "1\n" + fourValues + "q\n", tail: ready, refusals: []string{team}, code: exitFailed,
			asked: []string{putCloud}, said: []string{"gave no keys", "Zero Trust > Settings", "try again"}},
		{name: "no Access rule", typed: "1\n" + fourValues + "y\nq\n", tail: ready,
			refusals: []string{refusedFor("no_access_rule", "Access does not guard this address")}, code: exitFailed, asked: []string{putCloud},
			said: []string{"does not guard", "Access controls > Applications"}, unsaid: []string{"Save it anyway?"}},
		{name: "the name is taken", typed: "1\n" + fourValues + "q\n", tail: ready,
			refusals: []string{refusedFor("name_taken", "the DNS has a record\\u001b[2J")}, code: exitFailed, asked: []string{putCloud},
			said: []string{"the DNS has a record[2J", "take another name"}, unsaid: []string{"\x1b[2J"}},
		{name: "another domain", typed: "1\n" + fourValues + "q\n", tail: ready,
			refusals: []string{refusedFor("other_domain", "not in the domain")}, code: exitFailed, asked: []string{putCloud}},
		{name: "a tunnel for another name", typed: "1\n" + fourValues + "q\n", tail: ready,
			refusals: []string{refusedFor("tunnel_exists", "there is a tunnel already")}, code: exitFailed, asked: []string{putCloud},
			said: []string{"sessionbay remote off"}},
		{name: "not proven, saved all the same", typed: "1\n" + fourValues + "y\nn\n", tail: ready,
			refusals: []string{refusedFor("unreachable", "not reached")}, asked: []string{putCloud, putCloudAny}, said: []string{"Save it anyway?"}},
		{name: "not anyway, then again", typed: "1\n" + fourValues + "n\n\n" + fourEnters + "n\n", tail: ready,
			refusals: []string{refusedFor("untrusted_certificate", "no certificate yet")}, asked: []string{putCloud, putCloud}},
		{name: "not anyway, and left", typed: "1\n" + fourValues + "n\nq\n", tail: ready,
			refusals: []string{refusedFor("unreachable", "not reached")}, code: exitFailed, asked: []string{putCloud}},
		{name: "half done is not tried again", typed: "1\n" + fourValues + "\n", tail: ready,
			refusals: []string{refusedFor("half_done", "in force after the next start")}, code: exitFailed, asked: []string{putCloud},
			unsaid: []string{"try again", "Nothing was changed"}},
		{name: "the tunnel is kept after a failure", status: cloudKept, typed: "1\n" + fourValues + "q\n", tail: ready,
			refusals: []string{refusedFor("cloudflare_not_ready", "cloudflared did not do it")}, code: exitFailed, asked: []string{putCloud},
			said:   []string{"cloudflared tunnel delete -f 1111", "goes on with that tunnel", "sessionbay remote off"},
			unsaid: []string{"Nothing was changed", "Tailscale"}},
		{name: "a tunnel file that cannot be read, forgotten", typed: "1\n" + fourValues + "y\nn\n", tail: ready,
			refusals: []string{refusedFor("leftover", "the file (tunnel/tunnel.json) cannot be read")},
			asked:    []string{putCloud, "DELETE /api/remote/leftovers?forget=true", putCloud},
			said:     []string{"cloudflared tunnel list", "Forget"}, unsaid: []string{"tailscale"}},
	} {
		status := c.status
		if status == "" {
			status = cloudWays
		}
		d := remoteIn(t, &remoteFake{status: status, tail: c.tail, refusals: c.refusals}, say(c.typed), 80)
		code, out := command("remote")
		if code != c.code || !slices.Equal(d.asked, c.asked) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %s", c.name, said, out)
			}
		}
		for _, unsaid := range c.unsaid {
			if strings.Contains(out, unsaid) {
				t.Errorf("%s: %q in %s", c.name, unsaid, out)
			}
		}
	}
}

func TestRemoteStatusOfCloudflare(t *testing.T) {
	warned := strings.Replace(cloudSet, `"in_force":true`, `"in_force":true,"warning":"Access does not guard this address"`, 1)
	for status, said := range map[string][]string{
		cloudSet:  {"Way:      Cloudflare", "https://sessionbay.example.com"},
		warned:    {"Warning:  Access does not guard"},
		cloudKept: {"Left:     the tunnel for https://sessionbay.example.com", "cloudflared tunnel delete -f 1111", "sessionbay remote goes on"},
	} {
		remoteIn(t, &remoteFake{status: status}, nil, -1)
		code, out := command("remote", "status")
		for _, one := range said {
			if code != exitOK || !strings.Contains(out, one) || strings.Contains(out, "@example.com") {
				t.Errorf("%d: no %q in %s", code, one, out)
			}
		}
	}
}

func TestRemoteOffOfCloudflare(t *testing.T) {
	const gone, clear, forget = "DELETE /api/remote", "DELETE /api/remote/leftovers", "DELETE /api/remote/leftovers?forget=true"
	stillThere := strings.Replace(nothingSet, `"in_force":true`, `"in_force":true,`+tunnelLeft, 1)
	const deleted = "DELETE /api/remote/names"
	named := `"in_force":true,"names":["sessionbay.example.com"]`
	justNames := strings.Replace(nothingSet, `"in_force":true`, named, 1)
	leftToo := strings.Replace(stillThere, `"in_force":true`, named, 1)
	stays := []string{"DNS record of sessionbay.example.com", "Access application", "cert.pem"}
	for _, c := range []struct {
		name, typed         string
		args                []string
		status, then        string
		clears              int
		refusals            []string
		code                int
		asked, said, unsaid []string
	}{
		{name: "undone", typed: "y\n\n", status: cloudSet, then: justNames, asked: []string{gone},
			said:   append([]string{"deletes it at Cloudflare", "The tunnel was deleted"}, stays...),
			unsaid: []string{"Tailscale", "proxy", "allowed_origins"}},
		{name: "undone, and deleted there", typed: "y\ny\n", status: cloudSet, then: justNames, asked: []string{gone, deleted}, said: stays},
		{name: "nothing was led there", typed: "y\n", status: cloudSet, then: nothingSet, asked: []string{gone}, unsaid: []string{"DNS record of sessionbay"}},
		{name: "the tunnel is left", typed: "y\n", status: cloudSet, then: stillThere, asked: []string{gone},
			said: []string{"cloudflared tunnel delete -f 1111"}, unsaid: []string{"The tunnel was deleted", "Tailscale", "DNS record of sessionbay", "cert.pem"}},
		{name: "the tunnel is left, and a name of before", typed: "y\n\n", status: cloudSet, then: leftToo, asked: []string{gone},
			said: []string{"DNS record of sessionbay.example.com"}, unsaid: []string{"cert.pem"}},
		{name: "what is left, tried again", typed: "y\n\n", status: cloudKept, then: justNames, asked: []string{clear},
			said: append([]string{"cloudflared tunnel delete -f 1111", "Taken away"}, stays...)},
		{name: "only names", typed: "y\n", status: justNames, asked: []string{deleted}, said: stays},
		{name: "forgotten when the user did it", typed: "y\ny\n\n", status: cloudKept, then: justNames, asked: []string{clear, forget},
			refusals: []string{refusedFor("cloudflare_not_ready", "cloudflared is not installed")}, said: append([]string{"Forgotten"}, stays...)},
		{name: "not forgotten", typed: "y\n\n", status: cloudKept, code: exitFailed, asked: []string{clear},
			refusals: []string{refusedFor("cloudflare_not_ready", "cloudflared is not installed")}, unsaid: []string{"DNS record"}},
		{name: "a tunnel file that cannot be read", typed: "y\ny\n", status: cloudSet, then: nothingSet,
			refusals: []string{refusedFor("leftover", "the file (tunnel/tunnel.json) cannot be read")}, asked: []string{gone, forget, gone},
			said: []string{"cloudflared tunnel list", "cloudflared tunnel delete"}, unsaid: []string{"tailscale"}},
	} {
		var typed *string
		if c.typed != "" {
			typed = say(c.typed)
		}
		d := remoteIn(t, &remoteFake{status: c.status, then: c.then, clears: c.clears, deletions: c.refusals}, typed, 80)
		code, out := command(append([]string{"remote", "off"}, c.args...)...)
		if code != c.code || !slices.Equal(d.asked, c.asked) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %s", c.name, said, out)
			}
		}
		for _, unsaid := range c.unsaid {
			if strings.Contains(out, unsaid) {
				t.Errorf("%s: %q in %s", c.name, unsaid, out)
			}
		}
	}
}
