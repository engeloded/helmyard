package servers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	selfID  = "00000000000000000000000000000000"
	thereID = "11111111111111111111111111111111"
)

func TestExplain(t *testing.T) {
	for said, want := range map[string]struct {
		reason string
		user   bool
	}{
		"@@@\n@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.": {ReasonHostKey, true},
		"No ED25519 host key is known for box and you have requested strict checking.\r\n":         {ReasonHostKey, true},
		"me@box: Permission denied (publickey).":                                                   {ReasonKeyRefused, true},
		"ssh: connect to host box port 22: Connection refused":                                     {ReasonUnreachable, false},
		"ssh: Could not resolve hostname box: Name or service unknown":                             {ReasonUnreachable, false},
		"Timeout, server box not responding.":                                                      {ReasonUnreachable, false},
		"Bad owner or permissions on /home/me/.ssh/config":                                         {ReasonFailed, true},
		"": {ReasonUnreachable, false},
	} {
		if got := explain(exitSSH, said, true); got == nil || got.Reason != want.reason || got.NeedsUser != want.user {
			t.Errorf("%q: %+v", said, got)
		}
	}
	if got := explain(exitNotFound, "sh: not found", true); got.Reason != ReasonKeyRefused {
		t.Errorf("a revoked key: %+v", got)
	}
	if got := explain(exitNotFound, "", false); got.Reason != ReasonNotInstalled {
		t.Errorf("%+v", got)
	}
	if got := explain(exitSSH, "a\x1b[31m\u202e\nbad\x07", false); got.Text != "it cannot be reached: bad" {
		t.Errorf("%q", got.Text)
	}
}

func TestArgumentsOfSSH(t *testing.T) {
	args := SSH{Address: "me@box", KeyFile: "/data/100%/key"}.arguments()
	joined := strings.Join(args, " ")
	for _, want := range []string{"BatchMode=yes", "StrictHostKeyChecking=yes", "ForwardAgent=no", "ForwardX11=no", "ClearAllForwardings=yes",
		"PermitLocalCommand=no", "ControlPath=none", "IdentityAgent=none", "-i /data/100%%/key", "-- me@box " + noShell} {
		if !strings.Contains(joined, want) {
			t.Errorf("no %s in %s", want, joined)
		}
	}
	if own := strings.Join(SSH{Address: "box"}.arguments(), " "); strings.Contains(own, "-i ") || !strings.Contains(own, `exec "$p" bridge`) {
		t.Errorf("%s", own)
	}
	if ipv6 := strings.Join(SSH{Address: "ssh://me@[2001:db8::1]:2222"}.arguments(), " "); !strings.Contains(ipv6, "-p 2222 -- me@2001:db8::1 ") {
		t.Errorf("unexpected IPv6 destination: %s", ipv6)
	}
	for address, valid := range map[string]bool{"box": true, "me@box.example": true, "ssh://me@box:2222": true, "me@[::1]": true,
		"-oProxyCommand=x": false, "": false, "a b": false, "a;b": false, "$(x)": false, "ssh://-x": false, "a\nb": false, "a/b": false} {
		if ValidAddress(address) != valid {
			t.Errorf("%q", address)
		}
	}
}

// What is asked of the other machine's shell finds the program where an install puts it, or in the
// PATH, or says that there is none.
func TestFind(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	run := func() (string, int) {
		cmd := exec.Command("/bin/sh", "-c", find("peers accept"))
		cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"}
		out, _ := cmd.Output()
		return strings.TrimSpace(string(out)), cmd.ProcessState.ExitCode()
	}
	if out, status := run(); status != exitNotFound || out != "" {
		t.Errorf("%q %d", out, status)
	}
	for _, path := range []string{filepath.Join(bin, "sessionbay"), filepath.Join(home, ".local", "bin", "sessionbay")} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("#!/bin/sh\necho \"$0 $*\"\n"), 0o700)); err != nil {
			t.Fatal(err)
		}
		if out, status := run(); status != 0 || out != path+" peers accept" {
			t.Errorf("%q %d", out, status)
		}
	}
}

