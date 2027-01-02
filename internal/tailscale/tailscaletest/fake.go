// Package tailscaletest is a tailscale for tests. No test may run the real one: the machine of a developer can
// have it signed in and in use.
package tailscaletest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tailscale"
)

// Name is that of the machine in its network.
const Name = "yard.tail1234.ts.net"

// Up is the status of a machine that has all it needs.
const Up = `{"Version":"1.2.3","BackendState":"Running","Self":{"DNSName":"` + Name + `.","TailscaleIPs":["127.0.0.1"]},"CertDomains":["` + Name + `"]}`

// Fake keeps what the program would in a folder.
type Fake struct {
	t   testing.TB
	dir string
}

// Rename gives the machine another name. As with the real program, what is served keeps the old one, under which
// it cannot be taken away any more.
func (f *Fake) Rename(name string) {
	f.t.Helper()
	f.Write("status", strings.ReplaceAll(Up, Name, name))
	f.write("tailscale", strings.ReplaceAll(script, Name, name), 0o700)
}

// script knows the commands that SessionBay uses, and ends with an error at every other one.
const script = `#!/bin/sh
cd "$(dirname "$0")" || exit 9
echo "$*" >>calls
[ -e hang ] && sleep 60
case "$*" in
"status --json --peers=false") cat status ;;
"serve status --json")
	[ -e serve ] && { cat serve; exit; }
	tcp=; web=; public=
	for one in at-*; do
		[ -e "$one" ] || continue
		port=${one#at-}
		name=$(cat "name-$port" 2>/dev/null || echo "` + Name + `")
		tcp="$tcp${tcp:+,}\"$port\":{\"HTTPS\":true}"
		web="$web${web:+,}\"$name:$port\":{\"Handlers\":{\"/\":{\"Proxy\":\"$(cat "$one")\"}}}"
		[ -e "public-$port" ] && public="$public${public:+,}\"$name:$port\":true"
	done
	echo "{\"TCP\":{$tcp},\"Web\":{$web},\"AllowFunnel\":{$public}}" ;;
"serve --bg --yes --https="*" http://127.0.0.1:"*)
	[ -e deny ] && { echo "error: Access denied: serve config denied" >&2; exit 1; }
	[ -e idle ] && { echo "To use it, visit: https://login.example/secret"; exit; }
	port=${4#--https=}
	echo "` + Name + `" >"name-$port"
	printf %s "$5" >"at-$port" ;;
"serve --yes --https="*" off")
	[ -e deny ] && { echo "error: Access denied: serve config denied" >&2; exit 1; }
	port=${3#--https=}
	[ -e "at-$port" ] && [ "$(cat "name-$port" 2>/dev/null || echo "` + Name + `")" != "` + Name + `" ] &&
		{ echo "error: handler does not exist" >&2; exit 1; }
	[ -e slow ] && sleep "$(cat slow)"
	rm -f "at-$port" "public-$port" "name-$port" ;;
*) echo "the fake does not know: $*" >&2; exit 8 ;;
esac
`

// New is a machine that is signed in, at which nothing is served.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{t, t.TempDir()}
	f.Write("status", Up)
	f.write("tailscale", script, 0o700)
	return f
}

// Dir has the program in it, to be put on a PATH.
func (f *Fake) Dir() string { return f.dir }

// Program runs the fake.
func (f *Fake) Program() *tailscale.Program {
	return &tailscale.Program{Find: func() (string, error) { return filepath.Join(f.dir, "tailscale"), nil }}
}

// Write sets what it answers: "status", or "serve" for the whole of what is served. With "deny" it lets nothing
// be changed, with "idle" it does nothing and says a link, with "hang" it does not end, and with "slow" it takes
// that many seconds to take an entry away. "public-PORT" is Funnel turned on for what is served there.
func (f *Fake) Write(name, text string) { f.t.Helper(); f.write(name, text, 0o600) }

func (f *Fake) write(name, text string, mode os.FileMode) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), mode); err != nil {
		f.t.Fatal(err)
	}
}

// Forget undoes a Write.
func (f *Fake) Forget(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
		f.t.Fatal(err)
	}
}

// At is what is served at a port, "" for nothing.
func (f *Fake) At(port string) string {
	raw, _ := os.ReadFile(filepath.Join(f.dir, "at-"+port))
	return string(raw)
}

// Changes are the commands so far that change something.
func (f *Fake) Changes() []string {
	raw, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	var out []string
	for line := range strings.Lines(string(raw)) {
		if line = strings.TrimSpace(line); !strings.Contains(line, "status") {
			out = append(out, line)
		}
	}
	return out
}
