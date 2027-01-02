package main

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// remoteFake answers the routes of the remote access, and restarts as the daemon does: after a change
// that it answers with "restarting", it says another start time.
type remoteFake struct {
	status    string   // of GET, with %START% for the start time
	refusals  []string // of PUT, in turn: "STATUS body"; then it saves
	change    string   // what a change that is taken answers, "" restarts
	stays     bool     // it never comes back after a restart
	code      string   // of POST /api/login/code
	asked     []string // every request but GET /api/remote
	restarted bool
	tail      []string // of GET /api/remote/tailscale or cloudflare, in turn: a body or "STATUS body"; the last stays
	then      string   // the status once the address was removed
	deletions []string // refusals of DELETE, in turn
	clears    int      // so many answers after a removal say that it still takes things away
	removed   bool
}

const (
	before = "2030-01-01T00:00:00Z"
	after  = "2030-01-01T00:01:00Z"
)

func (d *remoteFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodGet {
		d.asked = append(d.asked, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(body)))
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /api/remote/look":
		w.WriteHeader(http.StatusNoContent)
	case "GET /api/remote/tailscale", "GET /api/remote/cloudflare":
		answer := d.tail[0]
		if len(d.tail) > 1 {
			d.tail = d.tail[1:]
		}
		if status, refusal, ok := strings.Cut(answer, " "); ok && status == "409" {
			w.WriteHeader(http.StatusConflict)
			answer = refusal
		}
		_, _ = io.WriteString(w, answer)
	case "DELETE /api/remote/names":
		w.WriteHeader(http.StatusNoContent)
	case "DELETE /api/remote/leftovers":
		if !d.refused(w, &d.deletions) {
			d.removed = d.then != ""
			w.WriteHeader(http.StatusNoContent)
		}
	case "GET /api/remote":
		start := before
		if d.restarted {
			if d.stays {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			start = after
		}
		status := d.status
		if d.removed && d.then != "" {
			status = d.then
		}
		if d.removed && d.clears > 0 {
			d.clears--
			status = strings.Replace(nothingSet, `"in_force":true`, `"in_force":true,"changing":true`, 1)
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(status, "%START%", start))
	case "PUT /api/remote", "DELETE /api/remote":
		refusals := &d.refusals
		if r.Method == http.MethodDelete {
			refusals = &d.deletions
		}
		if d.refused(w, refusals) {
			return
		}
		d.removed = r.Method == http.MethodDelete
		if d.change != "" {
			_, _ = io.WriteString(w, d.change)
			return
		}
		d.restarted = true
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"restarting":true,"started_at":"`+before+`"}`)
	case "POST /api/login/code":
		_, _ = io.WriteString(w, d.code)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

// refused answers with the next of the refusals, if there is one.
func (d *remoteFake) refused(w http.ResponseWriter, refusals *[]string) bool {
	if len(*refusals) == 0 {
		return false
	}
	status, refusal, _ := strings.Cut((*refusals)[0], " ")
	*refusals = (*refusals)[1:]
	if status == "400" {
		w.WriteHeader(http.StatusBadRequest)
	} else {
		w.WriteHeader(http.StatusConflict)
	}
	_, _ = io.WriteString(w, refusal)
	return true
}

const (
	nothingSet = `{"way":"","origin":"","in_force":true,"ways":["other"],"origins":[],"connected_servers":0,"restart":{"available":true},"started_at":"%START%"}`
	allSet     = `{"way":"other","origin":"https://h.example.com","in_force":true,"ways":["other"],"origins":["https://h.example.com"],"connected_servers":2,"restart":{"available":true},"started_at":"%START%"}`
	twoSet     = `{"way":"other","origin":"https://h.example.com","in_force":true,"ways":["other"],"origins":["https://own.example.com","https://h.example.com"],"connected_servers":0,"restart":{"available":true},"started_at":"%START%"}`
	aCode      = `{"code":"ABCD-EFGH","expires_at":"2030-01-02T03:04:05Z","links":["https://h.example.com/login#ABCD-EFGH"],"squares":["101","010","111"]}`
)

func refusedFor(reason, sentence string) string {
	return `409 {"error":"` + sentence + `","reason":"` + reason + `"}`
}

// remoteIn runs a fake daemon, with somebody who types this at a terminal of this width. Nil is no
// terminal at the input, and width -1 none at the output.
func remoteIn(t *testing.T, d *remoteFake, typed *string, width int) *remoteFake {
	t.Helper()
	daemonAt(t, d)
	typing(t, typed)
	beforeScreen, beforeWait, beforeSlow, beforeEvery := screen, restartWait, restartSlow, restartEvery
	t.Cleanup(func() {
		screen, restartWait, restartSlow, restartEvery = beforeScreen, beforeWait, beforeSlow, beforeEvery
	})
	screen = func() (int, bool) { return max(width, 0), width >= 0 }
	restartWait, restartEvery = 2*time.Second, time.Millisecond
	if d.stays {
		restartWait = 50 * time.Millisecond
	}
	if d.code == "" {
		d.code = aCode
	}
	return d
}

func say(text string) *string { return &text }

const (
	put       = `PUT /api/remote {"anyway":false,"origin":"https://h.example.com","way":"other"}`
	putAnyway = `PUT /api/remote {"anyway":true,"origin":"https://h.example.com","way":"other"}`
	postCode  = `POST /api/login/code {"origin":"https://h.example.com"}`
)

func TestRemoteSetup(t *testing.T) {
	saveable := refusedFor("sign_in", "a sign-in stands in front")
	for _, c := range []struct {
		name     string
		typed    string
		status   string
		refusals []string
		change   string
		stays    bool
		code     int
		asked    []string
		said     []string
		unsaid   []string
	}{
		{name: "saved, restarted, no code", typed: "https://h.example.com\nn\n", status: nothingSet, code: exitOK, asked: []string{put},
			said:   []string{"Nothing is set up", "run programs", "employer", "from a proxy or a tunnel that I run", "QR code"},
			unsaid: []string{"Which", "servers", "ABCD"}},
		{name: "then a code", typed: "https://h.example.com\ny\n", status: allSet, code: exitOK, asked: []string{put, postCode},
			said: []string{"2 servers", "ABCD-EFGH", "https://h.example.com/login#ABCD-EFGH", "\x1b[38;5;"}},
		{name: "Ctrl-D at the offer", typed: "https://h.example.com\n", status: nothingSet, code: exitOK, asked: []string{put}},
		{name: "no address", typed: "\n", status: nothingSet, code: exitOK, said: []string{"Nothing was changed"}},
		{name: "Ctrl-D", typed: "", status: nothingSet, code: exitOK, said: []string{"Nothing was changed"}},
		{name: "anyway", typed: "https://h.example.com\nyes\nn\n", status: nothingSet, refusals: []string{saveable}, code: exitOK,
			asked: []string{put, putAnyway}, said: []string{"a sign-in stands in front", "anyway"}},
		{name: "not anyway", typed: "https://h.example.com\n\n", status: nothingSet, refusals: []string{saveable}, code: exitFailed,
			asked: []string{put}, said: []string{"Nothing was changed"}},
		{name: "Ctrl-D is no", typed: "https://h.example.com\n", status: nothingSet,
			refusals: []string{refusedFor("unreachable", "not reached")}, code: exitFailed, asked: []string{put}},
		{name: "neither changed nor put back", typed: "https://h.example.com\n", status: nothingSet,
			refusals: []string{refusedFor("half_done", "in force after the next start")}, code: exitFailed, asked: []string{put},
			said: []string{"in force after the next start"}, unsaid: []string{"Nothing was changed"}},
		{name: "certificate", typed: "https://h.example.com\nn\n", status: nothingSet,
			refusals: []string{refusedFor("untrusted_certificate", "not trusted")}, code: exitFailed, asked: []string{put}, said: []string{"anyway"}},
		{name: "never saveable", typed: "https://h.example.com\ny\n", status: nothingSet,
			refusals: []string{refusedFor("something_else", "something else\\u001b[2J answers")}, code: exitFailed,
			asked: []string{put}, said: []string{"something else[2J answers", "Nothing was changed"}, unsaid: []string{"anyway", "\x1b"}},
		{name: "host changed", typed: "https://h.example.com\ny\n", status: nothingSet,
			refusals: []string{refusedFor("host_changed", "the name changes")}, code: exitFailed, asked: []string{put}, unsaid: []string{"anyway"}},
		{name: "refused after the yes", typed: "https://h.example.com\ny\ny\n", status: nothingSet,
			refusals: []string{saveable, refusedFor("editor_busy", "the editor is busy")}, code: exitFailed,
			asked: []string{put, putAnyway}, said: []string{"the editor is busy"}},
		{name: "a bad address is asked again", typed: "h\n\n", status: nothingSet, refusals: []string{`400 {"error":"begins with https://"}`},
			code: exitOK, asked: []string{`PUT /api/remote {"anyway":false,"origin":"h","way":"other"}`}, said: []string{"begins with https://"}},
		{name: "by hand", typed: "https://h.example.com\ny\n", status: nothingSet,
			change: `{"restarting":false,"started_at":"` + before + `","how":"stop serve and start it again"}`, code: exitOK,
			asked: []string{put}, said: []string{"stop serve and start it again"}, unsaid: []string{"QR code"}},
		{name: "it does not come back", typed: "https://h.example.com\ny\n", status: nothingSet, stays: true, code: exitTimeout,
			asked: []string{put}, said: []string{"sessionbay doctor"}, unsaid: []string{"QR code"}},
		{name: "a broken record", typed: "https://h.example.com\n",
			status: `{"problem":"the record is no record","ways":["other"],"restart":{"available":true}}`, code: exitFailed,
			said: []string{"the record is no record", "sessionbay remote off"}},
		{name: "two ways", typed: "\n", status: strings.Replace(nothingSet, `["other"]`, `["other","later"]`, 1), code: exitOK,
			said: []string{"from a proxy or a tunnel"}},
	} {
		d := remoteIn(t, &remoteFake{status: c.status, refusals: c.refusals, change: c.change, stays: c.stays}, say(c.typed), 80)
		code, out := command("remote")
		if code != c.code || !slices.Equal(d.asked, c.asked) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %q", c.name, said, out)
			}
		}
		for _, unsaid := range c.unsaid {
			if strings.Contains(out, unsaid) {
				t.Errorf("%s: %q in %q", c.name, unsaid, out)
			}
		}
	}
}

func TestRemoteWithoutATerminalOnlyTells(t *testing.T) {
	for _, c := range []struct {
		typed *string
		width int
	}{{nil, 80}, {say("https://h.example.com\ny\n"), -1}, {nil, -1}} {
		d := remoteIn(t, &remoteFake{status: nothingSet}, c.typed, c.width)
		code, out := command("remote")
		if code != exitOK || len(d.asked) > 0 || !strings.Contains(out, "Nothing is set up") || !strings.Contains(out, "in a terminal") {
			t.Errorf("%d %q\n%s", code, d.asked, out)
		}
	}
}

func TestRemoteStatus(t *testing.T) {
	for _, c := range []struct {
		status string
		said   []string
	}{
		{nothingSet, []string{"Nothing is set up", "sessionbay remote"}},
		{allSet, []string{"an address of your own", "https://h.example.com", "in force", "sessionbay remote qr"}},
		{twoSet, []string{"Other https addresses", "https://own.example.com"}},
		{strings.Replace(allSet, `"in_force":true`, `"in_force":false`, 1), []string{"not in force", "restart"}},
		{`{"way":"other","origin":"https://h.example.com","in_force":false,"restart":{"how":"start serve again"}}`, []string{"not in force", "start serve again"}},
		{`{"way":"","in_force":false,"origins":["https://h.example.com"],"restart":{"available":true}}`, []string{"restart", "sessionbay remote off"}},
		{`{"problem":"made by a newer \u001b]0;x\u0007version","restart":{"available":true}}`, []string{"made by a newer ]0;xversion", "sessionbay remote off"}},
		{`{"problem":"made by a newer version","newer":true}`, []string{"made by a newer version", "sessionbay update"}},
		{strings.Replace(allSet, `"in_force":true`, `"in_force":true,"unproven":true`, 1), []string{"Check:", "saved all the same"}},
		{`{"way":"other","origin":"https://\u001b[2J","in_force":true,"restart":{"available":true}}`, []string{"https://[2J"}},
	} {
		remoteIn(t, &remoteFake{status: c.status}, nil, -1)
		code, out := command("remote", "status")
		if code != exitOK || strings.ContainsAny(out, "\x1b\x07") {
			t.Errorf("%d %q", code, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("no %q in %s", said, out)
			}
		}
	}
}

func TestRemoteAsJSON(t *testing.T) {
	want := strings.ReplaceAll(allSet, "%START%", before)
	for _, args := range [][]string{{"remote", "status", "--json"}, {"remote", "--json"}} {
		d := remoteIn(t, &remoteFake{status: allSet}, say("x\n"), 80)
		if code, out := command(args...); code != exitOK || out != want || len(d.asked) > 0 {
			t.Errorf("%v: %d %q", args, code, out)
		}
	}
	remoteIn(t, &remoteFake{status: allSet}, say("x\n"), 80)
	if code, out := command("remote", "qr", "--json"); code != exitOK || out != aCode {
		t.Errorf("%d %q", code, out)
	}
	d := remoteIn(t, &remoteFake{status: allSet}, nil, -1)
	code, out := command("remote", "off", "--yes", "--json")
	if code != exitOK || out != `{"restarting":true,"started_at":"`+before+`"}` || !slices.Equal(d.asked, []string{"DELETE /api/remote"}) {
		t.Errorf("%d %q %q", code, out, d.asked)
	}
}

func TestRemoteOff(t *testing.T) {
	const gone = "DELETE /api/remote"
	for _, c := range []struct {
		name   string
		typed  *string
		args   []string
		status string
		change string
		code   int
		asked  []string
		said   []string
	}{
		{name: "yes", typed: say("y\n"), status: allSet, code: exitOK, asked: []string{gone},
			said: []string{"https://h.example.com", "lose their connection", "removed"}},
		{name: "no", typed: say("n\n"), status: allSet, code: exitFailed, said: []string{"nothing was changed"}},
		{name: "Ctrl-D", typed: say(""), status: allSet, code: exitFailed},
		{name: "no terminal", status: allSet, code: exitFailed, said: []string{"--yes"}},
		{name: "--yes", args: []string{"--yes"}, status: allSet, code: exitOK, asked: []string{gone}},
		{name: "--json asks nothing", typed: say("y\n"), args: []string{"--json"}, status: allSet, code: exitFailed},
		{name: "nothing to remove", args: []string{"--yes"}, status: nothingSet, code: exitOK, said: []string{"Nothing is set up"}},
		{name: "a broken record", args: []string{"--yes"}, status: `{"problem":"is no record","in_force":true}`,
			change: `{"restarting":false,"how":"start serve again"}`, code: exitOK, asked: []string{gone}, said: []string{"is no record", "start serve again"}},
		{name: "a newer record", args: []string{"--yes"}, status: `{"problem":"made by a newer version","newer":true}`, code: exitFailed,
			said: []string{"made by a newer version", "sessionbay update"}},
		{name: "extra", args: []string{"now"}, status: allSet, code: exitUsage},
	} {
		d := remoteIn(t, &remoteFake{status: c.status, change: c.change}, c.typed, 80)
		code, out := command(append([]string{"remote", "off"}, c.args...)...)
		if code != c.code || !slices.Equal(d.asked, c.asked) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %s", c.name, said, out)
			}
		}
	}
}

func TestRemoteHelp(t *testing.T) {
	code, out := command("remote", "--help")
	if code != exitOK || !strings.Contains(out, "sessionbay remote qr [ADDRESS]") {
		t.Errorf("%d %s", code, out)
	}
}

// A daemon that stops can take a while with what it still does, so the command waits longer than that.
func TestRemoteWaitsForASlowRestart(t *testing.T) {
	if restartWait <= 70*time.Second {
		t.Errorf("%s is less than a daemon may take to stop", restartWait)
	}
	remoteIn(t, &remoteFake{status: allSet, stays: true}, nil, -1)
	restartWait, restartSlow = 100*time.Millisecond, 10*time.Millisecond
	if code, out := command("remote", "off", "--yes"); code != exitTimeout || strings.Count(out, "longer than usual") != 1 {
		t.Errorf("%d %s", code, out)
	}
}

func TestRemoteSaysWhichAddressIsReplaced(t *testing.T) {
	const said = "This replaces https://h.example.com. Devices that use it lose their connection, unless allowed_origins lists it too."
	for status, has := range map[string]bool{allSet: true, nothingSet: false} {
		remoteIn(t, &remoteFake{status: status}, say("\n"), 80)
		_, out := command("remote")
		if at := strings.Index(out, said); at >= 0 != has || has && at > strings.Index(out, "Address, such as") {
			t.Errorf("%v: %s", has, out)
		}
	}
}
