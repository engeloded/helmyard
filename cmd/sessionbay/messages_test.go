package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMessageCommands(t *testing.T) {
	d := daemonIn(t)
	poll := messagePoll
	messagePoll = time.Millisecond
	t.Cleanup(func() { messagePoll = poll })
	file := filepath.Join(t.TempDir(), "message")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SESSIONBAY_SESSION_ID", "me")
	post := func(life string, quiet string) string {
		return `POST /api/messages {"expires_in":` + life + `,"from":"me","id":"m1","quiet":` + quiet + `,"text":"hello","to":"b"}`
	}
	const get = "GET /api/messages/m1"
	for _, c := range []struct {
		args   []string
		states []string // what the daemon says, one after the other
		code   int
		asked  []string
		shown  string
	}{
		{[]string{"send", "b", file, "--id", "m1"}, []string{"waiting"}, exitOK, []string{post("0", "false")}, "m1\n"},
		{[]string{"send", "b", file, "--async", "--expires", "90m", "--id", "m1"}, []string{"waiting"}, exitOK, []string{post("5400", "false")}, "m1\n"},
		{[]string{"send", "--wait", "30m", "b", file, "--id", "m1"}, []string{"waiting", "typing", "delivered"}, exitOK, []string{post("1800", "true"), get, get}, "m1: it is delivered\n"},
		{[]string{"send", "--wait", "1ms", "b", file, "--id", "m1", "--json"}, []string{"waiting", "expired"}, exitFailed, []string{post("1", "true"), get}, `"state":"expired"`},
		{[]string{"message", "status", "m1"}, []string{"waiting"}, exitOK, []string{get}, "m1: it is waiting\n"},
		{[]string{"message", "wait", "m1"}, []string{"typing", "unclear"}, exitFailed, []string{get, get}, "m1: it is unclear\n"},
		{[]string{"message", "wait", "m1", "--timeout", "1ns"}, []string{"waiting"}, exitFailed, []string{get}, "m1: it is waiting\n"},
		{[]string{"message", "cancel", "m1"}, []string{"cancelled"}, exitOK, []string{"DELETE /api/messages/m1?by=me"}, "m1: it is cancelled\n"},
		{[]string{"message", "list", "--session", "b"}, []string{"waiting"}, exitOK, []string{"GET /api/messages?session=b"}, "it is waiting"},
	} {
		d.asked, d.messages = nil, c.states
		code, out := command(c.args...)
		if code != c.code || strings.Join(d.asked, "\n") != strings.Join(c.asked, "\n") || !strings.Contains(out, c.shown) {
			t.Errorf("%v: %d asked %q, shown %q", c.args, code, d.asked, out)
		}
	}
	var out, problem strings.Builder
	d.messages = []string{"waiting", "cancelled"}
	if code := run([]string{"send", "b", file, "--wait", "3m", "--id", "m1"}, &out, &problem); code != exitFailed || out.String() != "m1: it is cancelled\n" ||
		problem.String() != "sessionbay: the message was not delivered: it is cancelled\n" {
		t.Errorf("a cancelled message: %d %q %q", code, out.String(), problem.String())
	}
	d.asked = nil
	for _, args := range [][]string{{"send"}, {"send", "b"}, {"send", "b", file, "c"}, {"send", "b", file, "--wait", "1m", "--async"}, {"send", "b", file, "--wait", "-1m"},
		{"message"}, {"message", "status"}, {"message", "read", "m1"}, {"message", "list", "x"}} {
		if code, _ := command(args...); code != exitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
	if len(d.asked) > 0 {
		t.Errorf("asked %q", d.asked)
	}
}

// answerMessage says the next state, and the last one again and again.
func (d *fakeDaemon) answerMessage(w http.ResponseWriter, r *http.Request) {
	state := d.messages[0]
	if len(d.messages) > 1 {
		d.messages = d.messages[1:]
	}
	one := `{"id":"m1","to":"b","from":"me","state":"` + state + `","says":"it is ` + state + `"}`
	if r.URL.Path == "/api/messages" && r.Method == "GET" {
		_, _ = io.WriteString(w, `{"items":[`+one+`]}`)
		return
	}
	_, _ = io.WriteString(w, `{"message":`+one+`}`)
}
