package main

import (
	"slices"
	"strings"
	"testing"
)

// The daemon is a fake: nothing here runs a tailscale.
const (
	bothWays  = `{"way":"","origin":"","in_force":true,"ways":["tailscale","other"],"origins":[],"restart":{"available":true},"started_at":"%START%"}`
	tailSet   = `{"way":"tailscale","origin":"https://my-machine.tail1234.ts.net:7443","in_force":true,"ways":["tailscale","other"],"origins":["https://my-machine.tail1234.ts.net:7443"],"restart":{"available":true},"started_at":"%START%"}`
	leftOver  = `"leftovers":[{"origin":"https://my-machine.tail1234.ts.net:7443","command":"tailscale serve --https=7443 off"}]`
	leftAlone = `{"way":"","origin":"","in_force":true,` + leftOver + `,"ways":["tailscale","other"],"origins":[],"restart":{"available":true},"started_at":"%START%"}`

	signedOut = `{"state":"signed_out","do":"Sign this computer in to Tailscale","command":"sudo tailscale up","ports":[]}`
	noHTTPS   = `{"state":"no_https","do":"Turn on MagicDNS and HTTPS certificates","link":"https://login.tailscale.com/admin/dns","ports":[]}`

	putTail7443 = `PUT /api/remote {"anyway":false,"port":7443,"way":"tailscale"}`
	putTail443  = `PUT /api/remote {"anyway":false,"port":443,"way":"tailscale"}`
	tailCode    = `POST /api/login/code {"origin":"https://my-machine.tail1234.ts.net:7443"}`
)

func ready(at7443, at443 string) string {
	return `{"state":"ready","ports":[{"port":7443,"origin":"https://my-machine.tail1234.ts.net:7443","entry":"` + at7443 +
		`"},{"port":443,"origin":"https://my-machine.tail1234.ts.net","entry":"` + at443 + `"}]}`
}