func TestKeys(t *testing.T) {
	dir := t.TempDir()
	pair, err := NewPair()
	if err != nil {
		t.Fatal(err)
	}
	key := NewKey()
	if !ValidKey(key) || key == NewKey() || !authkeys.ValidID(NewPeerID()) {
		t.Errorf("%q", key)
	}
	if err := pair.Save(dir, key); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(KeyFile(dir, key))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) != pair.Public {
		t.Errorf("not the same pair: %v", err)
	}
	if err := pair.Save(dir, key); err == nil {
		t.Error("wrote over the key of a server")
	}
	if err := errors.Join(Forget(dir, key), Forget(dir, key)); err != nil {
		t.Error(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, folder)); len(left) > 0 {
		t.Errorf("%v", left)
	}
	for _, bad := range []string{"", "..", "../../x", "abcdef/", "ABCDEF"} {
		if pair.Save(dir, bad) == nil || Forget(dir, bad) == nil {
			t.Errorf("took %q", bad)
		}
	}
}

// accept talks with an Acceptor as a hub does.
func accept(t *testing.T, file string, say ...string) string {
	t.Helper()
	var out bytes.Buffer
	a := Acceptor{File: file, Program: "/bin/sessionbay", Hello: func() (peer.Hello, error) { return peer.Hello{Level: 1, ServerID: thereID}, nil }}
	_ = a.Accept(strings.NewReader(strings.Join(say, "\n")), &out)
	return out.String()
}

// What is taken back is the line that was added, and no other with its id.
func TestAcceptTakesBackOnlyItsOwnLine(t *testing.T) {
	pair, err := NewPair()
	if err != nil {
		t.Fatal(err)
	}
	file := authkeys.Path(t.TempDir())
	login := strings.TrimSpace(pair.Public) + " sessionbay-peer 0123456789abcdef laptop\n"
	if err := errors.Join(os.Mkdir(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(login), 0o600)); err != nil {
		t.Fatal(err)
	}
	said := accept(t, file, `{"id":"0123456789abcdef","name":"laptop","public_key":"`+pair.Public+`"}`, `{"write":true}`, `{"undo":true}`)
	if raw, err := os.ReadFile(file); err != nil || string(raw) != login {
		t.Errorf("%v %s\n%s", err, raw, said)
	}
}

// between changes the file before the last word is heard.
type between struct {
	said []string
	last func()
}

func (b *between) Read(p []byte) (int, error) {
	if len(b.said) == 0 {
		return 0, io.EOF
	}
	if len(b.said) == 1 {
		b.last()
	}
	n := copy(p, b.said[0]+"\n")
	b.said = b.said[1:]
	return n, nil
}

