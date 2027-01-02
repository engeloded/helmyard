package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
)

// loginsDaemon answers the two routes of the logins, and notes what was asked.
type loginsDaemon struct {
	list    string
	gone    bool // every login is gone by the time it is ended
	removed []string
}

func (d *loginsDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch id, one := strings.CutPrefix(r.URL.Path, "/api/logins/"); {
	case r.Method == http.MethodGet && r.URL.Path == "/api/logins":
		_, _ = io.WriteString(w, d.list)
	case r.Method == http.MethodDelete && one:
		d.removed = append(d.removed, id)
		if d.gone {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"no such login"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

const (
	phoneID  = "aaaaaaaa-1111-4000-8000-000000000001"
	laptopID = "aaaaaaaa-2222-4000-8000-000000000002"
	oldID    = "bbbbbbbb-3333-4000-8000-000000000003"
	logins   = `{"items":[` +
		`{"id":"` + phoneID + `","name":"Safari on iPhone","created_at":"2026-03-04T12:00:00Z","last_used_at":"2026-03-09T12:34:56Z","active":true,"current":false},` +
		`{"id":"` + laptopID + `","name":"\u001b]0;owned\u0007Fire\u001b[2Jfox\u202e\nx","created_at":"2026-02-03T12:00:00Z","last_used_at":"2026-02-07T12:34:56Z","active":false,"current":false},` +
		`{"id":"` + oldID + `","name":"","created_at":"2026-01-02T12:00:00Z","last_used_at":"2026-01-05T12:34:56Z","active":false,"current":false}]}`
)

func loginsIn(t *testing.T, list string) *loginsDaemon {
	t.Helper()
	d := &loginsDaemon{list: list}
	daemonAt(t, d)
	return d
}

// daemonAt has the commands talk to this in place of a daemon, with a data folder of its own.
func daemonAt(t *testing.T, d http.Handler) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("SESSIONBAY_DATA_DIR", dir)
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	info, err := appdir.OwnInfo(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	if err := appdir.WriteInfo(dir, info); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteDevicesLists(t *testing.T) {
	loginsIn(t, logins)
	for _, args := range [][]string{{"remote", "devices"}, {"remote", "devices", "list"}} {
		code, out := command(args...)
		if code != exitOK {
			t.Fatalf("%v: %d %s", args, code, out)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) != 4 {
			t.Fatalf("%v:\n%s", args, out)
		}
		for i, want := range [][]string{
			{"ID", "NAME", "FIRST LOGIN", "LAST USED"},
			{"aaaaaaaa-1 ", "Safari on iPhone", "2026-03-04", "now"},
			{"aaaaaaaa-2 ", "]0;ownedFire[2Jfoxx", "2026-02-03", "2026-02-07"},
			{"bbbbbbbb ", "Unknown browser", "2026-01-02", "2026-01-05"},
		} {
			for _, part := range want {
				if !strings.Contains(lines[i], part) {
					t.Errorf("no %q in %q", part, lines[i])
				}
			}
		}
		if strings.ContainsAny(out, "\x1b\x07\u202e") || strings.Contains(out, "12:") {
			t.Errorf("control characters or a time of day in %q", out)
		}
	}
}

func TestRemoteDevicesWithoutALogin(t *testing.T) {
	loginsIn(t, `{"items":[]}`)
	code, out := command("remote", "devices")
	if code != exitOK || !strings.Contains(out, "sessionbay login") || strings.Contains(out, "FIRST LOGIN") {
		t.Errorf("%d %s", code, out)
	}
}

func TestRemoteDevicesAsJSON(t *testing.T) {
	loginsIn(t, logins)
	if code, out := command("remote", "devices", "--json"); code != exitOK || out != logins {
		t.Errorf("%d %q", code, out)
	}
}

func TestRemoteDevicesRemove(t *testing.T) {
	for _, c := range []struct {
		id    string
		gone  bool
		code  int
		ended []string
		said  []string
	}{
		{id: "aaaaaaaa-1", code: exitOK, ended: []string{phoneID}, said: []string{"Safari on iPhone", "alerts"}},
		{id: "BBBB", code: exitOK, ended: []string{oldID}, said: []string{"Unknown browser", "alerts"}},
		{id: laptopID, code: exitOK, ended: []string{laptopID}, said: []string{"]0;ownedFire[2Jfoxx"}},
		{id: "aaaaaaaa", code: exitFailed, said: []string{"fits 2 logins"}},
		{id: "cc", code: exitFailed, said: []string{`no login begins with "cc"`}},
		{id: laptopID + "0", code: exitFailed, said: []string{"no login begins with"}},
		{id: "", code: exitUsage, said: []string{"usage"}},
		{id: "bb", gone: true, code: exitOK, ended: []string{oldID}, said: []string{"already"}},
	} {
		d := loginsIn(t, logins)
		d.gone = c.gone
		code, out := command("remote", "devices", "remove", c.id)
		if code != c.code || !slices.Equal(d.removed, c.ended) {
			t.Errorf("%q: %d, ended %v\n%s", c.id, code, d.removed, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%q: no %q in %s", c.id, said, out)
			}
		}
		if strings.ContainsAny(out, "\x1b\x07\u202e") || c.gone && strings.Contains(out, "alerts") {
			t.Errorf("%q: %q", c.id, out)
		}
	}
}

func TestRemoteUsage(t *testing.T) {
	d := loginsIn(t, logins)
	for _, args := range [][]string{
		{"remote", "nothing"}, {"remote", "--yes"}, {"remote", "status", "x"}, {"remote", "devices", "--yes"}, {"remote", "devices", "nothing"},
		{"remote", "devices", "remove"}, {"remote", "devices", "remove", "aa", "bb"}, {"remote", "devices", "list", "x"},
		{"remote", "devices", "--", "x"}, {"remote", "devices", "--all"},
	} {
		if code, out := command(args...); code != exitUsage || !strings.Contains(out, "sessionbay remote devices [remove ID]") {
			t.Errorf("%v: %d %s", args, code, out)
		}
	}
	if len(d.removed) > 0 {
		t.Errorf("ended %v", d.removed)
	}
}

func TestRemoteDevicesWithoutADaemon(t *testing.T) {
	t.Setenv("SESSIONBAY_DATA_DIR", t.TempDir())
	if code, out := command("remote", "devices"); code != exitNoDaemon {
		t.Errorf("%d %s", code, out)
	}
}

func TestShortIDs(t *testing.T) {
	got := shortIDs([]login{{ID: "abcdefgh-1"}, {ID: "abcdefgh-2"}, {ID: "abc"}, {ID: "zzzzzzzzzz"}})
	if want := []string{"abcdefgh-1", "abcdefgh-2", "abc", "zzzzzzzz"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestRemoteDevicesRemoveAsJSON(t *testing.T) {
	for _, isGone := range []bool{false, true} {
		d := loginsIn(t, logins)
		d.gone = isGone
		want := `{"ended":1}`
		if isGone {
			want = `{"ended":0}`
		}
		if code, out := command("remote", "devices", "remove", "bb", "--json"); code != exitOK || strings.TrimSpace(out) != want {
			t.Errorf("gone %v: %d %s", isGone, code, out)
		}
	}
}
