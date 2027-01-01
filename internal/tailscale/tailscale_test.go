package tailscale_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tailscale/tailscaletest"
)

const name = tailscaletest.Name

var place = tailscale.Place{Name: name, Port: 7443, To: "7171"}

func TestHowFarTheMachineIs(t *testing.T) {
	for status, want := range map[string]tailscale.State{
		tailscaletest.Up: tailscale.Ready,
		`{"BackendState":"NeedsLogin","AuthURL":"https://login.example/secret"}`: tailscale.SignedOut,
		`{"BackendState":"NoState"}`: tailscale.SignedOut,
		`{"BackendState":"Stopped"}`: tailscale.Stopped,
		strings.Replace(tailscaletest.Up, `"CertDomains":["`+name+`"]`, `"CertDomains":null`, 1):         tailscale.NoHTTPS,
		strings.Replace(tailscaletest.Up, `"CertDomains":["`+name+`"]`, `"CertDomains":["b.ts.net"]`, 1): tailscale.NoHTTPS,
		strings.Replace(tailscaletest.Up, `"DNSName":"`+name+`."`, `"DNSName":""`, 1):                    tailscale.NoHTTPS,
		"": "", "null": "", "[]": "", "{}": "", `{"BackendState":"Running"}`: "", `{"BackendState":"Dancing"}`: "",
		strings.Replace(tailscaletest.Up, `"DNSName":"`+name+`."`, `"DNSName":"evil.example/x?."`, 1): "",
		strings.Replace(tailscaletest.Up, `"DNSName":"`+name+`."`, `"DNSName":"a.b --https=1 "`, 1):   "",
	} {
		fake := tailscaletest.New(t)
		fake.Write("status", status)
		got, err := fake.Program().Machine(t.Context())
		if want == "" {
			if !errors.Is(err, tailscale.ErrUnclear) {
				t.Errorf("%s: %+v %v", status, got, err)
			}
			continue
		}
		if err != nil || got.State != want || want == tailscale.Ready && got.Name != name {
			t.Errorf("%s: %+v %v", status, got, err)
		}
	}
	none := &tailscale.Program{Find: func() (string, error) { return "", tailscale.ErrMissing }}
	if got, err := none.Machine(t.Context()); err != nil || got.State != tailscale.Missing {
		t.Errorf("%+v %v", got, err)
	}
}