func TestAcceptSaysWhenItsLineWasChanged(t *testing.T) {
	pair, err := NewPair()
	if err != nil {
		t.Fatal(err)
	}
	file := authkeys.Path(t.TempDir())
	in := &between{said: []string{`{"id":"0123456789abcdef","name":"laptop","public_key":"` + pair.Public + `"}`, `{"write":true}`, `{"undo":true}`}}
	in.last = func() {
		raw, err := os.ReadFile(file)
		if err := errors.Join(err, os.WriteFile(file, append([]byte("pty,"), raw...), 0o600)); err != nil {
			t.Error(err)
		}
	}
	var out bytes.Buffer
	a := Acceptor{File: file, Program: "/bin/sessionbay", Hello: func() (peer.Hello, error) { return peer.Hello{Level: 1, ServerID: thereID}, nil }}
	err = a.Accept(in, &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	last := lines[len(lines)-1]
	// A refusal is what every version of the other side takes for "it is not certain".
	if err == nil || !strings.Contains(last, `"refused":"failed"`) || !strings.Contains(last, "not taken out") || strings.Contains(last, `"done"`) {
		t.Errorf("%v\n%s", err, out.String())
	}
}

func TestAcceptKeepsALineOnlyWhenTold(t *testing.T) {
	pair, err := NewPair()
	if err != nil {
		t.Fatal(err)
	}
	ask := `{"id":"0123456789abcdef","name":"laptop","public_key":"` + pair.Public + `"}`
	const write, keep, undo = `{"write":true}`, `{"keep":true}`, `{"undo":true}`
	for name, c := range map[string]struct {
		say  []string
		want int
	}{
		"only asked": {[]string{ask}, 0}, "a no": {[]string{ask, "{}"}, 0}, "nonsense": {[]string{ask, "write"}, 0}, "keep at once": {[]string{ask, keep}, 0},
		"left after it was written": {[]string{ask, write}, 0}, "undone": {[]string{ask, write, undo}, 0}, "nonsense after it": {[]string{ask, write, "}"}, 0},
		"kept": {[]string{ask, write, keep}, 1}, "without a key": {[]string{"{}", write, keep}, 0}, "another key's options": {[]string{strings.Replace(ask, "ssh-", "no-pty ssh-", 1), write, keep}, 0},
	} {
		file := authkeys.Path(t.TempDir())
		said := accept(t, file, c.say...)
		if got, err := authkeys.List(file); err != nil || len(got) != c.want {
			t.Errorf("%s: %v %v\n%s", name, got, err, said)
		}
		if len(c.say) == 1 {
			if _, err := os.Stat(filepath.Dir(file)); err == nil {
				t.Errorf("%s: made the folder", name)
			}
		}
	}
}

// pipeTransport reaches a bridge in this process, of a daemon that a test makes.
type pipeTransport struct {
	mu     sync.Mutex
	daemon *httptest.Server
	fail   *Problem
	opened int
	last   net.Conn
}

type pipeStream struct{ net.Conn }

func (pipeStream) Why() error { return nil }

func (p *pipeTransport) Open(context.Context) (Stream, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened++
	if p.fail != nil {
		return nil, p.fail
	}
	here, there := net.Pipe()
	p.last = there
	go func() {
		_ = peer.Serve(context.Background(), there, peer.Daemon{Address: p.daemon.Listener.Addr().String(), TokenHeader: "X"}, "me")
	}()
	return pipeStream{here}, nil
}

func (p *pipeTransport) set(fail *Problem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = fail
	if p.last != nil {
		_ = p.last.Close()
	}
}

func (p *pipeTransport) tries() int { p.mu.Lock(); defer p.mu.Unlock(); return p.opened }

type ledger struct {
	mu   sync.Mutex
	rows []store.Server
}

func (l *ledger) Servers() ([]store.Server, error)  { return l.rows, nil }
func (l *ledger) AddServer(one store.Server) error  { l.rows = append(l.rows, one); return nil }
func (l *ledger) SawServer(string, time.Time) error { return nil }
func (l *ledger) RemoveServer(string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows = nil
	return nil
}

// newHub has one server, box01, that says hello.
func newHub(t *testing.T, hello peer.Hello) (*Hub, *pipeTransport, func()) {
	t.Helper()
	hello.Version = "1.0.0"
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case peer.ConnectPath:
			_ = json.NewEncoder(w).Encode(peer.Registration{Secret: "s", Hello: hello})
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		case peer.LeavePath:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, "from there")
		}
	}))
	t.Cleanup(daemon.Close)
	through := &pipeTransport{daemon: daemon}
	h, err := New(Config{Ledger: &ledger{rows: []store.Server{{Key: "boxbox", ServerID: thereID, Name: "Box", Credential: store.CredentialOwnKey}}}, SelfID: selfID,
		DataDir: t.TempDir(), FirstPause: 5 * time.Millisecond, Transport: func(store.Server) (Transport, error) { return through, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Error("the hub does not end")
		}
	}
	t.Cleanup(stop)
	return h, through, stop
}

