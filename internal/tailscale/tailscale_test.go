package tailscale_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/tailscale"
	"github.com/engeloded/helmyard/internal/tailscale/tailscaletest"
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
		if left, err := fake.Program().Unserve(t.Context(), place); !left || err != nil {
			t.Errorf("%s: left %v %v", config, left, err)
		}
		if done := fake.Changes(); len(done) != 0 {
			t.Errorf("%s: %q", config, done)
		}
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