func TestRemoteSetsUpTailscale(t *testing.T) {
	free := ready("none", "none")
	denied := refusedFor("tailscale_denied", "Allow it once: sudo tailscale set --operator=someone")
	for _, c := range []struct {
		name, typed string
		tail        []string
		refusals    []string
		code        int
		asked       []string
		said        []string
		unsaid      []string
	}{
		{name: "the suggested port, then a code", typed: "1\n1\ny\ny\n", tail: []string{free}, asked: []string{putTail7443, tailCode},
			said: []string{"Private. Needs the Tailscale app on your phone", "7443", "suggested", "login cookie", "[y/N]", "same account", "ABCD-EFGH"}},
		{name: "the other port", typed: "1\n2\ny\nn\n", tail: []string{free}, asked: []string{putTail443}},
		{name: "no at the question", typed: "1\n1\n\n", tail: []string{free}, said: []string{"Nothing was changed"}},
		{name: "no port", typed: "1\n\n", tail: []string{free}, said: []string{"Nothing was changed"}},
		{name: "not ready, then ready", typed: "1\n\ny\nn\n", tail: []string{signedOut, ready("none", "foreign")}, asked: []string{putTail7443},
			said: []string{"Sign this computer in", "sudo tailscale up", "look again", "443 is taken"}},
		{name: "a link", typed: "1\nq\n", tail: []string{noHTTPS}, said: []string{"https://login.tailscale.com/admin/dns", "Nothing was changed"}},
		{name: "Ctrl-D leaves", typed: "1\n", tail: []string{signedOut}, said: []string{"Nothing was changed"}},
		{name: "7443 is taken", typed: "1\ny\nn\n", tail: []string{ready("foreign", "none")}, asked: []string{putTail443},
			said: []string{"7443 is taken", "stays as it is"}},
		{name: "both are taken", typed: "1\nq\n", tail: []string{ready("foreign", "public")},
			said: []string{"7443 is taken", "443 is open to the whole internet", "tailscale serve status"}},
		{name: "an entry that leads here already", typed: "1\n1\ny\nn\n", tail: []string{ready("ours", "none")}, asked: []string{putTail7443},
			said: []string{"leads to this SessionBay already"}},
		{name: "denied, then allowed", typed: "1\n1\ny\n\n1\ny\nn\n", tail: []string{free}, refusals: []string{denied},
			asked: []string{putTail7443, putTail7443}, said: []string{"--operator=someone", "Run that command once"}},
		{name: "denied, and left", typed: "1\n1\ny\nq\n", tail: []string{free}, refusals: []string{denied}, code: exitFailed,
			asked: []string{putTail7443}, said: []string{"Nothing was changed"}},
		{name: "the port was taken meanwhile", typed: "1\n1\ny\n", tail: []string{free}, refusals: []string{refusedFor("port_taken", "something else")},
			code: exitFailed, asked: []string{putTail7443}, said: []string{"take the other port", "tailscale serve status"}},
		{name: "Funnel", typed: "1\n1\ny\n", tail: []string{free}, refusals: []string{refusedFor("funnel", "Funnel opens this port")},
			code: exitFailed, asked: []string{putTail7443}, said: []string{"Funnel opens this port", "tailscale funnel status"}},
		{name: "not ready at the change", typed: "1\n1\ny\n", tail: []string{free},
			refusals: []string{refusedFor("tailscale_not_ready", "Tailscale did not do it")}, code: exitFailed, asked: []string{putTail7443},
			said: []string{"Tailscale did not do it", "tailscale status"}},
		{name: "not proven", typed: "1\n1\ny\ny\nn\n", tail: []string{free}, refusals: []string{refusedFor("unreachable", "not reached")},
			asked: []string{putTail7443, `PUT /api/remote {"anyway":true,"port":7443,"way":"tailscale"}`}, said: []string{"Save it anyway?"}},
		{name: "a list that cannot be read, forgotten", typed: "1\n1\ny\ny\nn\n", tail: []string{free},
			refusals: []string{refusedFor("leftover", "the list cannot be read")},
			asked:    []string{putTail7443, "DELETE /api/remote/leftovers?forget=true", putTail7443}, said: []string{"tailscale serve status", "Forget"}},
		{name: "a list that cannot be read, kept", typed: "1\n1\ny\nn\n", tail: []string{free},
			refusals: []string{refusedFor("leftover", "the list cannot be read")}, code: exitFailed, asked: []string{putTail7443}},
	} {
		d := remoteIn(t, &remoteFake{status: bothWays, tail: c.tail, refusals: c.refusals}, say(c.typed), 80)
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

// The state cannot be read at all, which "look again" tries once more.
func TestRemoteLooksAgainAfterARefusedLook(t *testing.T) {
	d := remoteIn(t, &remoteFake{status: bothWays, tail: []string{refusedFor("tailscale_not_ready", "no answer\\u001b[2J"), signedOut}},
		say("1\n\nq\n"), 80)
	code, out := command("remote")
	if code != exitOK || len(d.asked) > 0 || !strings.Contains(out, "no answer[2J") || !strings.Contains(out, "sudo tailscale up") || strings.Contains(out, "\x1b[2J") {
		t.Errorf("%d %q\n%q", code, d.asked, out)
	}
}

func TestRemoteStatusWarnsAndTellsWhatIsLeft(t *testing.T) {
	warned := strings.Replace(tailSet, `"in_force":true`, `"in_force":true,"warning":"Tailscale Funnel opens port 7443",`+leftOver, 1)
	for status, said := range map[string][]string{
		tailSet:   {"Way:      Tailscale"},
		warned:    {"Warning:  Tailscale Funnel opens port 7443", "Left:", "tailscale serve --https=7443 off"},
		leftAlone: {"Left:", "tailscale serve --https=7443 off", "sessionbay remote off"},
	} {
		remoteIn(t, &remoteFake{status: status}, nil, -1)
		code, out := command("remote", "status")
		for _, one := range said {
			if code != exitOK || !strings.Contains(out, one) {
				t.Errorf("%d: no %q in %s", code, one, out)
			}
		}
	}
}

// Nothing is said to be gone before it is known.
func TestRemoteOffWaitsForTheEnd(t *testing.T) {
	stillThere := strings.Replace(nothingSet, `"in_force":true`, `"in_force":true,`+leftOver, 1)
	remoteIn(t, &remoteFake{status: tailSet, then: stillThere, clears: 3}, nil, 80)
	if code, out := command("remote", "off", "--yes"); code != 0 || strings.Contains(out, "taken away") || !strings.Contains(out, "could not") {
		t.Errorf("%d %s", code, out)
	}
}

func TestRemoteOffOfTailscale(t *testing.T) {
	const look, gone, clear, forget = "POST /api/remote/look", "DELETE /api/remote", "DELETE /api/remote/leftovers", "DELETE /api/remote/leftovers?forget=true"
	stillThere := strings.Replace(nothingSet, `"in_force":true`, `"in_force":true,`+leftOver, 1)
	denied := refusedFor("tailscale_denied", "not allowed")
	for _, c := range []struct {
		name         string
		typed        string
		args         []string
		status, then string
		refusals     []string
		code         int
		asked        []string
		said, unsaid []string
	}{
		{name: "undone", typed: "y\n", status: tailSet, then: nothingSet, asked: []string{look, gone},
			said: []string{"Tailscale", "stays", "taken away"}},
		{name: "something is left", typed: "y\n", status: tailSet, then: stillThere, asked: []string{look, gone},
			said: []string{"could not", "tailscale serve --https=7443 off"}},
		{name: "what is left, tried again", typed: "y\n", status: leftAlone, asked: []string{clear},
			said: []string{"tailscale serve --https=7443 off", "Taken away"}},
		{name: "what is left, not now", typed: "n\n", status: leftAlone, code: exitFailed, said: []string{"nothing was changed"}},
		{name: "--yes never forgets", args: []string{"--yes"}, status: leftAlone, refusals: []string{denied}, code: exitFailed, asked: []string{clear},
			said: []string{"not allowed"}},
		{name: "forgotten when the user did it", typed: "y\ny\n", status: leftAlone, refusals: []string{denied}, asked: []string{clear, forget},
			said: []string{"Forgotten"}},
		{name: "not forgotten", typed: "y\n\n", status: leftAlone, refusals: []string{denied}, code: exitFailed, asked: []string{clear}},
		{name: "a list that cannot be read, without asking", args: []string{"--yes"}, status: tailSet,
			refusals: []string{refusedFor("leftover", "the list cannot be read")}, code: exitFailed, asked: []string{look, gone},
			said: []string{"the list cannot be read", "without --yes"}},
		{name: "a list that cannot be read", typed: "y\ny\n", status: tailSet, then: nothingSet,
			refusals: []string{refusedFor("leftover", "the list cannot be read")}, asked: []string{look, gone, forget, gone}},
		{name: "of another name", typed: "y\n", status: strings.Replace(tailSet, `"in_force":true`, `"in_force":true,"out_of_reach":{"origin":"https://my-machine.tail1234.ts.net:7443","command":"tailscale serve --https=7443 off"}`, 1),
			then: nothingSet, asked: []string{look, gone}, said: []string{"stays: this computer has", "tailscale serve --https=7443 off"}, unsaid: []string{"was taken away", "also takes away"}},
	} {
		var typed *string
		if c.typed != "" {
			typed = say(c.typed)
		}
		d := remoteIn(t, &remoteFake{status: c.status, then: c.then, deletions: c.refusals}, typed, 80)
		code, out := command(append([]string{"remote", "off"}, c.args...)...)
		if code != c.code || !slices.Equal(d.asked, c.asked) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		for _, unsaid := range c.unsaid {
			if strings.Contains(out, unsaid) {
				t.Errorf("%s: %q in %s", c.name, unsaid, out)
			}
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %s", c.name, said, out)
			}
		}
	}
}

func TestWhileAChangeIsUnderWay(t *testing.T) {
	busy := strings.Replace(nothingSet, `"in_force":true`, `"in_force":true,"changing":true`, 1)
	d := remoteIn(t, &remoteFake{status: busy}, nil, 80)
	if code, out := command("remote", "off", "--yes"); code != exitFailed || !strings.Contains(out, "under way") || len(d.asked) != 0 {
		t.Errorf("%d %s", code, out)
	}
	if code, out := command("remote", "status"); code != 0 || !strings.Contains(out, "under way") {
		t.Errorf("%d %s", code, out)
	}
}