func (h *Hub) wait(t *testing.T, state State) Status {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if got := h.Status(); len(got) == 1 && got[0].State == state {
			return got[0]
		}
	}
	t.Fatalf("not %s: %+v", state, h.Status())
	panic("not reached")
}

func TestAConnectionComesBack(t *testing.T) {
	h, through, stop := newHub(t, peer.Hello{Level: 1, ServerID: thereID})
	if got := h.wait(t, Online); got.Version != "1.0.0" || got.SeenAt != nil || got.Update != "" {
		t.Errorf("%+v", got)
	}
	way, err := h.Open("boxbox", false)
	if err != nil {
		t.Fatal(err)
	}
	response, err := (&http.Client{Transport: way}).Get("http://server/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	if _ = response.Body.Close(); string(body) != "from there" {
		t.Errorf("%s", body)
	}

	through.set(&Problem{Reason: ReasonUnreachable, Text: "gone"})
	h.wait(t, Offline)
	if _, err := h.Open("boxbox", false); !errors.Is(err, ErrOffline) {
		t.Errorf("%v", err)
	}
	if got := h.wait(t, Offline); got.SeenAt == nil {
		t.Errorf("%+v", got)
	}
	through.set(nil)
	h.wait(t, Online)
	if _, err := h.Open("nobody", false); !errors.Is(err, ErrUnknown) {
		t.Errorf("%v", err)
	}
	stop()
	if _, err := h.Open("boxbox", false); !errors.Is(err, ErrOffline) {
		t.Errorf("after the end: %v", err)
	}
}

// Too many wrong keys can lock an account, so nothing is tried until the user says so.
func TestARefusedKeyIsNotTriedAgain(t *testing.T) {
	h, through, _ := newHub(t, peer.Hello{Level: 1, ServerID: thereID})
	h.wait(t, Online)
	through.set(keyRefused())
	h.wait(t, Attention)
	tries := through.tries()
	time.Sleep(100 * time.Millisecond) // many pauses
	if got := through.tries(); got != tries {
		t.Errorf("tried %d more times", got-tries)
	}
	through.set(nil)
	if err := h.Reconnect("boxbox"); err != nil {
		t.Fatal(err)
	}
	h.wait(t, Online)
	if err := h.Reconnect("nobody"); !errors.Is(err, ErrUnknown) {
		t.Errorf("%v", err)
	}
}

func TestAnotherServerThere(t *testing.T) {
	h, _, _ := newHub(t, peer.Hello{Level: 1, ServerID: selfID})
	if got := h.wait(t, Attention); got.Reason != ReasonOther {
		t.Errorf("%+v", got)
	}
}

func TestTheHubTellsWhichHooksAreMissing(t *testing.T) {
	hostile := []string{"claude", "'; id #", "\x1b[2J"}
	if got := (&Offer{Hello: peer.Hello{MissingHooks: hostile}.Shown()}).Hello.MissingHooks; !slices.Equal(got, []string{"claude"}) {
		t.Errorf("%q", got)
	}
	for _, missing := range [][]string{nil, {}, {"claude"}} {
		h, _, stop := newHub(t, peer.Hello{Level: 1, ServerID: thereID, MissingHooks: missing})
		if got := h.wait(t, Online); !slices.Equal(got.MissingHooks, missing) || (got.MissingHooks == nil) != (missing == nil) {
			t.Errorf("%#v: %+v", missing, got)
		}
		stop()
	}
}

func TestHowToStartSessionBayThere(t *testing.T) {
	const linux, mac = "systemctl --user start sessionbay", "launchctl kickstart -k gui/$(id -u)/local.sessionbay"
	for system, want := range map[string][2]bool{"linux": {true, false}, "darwin": {false, true}, "": {true, true}, "x\x1b": {true, true}} {
		if got := startCommand(system); strings.Contains(got, linux) != want[0] || strings.Contains(got, mac) != want[1] || strings.Contains(got, "\x1b") {
			t.Errorf("%q: %s", system, got)
		}
	}
}