func TestWhatIsAtAPort(t *testing.T) {
	const (
		tcp  = `"TCP":{"7443":{"HTTPS":true}}`
		web  = `"Web":{"` + name + `:7443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7171"}}}}`
		here = `{` + tcp + `,` + web + `}`
	)
	change := func(old, new string) string {
		if !strings.Contains(here, old) {
			t.Fatal(old)
		}
		return strings.Replace(here, old, new, 1)
	}
	for config, want := range map[string]tailscale.Entry{
		"{}": tailscale.None, "null": tailscale.None,
		here: tailscale.Ours,
		`{"TCP":{"443":{"HTTPS":true}},"Web":{"` + name + `:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7171"}}}}}`: tailscale.None,
		change(`:7171`, `:3000`):                                         tailscale.Foreign,
		change(`127.0.0.1:7171`, `127.0.0.1:7171/x`):                     tailscale.Foreign,
		change(`"/":{`, `"/x":{`):                                        tailscale.Foreign,
		change(`"/":{`, `"/x":{"Text":"mine"},"/":{`):                    tailscale.Foreign,
		change(`{"Proxy"`, `{"AcceptAppCaps":["a"],"Proxy"`):             tailscale.Foreign,
		change(`{"HTTPS":true}`, `{"HTTP":true}`):                        tailscale.Foreign,
		change(`{"HTTPS":true}`, `{"HTTPS":true,"More":1}`):              tailscale.Foreign,
		change(name, "other.ts.net"):                                     tailscale.Foreign,
		change(`"Web":{`, `"Web":{"other.ts.net:7443":{"Handlers":{}},`): tailscale.Foreign,
		`{` + tcp + `}`: tailscale.Foreign,
		`{` + web + `}`: tailscale.Foreign,
		`{"TCP":{"7443":{"TCPForward":"127.0.0.1:22"}}}`:                                     tailscale.Foreign,
		`{"Foreground":{"a":` + here + `}}`:                                                  tailscale.Foreign,
		change(`{"TCP"`, `{"Foreground":{"a":{"TCP":{"7443":{"HTTPS":true}}}},"TCP"`):        tailscale.Foreign,
		change(`{"TCP"`, `{"AllowFunnel":{"`+name+`:7443":true},"TCP"`):                      tailscale.Public,
		change(`{"TCP"`, `{"AllowFunnel":{"other.ts.net:7443":true},"TCP"`):                  tailscale.Public,
		change(`{"TCP"`, `{"AllowFunnel":{"`+name+`:7443":false},"TCP"`):                     tailscale.Ours,
		change(`{"TCP"`, `{"AllowFunnel":{"`+name+`:443":true},"TCP"`):                       tailscale.Ours,
		change(`{"TCP"`, `{"Foreground":{"a":{"AllowFunnel":{"`+name+`:7443":true}}},"TCP"`): tailscale.Public,
		"": "", "[]": "", `{"TCP":[]}`: "", `{"AllowFunnel":"all"}`: "",
	} {
		fake := tailscaletest.New(t)
		fake.Write("serve", config)
		got, err := fake.Program().Look(t.Context(), place)
		if got != want || (want == "") != errors.Is(err, tailscale.ErrUnclear) {
			t.Errorf("%s: %q %v, not %q", config, got, err, want)
		}
		if want == tailscale.Ours || want == tailscale.None || want == "" {
			continue
		}
		// What is not ours is never changed, whichever way.
		if made, err := fake.Program().Serve(t.Context(), place); made || !errors.Is(err, tailscale.ErrTaken) {
			t.Errorf("%s: served %v %v", config, made, err)
		}
		if want == tailscale.Public {
			continue // see TestAPublicEntryIsTakenAway
		}
		// One that still leads to SessionBay is not said to be gone.
		left, err := fake.Program().Unserve(t.Context(), place)
		if here := strings.Contains(config, "127.0.0.1:7171"); !left || errors.Is(err, tailscale.ErrChanged) != here || !here && err != nil {
			t.Errorf("%s: left %v %v", config, left, err)
		}
		if done := fake.Changes(); len(done) != 0 {
			t.Errorf("%s: %q", config, done)
		}
	}
}

// Funnel makes what Serve made public, which is a reason to take it away and none to leave it.
func TestAPublicEntryIsTakenAway(t *testing.T) {
	fake := tailscaletest.New(t)
	fake.Write("at-7443", "http://127.0.0.1:7171")
	fake.Write("public-7443", "")
	p := fake.Program()
	if got, err := p.Look(t.Context(), place); got != tailscale.Public || err != nil {
		t.Fatalf("%q %v", got, err)
	}
	if left, err := p.Unserve(t.Context(), place); left || err != nil || fake.At("7443") != "" {
		t.Errorf("%v %v, still %q", left, err, fake.At("7443"))
	}
	// The same words, and nothing done.
	fake.Write("serve", `{"AllowFunnel":{"`+name+`:7443":true},"TCP":{"7443":{"HTTPS":true}},"Web":{"`+name+`:7443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7171"}}}}}`)
	if left, err := p.Unserve(t.Context(), place); left || !errors.Is(err, tailscale.ErrUnclear) {
		t.Errorf("not taken away: %v %v", left, err)
	}
	// Public, but something else of the user's.
	fake.Write("serve", `{"AllowFunnel":{"`+name+`:7443":true},"TCP":{"7443":{"HTTPS":true}},"Web":{"`+name+`:7443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`)
	before := len(fake.Changes())
	if left, err := p.Unserve(t.Context(), place); !left || err != nil || len(fake.Changes()) != before {
		t.Errorf("the user's own: %v %v", left, err)
	}
	fake.Write("serve", `{"TCP":{"7443":{"TCPForward":"localhost:7171"}}}`)
	if left, err := p.Unserve(t.Context(), place); !left || !errors.Is(err, tailscale.ErrChanged) {
		t.Errorf("forwarded: %v %v", left, err)
	}
}

