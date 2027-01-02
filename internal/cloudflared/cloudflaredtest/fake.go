// Package cloudflaredtest is a cloudflared and a systemd for tests. No test may run the real ones: the machine of a
// developer can have tunnels in use.
package cloudflaredtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/service"
)

// ID is that of each tunnel that is made. Planted stands where the real program prints or keeps a secret.
const (
	ID      = "11111111-2222-4333-8444-555555555555"
	Planted = "made-up-and-never-to-be-shown"
)

// script knows the commands that SessionBay uses, and ends with an error at every other one. It answers in the
// words of the real program. There is one tunnel at a time, and the first has ID.
const script = `#!/bin/sh
here=$(dirname "$0")
echo "$*" >>"$here/calls"
env | grep -E '^(TUNNEL_|NO_AUTOUPDATE)' >>"$here/settings"
[ -e "$here/hang" ] && sleep 60
[ "$1 $2 $4" = "tunnel --config --origincert" ] && [ -s "$3" ] && [ -s "$5" ] || { echo "the fake does not know: $*" >&2; exit 8; }
shift 5
[ -e "$here/deny" ] && { echo "ERR Failed: Unauthorized ` + Planted + `" >&2; exit 1; }
name=$(cat "$here/tunnel" 2>/dev/null)
id=$(cat "$here/id" 2>/dev/null || echo ` + ID + `)
case "$*" in
"create --credentials-file "*" --output json sessionbay-"*)
	[ -e "$3" ] && { echo "$3 already exists" >&2; exit 1; }
	echo '{"TunnelSecret":"` + Planted + `"}' >"$3"
	[ -e "$here/break" ] && { echo "no answer" >&2; exit 1; }
	[ -e "$here/id" ] && id=${id%?}$((${id##*5555} + 1))
	echo "$id" >"$here/id"
	echo "$6" >"$here/tunnel"
	printf '{\n  "id": "%s",\n  "name": "%s",\n  "token": "` + Planted + `"\n}\n' "$id" "$6" ;;
"list --id "*" --output json")
	[ "$name" ] && [ "$3" = "$id" ] || { echo "[]"; exit; }
	printf '[\n  {"id": "%s", "name": "%s"}\n]\n' "$id" "$name" ;;
"info --output json "*)
	[ "$name" ] && [ "$4" = "$id" ] || { echo "Can't get tunnel information" >&2; exit 1; }
	[ -e "$here/info" ] && { cat "$here/info"; exit; }
	[ -e "$here/unknown" ] && { printf '{"id": "%s", "name": "%s"}\n' "$id" "$name"; exit; }
	pending=false
	[ -e "$here/ended" ] && pending=true
	connectors=
	[ -e "$here/runs" ] && [ ! -e "$here/unconnected" ] && connectors='{"version": "2030.1.0", "conns": [{"colo_name": "xyz01", "is_pending_reconnect": '$pending'}]}'
	printf '{\n  "id": "%s",\n  "name": "%s",\n  "conns": [%s]\n}\n' "$id" "$name" "$connectors" ;;
"route dns "*)
	[ "$name" ] && [ "$3" = "$id" ] || { echo "Failed to add route: no such tunnel" >&2; exit 1; }
	host=$4
	[ -e "$here/zone" ] && case "$host" in *."$(cat "$here/zone")") ;; *) host=$host.$(cat "$here/zone") ;; esac
	if [ -e "$here/dns-$host" ]; then
		[ "$(cat "$here/dns-$host")" = "$id" ] || { echo "Failed to add route: code: 1003, reason: An A, AAAA, or CNAME record with that host already exists." >&2; exit 1; }
		echo "2030-01-02T03:04:05Z INF $host is already configured to route to your tunnel tunnelID=$id" >&2
	else
		echo "$id" >"$here/dns-$host"
		echo "2030-01-02T03:04:05Z INF Added CNAME $host which will route to this tunnel tunnelID=$id" >&2
	fi ;;
"delete -f sessionbay-"*)
	[ "$name" = "$3" ] || { echo "there should only be 1 non-deleted Tunnel named $3" >&2; exit 1; }
	rm "$here/tunnel" ;;
"delete -f "*)
	[ "$name" ] && [ "$3" = "$id" ] || { echo "Tunnel $3 has already been deleted" >&2; exit 1; }
	rm "$here/tunnel" ;;
*) echo "the fake does not know: $*" >&2; exit 8 ;;
esac
`

