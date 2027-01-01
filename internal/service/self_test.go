package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestOnlyTheServiceRestartsItself(t *testing.T) {
	for name, c := range map[string]struct {
		main string
		err  error
		ok   bool
	}{"the service": {"42\n", nil, true}, "by hand": {"0\n", nil, false}, "beside a service": {"41\n", nil, false}, "no systemd": {"", errors.New("x"), false}} {
		var asked []string
		self := Self{PID: 42, Manager: Manager{Run: func(_ context.Context, name string, args ...string) (string, error) {
			asked = append(asked, strings.Join(append([]string{name}, args...), " "))
			return c.main, c.err
		}}}
		if err := self.Supervised(context.Background()); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
		if err := self.Restart(context.Background()); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
		if got := slices.Contains(asked, "systemctl --user restart --no-block --job-mode=fail sessionbay.service"); got != c.ok {
			t.Errorf("%s: asked %q", name, asked)
		}
	}
}

func TestLaunchdRestartsOnlyItsOwnDaemon(t *testing.T) {
	const restart = "launchctl kickstart -k gui/501/local.sessionbay"
	for name, c := range map[string]struct {
		pid           int
		loaded, fails bool
		ok            bool
	}{"the service": {77, true, false, true}, "by hand": {42, true, false, false}, "nothing loaded": {77, false, false, false}, "refused": {77, true, true, false}} {
		j := &job{loaded: c.loaded}
		j.fails = map[string]bool{restart: c.fails}
		l := launchd(j)
		self := Self{PID: c.pid, Launchd: &l}
		if err := self.Restart(context.Background()); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
		if got := slices.Contains(j.calls, restart); got != (c.ok || c.fails) {
			t.Errorf("%s: %q", name, j.calls)
		}
	}
}

// launchctl waits for the end of the daemon, which in turn ends only once its requests are answered.
func TestARestartDoesNotWaitForItsOwnEnd(t *testing.T) {
	end, ended := make(chan struct{}), make(chan struct{})
	self := Self{PID: 7, Launchd: &Launchd{UID: 501, Run: func(ctx context.Context, _ string, args ...string) (string, error) {
		if args[0] == "print" {
			return "pid = 7\n", nil
		}
		defer close(ended)
		<-end
		return "", ctx.Err()
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	if err := self.Restart(ctx); err != nil {
		t.Error(err)
	}
	cancel() // the request is over
	close(end)
	<-ended
}