func TestAnotherVersionThere(t *testing.T) {
	h, _, _ := newHub(t, peer.Hello{Level: 9, ServerID: thereID})
	if got := h.wait(t, Online); got.Update != "here" {
		t.Errorf("%+v", got)
	}
	if _, err := h.Open("boxbox", false); !errors.Is(err, ErrVersion) {
		t.Errorf("%v", err)
	}
	if _, err := h.Open("boxbox", true); err != nil {
		t.Errorf("not even the live list: %v", err)
	}
	if whoUpdates(peer.APILevel-1) != "there" {
		t.Error("the older one is not told to update")
	}
}

func TestStatusSaysWhoseSSHItIs(t *testing.T) {
	for credential, own := range map[string]bool{store.CredentialOwnKey: false, store.CredentialUserSSH: true} {
		if got := newMember(store.Server{Credential: credential}).status.OwnSSH; got != own {
			t.Errorf("%s: %v", credential, got)
		}
	}
}

func TestRemove(t *testing.T) {
	h, _, _ := newHub(t, peer.Hello{Level: 1, ServerID: thereID})
	h.wait(t, Online)
	pair, err := NewPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := pair.Save(h.cfg.DataDir, "boxbox"); err != nil {
		t.Fatal(err)
	}
	if left, err := h.Remove(context.Background(), "boxbox"); !left || err != nil {
		t.Errorf("%v %v", left, err)
	}
	if _, err := os.Stat(KeyFolder(h.cfg.DataDir, "boxbox")); err == nil || len(h.Status()) > 0 {
		t.Error("something is left")
	}
	if _, err := h.Remove(context.Background(), "boxbox"); !errors.Is(err, ErrUnknown) {
		t.Errorf("%v", err)
	}
	if err := h.Add(store.Server{Key: "selfie", ServerID: selfID}); !errors.Is(err, ErrSelf) {
		t.Errorf("%v", err)
	}
	if err := h.Add(store.Server{Key: "boxbox", ServerID: thereID, Name: "Box"}); err != nil {
		t.Fatal(err)
	}
	h.wait(t, Online)
}

func TestSSHThatIsNotThere(t *testing.T) {
	_, err := Connect(t.Context(), SSH{Program: filepath.Join(t.TempDir(), "ssh"), Address: "box"})
	var problem *Problem
	if !errors.As(err, &problem) || !problem.NeedsUser {
		t.Errorf("%v", err)
	}
}

// What a hung ssh leaves is ended, with all that it started.
func TestAHungSSHIsEnded(t *testing.T) {
	dir := t.TempDir()
	program, child := filepath.Join(dir, "ssh"), filepath.Join(dir, "child")
	script := "#!/bin/sh\ntrap '' TERM\nsleep 600 &\necho $! >" + child + "\nwait\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)
	if _, err := Connect(ctx, SSH{Program: program, Address: "box"}); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	raw, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(raw))
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		if stat := strings.TrimSpace(string(out)); stat == "" || slices.Contains([]byte(stat), 'Z') {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("what ssh started still runs")
		}
	}
}

func TestWhatSSHSaysInTheTerminal(t *testing.T) {
	var out strings.Builder
	shown := &plainWriter{to: &out}
	for _, part := range []string{"a\x1b[2Jb\r\nCaf\xc3", "\xa9\x07\xff \u202eevil\u009b1m\ttab\n"} {
		if n, err := shown.Write([]byte(part)); n != len(part) || err != nil {
			t.Errorf("%d %v", n, err)
		}
	}
	shown.mute()
	_, _ = shown.Write([]byte("Change it? [y/N]"))
	if got, want := out.String(), "a[2Jb\nCaf\u00e9 evil1m tab\n"; got != want {
		t.Errorf("%q, not %q", got, want)
	}
}
