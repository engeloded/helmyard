package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func happened(last int, events ...string) string {
	return fmt.Sprintf(`{"items":[%s],"last":%d}`, strings.Join(events, ","), last)
}

func event(id int, kind string) string {
	return fmt.Sprintf(`{"id":%d,"at":"2030-01-02T03:04:05Z","kind":%q,"reason":"why","session":"abc","name":"mine","group_key":"g","stands":true}`, id, kind)
}

func TestEventsAndWaits(t *testing.T) {
	d := daemonIn(t)
	settle = 0
	t.Cleanup(func() { settle = 2 * time.Second })
	const kinds = "kind=finished%2Cneeds_you%2Ccrashed%2Cstopped"
	for _, c := range []struct {
		args    []string
		answers []string
		asked   []string
		code    int
		shown   string
	}{
		// All pages are read.
		{[]string{"events", "--after", "3", "--group", "g"}, []string{happened(5, event(4, "started"), event(5, "crashed")), happened(9)},
			[]string{"after=3&group=g", "after=5&group=g"}, exitOK, "crashed (why)"},
		{[]string{"events", "--json"}, []string{happened(5, event(4, "started")), happened(5)}, []string{"after=0", "after=5"}, exitOK, `{"id":4,`},
		// How the session stands counts when it stays so.
		{[]string{"wait", "abc"}, []string{happened(7, event(6, "finished")), happened(7, event(6, "finished"))},
			[]string{"after=0&" + kinds + "&session=abc&standing=true", "after=0&" + kinds + "&session=abc&standing=true"}, exitOK, "finished"},
		{[]string{"wait", "abc", "--for", "finished"}, []string{happened(7, event(6, "finished")), happened(7), happened(9, event(9, "finished"))},
			[]string{"after=0&kind=finished&session=abc&standing=true", "after=0&kind=finished&session=abc&standing=true", "after=7&kind=finished&session=abc&wait=50"}, exitOK, "9\t"},
		// With an id only what is new counts, and of a group always.
		{[]string{"wait", "abc", "--after", "0", "--for", "stopped"}, []string{happened(8, event(8, "stopped"))}, []string{"after=0&kind=stopped&session=abc&wait=50"}, exitOK, "stopped"},
		{[]string{"wait", "--group", "g", "--for", "crashed"}, []string{happened(7), happened(8, event(8, "crashed"))},
			[]string{"after=9223372036854775807&group=g&kind=crashed", "after=7&group=g&kind=crashed&wait=50"}, exitOK, "8\t"},
		{[]string{"wait", "abc", "--after", "1", "--timeout", "0s"}, []string{happened(7)}, []string{"after=1&" + kinds + "&session=abc"}, exitTimeout, "in time"},
	} {
		d.asked, d.events = nil, c.answers
		code, out := command(c.args...)
		var asked []string
		for _, one := range c.asked {
			asked = append(asked, "GET /api/events?"+one)
		}
		// The time that is left was just below the full one.
		for i := range d.asked {
			d.asked[i] = strings.Replace(d.asked[i], "wait=49", "wait=50", 1)
		}
		if code != c.code || !slices.Equal(d.asked, asked) || !strings.Contains(out, c.shown) {
			t.Errorf("%v: %d asked %q, shown %q", c.args, code, d.asked, out)
		}
	}
}

// An upgrade restarts the daemon: a wait that has begun goes on with the next one.
func TestAWaitOutlastsARestart(t *testing.T) {
	d := daemonIn(t)
	retryPause = time.Millisecond
	pause, away := retryPause, daemonAway
	t.Cleanup(func() { retryPause, daemonAway = pause, away })
	r := eventReader{query: eventFilter("", "", ""), after: 4}
	d.events = []string{happened(5)}
	if _, err := r.read(time.Second); err != nil || r.after != 5 {
		t.Fatal(r.after, err)
	}
	t.Setenv("SESSIONBAY_DATA_DIR", t.TempDir())
	if page, err := r.read(time.Second); err != nil || len(page.Items) != 0 || r.after != 5 {
		t.Fatal(page, err)
	}
	daemonAway = -time.Hour
	if _, err := r.read(time.Second); err == nil {
		t.Fatal("it waits for ever")
	}
}