// Fake keeps what Cloudflare and systemd would.
type Fake struct {
	t   testing.TB
	dir string

	mu      sync.Mutex
	active  bool
	broken  bool
	systemd []string
}

// New is signed in, and has no tunnel.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{t: t, dir: t.TempDir()}
	f.write("cloudflared", script, 0o700)
	f.Write("cert.pem", "made up")
	return f
}

// Dir has the program in it, to be put on a PATH.
func (f *Fake) Dir() string { return f.dir }

// Program runs the fake.
func (f *Fake) Program() *cloudflared.Program {
	return &cloudflared.Program{
		Find: func() (string, error) {
			path := filepath.Join(f.dir, "cloudflared")
			if _, err := os.Stat(path); err != nil {
				return "", cloudflared.ErrMissing
			}
			return path, nil
		},
		Certs: []string{filepath.Join(f.dir, "none.pem"), filepath.Join(f.dir, "cert.pem")},
	}
}

// Service is one for this folder, under a systemd that only notes what it is told.
func (f *Fake) Service(folder string) *cloudflared.Service {
	return &cloudflared.Service{OS: "linux", Home: f.dir, Folder: folder, Run: f.run}
}

func (f *Fake) run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	said := strings.Join(append([]string{name}, args...), " ")
	f.systemd = append(f.systemd, said)
	switch {
	case f.broken:
		return "", errors.New("exit status 1")
	case strings.HasSuffix(said, " is-system-running"):
		return "running\n", nil
	case strings.Contains(said, " restart "):
		f.active = true
		f.write("runs", "", 0o600)
	case strings.Contains(said, " disable --now "):
		f.active = false
		if err := os.RemoveAll(filepath.Join(f.dir, "runs")); err != nil {
			f.t.Error(err)
		}
	case strings.Contains(said, " is-active ") && !f.active:
		return "", errors.New("exit status 3")
	}
	return "", nil
}

// Break has systemd fail from now on, or work again.
func (f *Fake) Break(on bool) { f.mu.Lock(); f.broken = on; f.mu.Unlock() }

// Active says whether the service runs.
func (f *Fake) Active() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.active }

// Unit is the text of the service, "" without one.
func (f *Fake) Unit() string {
	return f.Read(filepath.Join(".config", "systemd", "user", cloudflared.UnitName))
}

// Write sets how it answers. "deny" lets nothing be done, "break" fails after half of a tunnel was made, "hang"
// never answers, "unconnected" keeps the running program from reaching Cloudflare, "ended" says of its
// connections that they have ended, "unknown" leaves them out of the answer, "info" is the whole
// answer, "zone" holds the domain that it is signed in to, and "dns-NAME" what a name leads to.
func (f *Fake) Write(name, text string) { f.t.Helper(); f.write(name, text, 0o600) }

func (f *Fake) write(name, text string, mode os.FileMode) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), mode); err != nil {
		f.t.Fatal(err)
	}
}

// Forget takes one of these away.
func (f *Fake) Forget(name string) {
	f.t.Helper()
	if err := os.RemoveAll(filepath.Join(f.dir, name)); err != nil {
		f.t.Fatal(err)
	}
}

// Read is what stands in one of its files, "" without it.
func (f *Fake) Read(name string) string {
	raw, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

// Calls are the commands that were run, without what is the same for each.
func (f *Fake) Calls() []string {
	var out []string
	for line := range strings.Lines(f.Read("calls")) {
		if words := strings.Fields(line); len(words) > 5 {
			out = append(out, strings.Join(slices.DeleteFunc(words[5:], filepath.IsAbs), " "))
		}
	}
	return out
}

var _ service.Runner = (&Fake{}).run