func TestServeAndUnserve(t *testing.T) {
	fake := tailscaletest.New(t)
	p := fake.Program()
	for i, want := range []bool{true, false} {
		if made, err := p.Serve(t.Context(), place); made != want || err != nil || fake.At("7443") != "http://127.0.0.1:7171" {
			t.Fatalf("%d: %v %v %q", i, made, err, fake.At("7443"))
		}
	}
	for range 2 {
		if left, err := p.Unserve(t.Context(), place); left || err != nil || fake.At("7443") != "" {
			t.Fatalf("%v %v", left, err)
		}
	}
	want := []string{"serve --bg --yes --https=7443 http://127.0.0.1:7171", "serve --yes --https=7443 off"}
	if got := fake.Changes(); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// Nothing of what the program says gets into an error: it can have a link that signs a machine in.
func TestWhenItDoesNotDoIt(t *testing.T) {
	for behaviour, want := range map[string]error{"deny": tailscale.ErrDenied, "idle": tailscale.ErrUnclear, "hang": context.DeadlineExceeded} {
		fake := tailscaletest.New(t)
		fake.Write(behaviour, "")
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		made, err := fake.Program().Serve(ctx, place)
		cancel()
		if made || !errors.Is(err, want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v %v", behaviour, made, err)
		}
	}
	fake := tailscaletest.New(t)
	fake.Write("at-7443", "http://127.0.0.1:7171")
	fake.Write("deny", "")
	if _, err := fake.Program().Unserve(t.Context(), place); !errors.Is(err, tailscale.ErrDenied) || fake.At("7443") == "" {
		t.Errorf("%v", err)
	}
}

func TestOrigin(t *testing.T) {
	for port, want := range map[int]string{443: "https://" + name, 7443: "https://" + name + ":7443"} {
		if got := (tailscale.Place{Name: name, Port: port}).Origin(); got != want {
			t.Errorf("%s", got)
		}
	}
}

// On a Mac the program can be the app itself. One that hangs is ended with what it started, and one that talks
// without an end is not kept whole.
func TestHowTheProgramIsRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tailscale")
	program := &tailscale.Program{Find: func() (string, error) { return path, nil }}
	script := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\ncd "+dir+"\n"+text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	script(`[ "$TAILSCALE_BE_CLI" = 1 ] && echo '{}' || exit 1`)
	if _, err := program.Look(t.Context(), place); err != nil {
		t.Errorf("%v", err)
	}
	script(`echo '{}'; head -c 5000000 /dev/zero | tr '\0' ' '`)
	if _, err := program.Look(t.Context(), place); !errors.Is(err, tailscale.ErrUnclear) {
		t.Errorf("too long an answer: %v", err)
	}
	script("(sleep 1; echo alive >late) & sleep 60")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := program.Look(ctx, place); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "late")); err == nil {
		t.Error("what it started goes on")
	}
}

// Whether an address leads to this SessionBay decides whether it is open, so another machine's port does not count.
func TestWhatLeadsHere(t *testing.T) {
	web := func(port, to string) string {
		return `"Web":{"` + tailscaletest.Name + `:` + port + `":{"Handlers":{"/":{"Proxy":"` + to + `"}}}}`
	}
	for name, c := range map[string]struct {
		config        string
		reaches, here bool
		openAt        []int
	}{
		"nothing":              {`{}`, false, false, nil},
		"ours":                 {`{"TCP":{"7443":{"HTTPS":true}},` + web("7443", "http://127.0.0.1:7171") + `}`, true, true, nil},
		"only at a path":       {`{"TCP":{"7443":{"HTTPS":true}},"Web":{"` + tailscaletest.Name + `:7443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"},"/x":{"Proxy":"http://127.0.0.1:7171"}}}}}`, false, true, nil},
		"plain":                {`{"TCP":{"7443":{"TCPForward":"127.0.0.1:7171"}}}`, true, true, nil},
		"open at two":          {`{"TCP":{"443":{"TCPForward":"127.0.0.1:7171"},"8443":{"TCPForward":"127.0.0.1:7171"}},"AllowFunnel":{"` + tailscaletest.Name + `:8443":true,"` + tailscaletest.Name + `:443":true}}`, false, false, []int{443, 8443}},
		"another machine":      {`{"TCP":{"7443":{"HTTPS":true}},` + web("7443", "http://192.0.2.7:7171") + `}`, false, false, nil},
		"another machine, TCP": {`{"TCP":{"7443":{"TCPForward":"192.0.2.7:7171"}}}`, false, false, nil},
		"another program":      {`{"TCP":{"7443":{"HTTPS":true}},` + web("7443", "http://127.0.0.1:7172") + `}`, false, false, nil},
		"at another port":      {`{"TCP":{"443":{"HTTPS":true}},` + web("443", "http://localhost:7171") + `}`, false, false, nil},
		"open at another port": {`{"TCP":{"443":{"HTTPS":true}},` + web("443", "http://localhost:7171") + `,"AllowFunnel":{"` + tailscaletest.Name + `:443":true}}`, false, false, []int{443}},
		"another program open": {`{"TCP":{"443":{"HTTPS":true}},` + web("443", "http://localhost:3000") + `,"AllowFunnel":{"` + tailscaletest.Name + `:443":true}}`, false, false, nil},
		"in a terminal":        {`{"Foreground":{"x":{"TCP":{"8443":{"TCPForward":"127.0.0.1:7171"}},"AllowFunnel":{"` + tailscaletest.Name + `:8443":true}}}}`, false, false, []int{8443}},
	} {
		fake := tailscaletest.New(t)
		fake.Write("serve", c.config)
		got, err := fake.Program().View(t.Context(), place)
		if err != nil || got.Reaches != c.reaches || got.LeadsHere != c.here || !slices.Equal(got.OpenAt, c.openAt) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// The daemon does not leave its port while anything leads to it.
func TestLeadingTo(t *testing.T) {
	const web = `"Web":{"` + tailscaletest.Name + `:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"},"/x":{"Proxy":"http://localhost:7171"}}},"old.example.com:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7171"}}}}`
	for config, want := range map[string][]int{
		`null`: nil,
		`{"TCP":{"8443":{"HTTPS":true},"443":{"HTTPS":true}},` + web + `}`:                                                                       {8443},
		`{"TCP":{"9000":{"TCPForward":"127.0.0.1:7171"},"9001":{"TCPForward":"127.0.0.1:7172"}}}`:                                                {9000},
		`{"Foreground":{"x":{"TCP":{"8443":{"HTTPS":true}},` + web + `}}}`:                                                                       {8443},
		`{"Services":{"svc:x":{"TCP":{"443":{"HTTPS":true}},"Web":{"x.example.com:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7171"}}}}}}}`: {443},
		`{"Web":{"` + tailscaletest.Name + `:1":{"Handlers":{"/":{"Proxy":"7171"}}},"` + tailscaletest.Name + `:2":{"Handlers":{"/":{"Proxy":"localhost:7171"}}},"` + tailscaletest.Name + `:3":{"Handlers":{"/":{"Text":"7171"}}}}}`: {1, 2},
	} {
		fake := tailscaletest.New(t)
		fake.Write("serve", config)
		if got, err := fake.Program().LeadingTo(t.Context(), "7171"); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", config, got, err)
		}
	}
	// Without the name of the machine every entry counts.
	fake := tailscaletest.New(t)
	fake.Write("serve", `{`+web+`}`)
	fake.Write("status", "{")
	if got, err := fake.Program().LeadingTo(t.Context(), "7171"); err != nil || !slices.Equal(got, []int{443, 8443}) {
		t.Errorf("%v %v", got, err)
	}
}

// What is of a former name is neither ours to take away nor open to anybody.
func TestAnEntryOfAFormerName(t *testing.T) {
	fake := tailscaletest.New(t)
	if _, err := fake.Program().Serve(t.Context(), place); err != nil {
		t.Fatal(err)
	}
	fake.Write("public-7443", "")
	fake.Rename("new.example.com")
	before := len(fake.Changes())
	if _, err := fake.Program().Unserve(t.Context(), place); !errors.Is(err, tailscale.ErrOtherName) || len(fake.Changes()) != before {
		t.Errorf("%v %q", err, fake.Changes())
	}
	if got, err := fake.Program().View(t.Context(), tailscale.Place{Name: "new.example.com", Port: 443, To: place.To}); err != nil || len(got.OpenAt) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}
