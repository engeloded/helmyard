package service

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func agent(env map[string]string) Agent {
	return Agent{Program: "/Users/a b/.local/bin/sessionbay", Log: "/Users/a b/data/daemon.log", Env: env}
}

func TestLaunchAgent(t *testing.T) {
	env := map[string]string{"PATH": "/opt/homebrew/bin:/usr/bin", "XDG_DATA_HOME": `/a <b>&"c'`}
	plist, err := LaunchAgent(agent(env))
	if err != nil {
		t.Fatal(err)
	}
	d := xml.NewDecoder(strings.NewReader(string(plist)))
	for {
		if _, err := d.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("no XML: %v\n%s", err, plist)
		}
	}
	text := strings.Join(strings.Fields(string(plist)), "")
	for _, part := range []string{
		"<key>Label</key><string>local.sessionbay</string>",
		"<string>/bin/sh</string><string>-c</string><string>exportSESSIONBAY_ASK_LOGIN=1;exec&#34;$0&#34;serve--launchd</string><string>/Users/ab/.local/bin/sessionbay</string>",
		"<key>RunAtLoad</key><true/>",
		"<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>",
		"<key>AbandonProcessGroup</key><true/>",
		"<key>ExitTimeOut</key><integer>90</integer>",
		"<key>ProcessType</key><string>Interactive</string>",
		"<key>NumberOfFiles</key><integer>",
		"<key>StandardOutPath</key><string>/Users/ab/data/daemon.log</string>",
		"<key>StandardErrorPath</key><string>/Users/ab/data/daemon.log</string>",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("no %s in\n%s", part, plist)
		}
	}
	got := Environment(plist)
	if len(got) != 2 || got["PATH"] != env["PATH"] || got["XDG_DATA_HOME"] != env["XDG_DATA_HOME"] {
		t.Errorf("read back: %q", got)
	}
	if got := Environment([]byte("<?xml version=\"1.0\"?><plist><dict></dict></plist>")); len(got) != 0 {
		t.Errorf("read back of none: %q", got)
	}
	if _, err := LaunchAgent(agent(map[string]string{"A": "b\x00"})); err == nil {
		t.Error("a zero byte was taken")
	}
}

// job is a fake launchctl with one job.
type job struct {
	fake
	loaded    bool
	lingering int // prints that still show the job after its bootout
	refuses   int // bootstraps that fail
}

func (j *job) run(ctx context.Context, name string, args ...string) (string, error) {
	out, err := j.fake.run(ctx, name, args...)
	switch args[0] {
	case "print":
		if args[1] == "gui/501" {
			return out, err
		}
		if !j.loaded && j.lingering == 0 {
			return "Could not find service", errors.New("exit status 113")
		}
		if !j.loaded {
			j.lingering--
		}
		return "local.sessionbay = {\n\tstate = running\n\tpid = 77\n}\n", nil
	case "bootstrap":
		if j.refuses > 0 {
			j.refuses--
			return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
		}
		j.loaded = true
	case "bootout":
		j.loaded = false
	}
	return out, err
}

func launchd(j *job) Launchd { return Launchd{Run: j.run, UID: 501, Pause: 1} }

func TestLoadReplacesALoadedJob(t *testing.T) {
	j := &job{loaded: true, lingering: 2, refuses: 2}
	if err := launchd(j).Load(context.Background(), "/p.plist"); err != nil {
		t.Fatal(err)
	}
	calls := slices.DeleteFunc(slices.Clone(j.calls), func(c string) bool { return strings.HasPrefix(c, "launchctl print") })
	want := []string{
		"launchctl bootout gui/501/local.sessionbay", "launchctl enable gui/501/local.sessionbay",
		"launchctl bootstrap gui/501 /p.plist", "launchctl bootstrap gui/501 /p.plist", "launchctl bootstrap gui/501 /p.plist",
	}
	if !slices.Equal(calls, want) || !j.loaded {
		t.Errorf("calls: %q", calls)
	}
}

func TestLoadGivesUp(t *testing.T) {
	j := &job{refuses: 1000}
	if err := launchd(j).Load(context.Background(), "/p.plist"); err == nil || !strings.Contains(err.Error(), "Input/output") {
		t.Errorf("err: %v", err)
	}
}

func TestUnloadAndStatus(t *testing.T) {
	j := &job{}
	l := launchd(j)
	ctx := context.Background()
	if err := l.Unload(ctx); err != nil || l.PID(ctx) != 0 {
		t.Errorf("nothing loaded: %v", err)
	}
	if slices.Contains(j.calls, "launchctl bootout gui/501/local.sessionbay") {
		t.Error("boots out what is not there")
	}
	j.loaded = true
	if l.PID(ctx) != 77 || !l.Loaded(ctx) {
		t.Error("not seen as running")
	}
	if err := l.Unload(ctx); err != nil || j.loaded {
		t.Errorf("unload: %v", err)
	}
	if err := l.Reachable(ctx); err != nil {
		t.Error(err)
	}
	j.fails = map[string]bool{"launchctl print gui/501": true}
	if l.Reachable(ctx) == nil {
		t.Error("no desktop session is taken")
	}
}

func TestTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Tail(path, 2); got != "b\nc\n" {
		t.Errorf("tail: %q", got)
	}
	if got := Tail(path+"x", 2); !strings.Contains(got, "no such file") {
		t.Errorf("missing: %q", got)
	}
}

func TestReloadDoesNotChangeLaunchdEnablement(t *testing.T) {
	j := &job{loaded: true}
	if err := launchd(j).Reload(t.Context(), "/p.plist"); err != nil {
		t.Fatal(err)
	}
	calls := slices.DeleteFunc(slices.Clone(j.calls), func(c string) bool { return strings.HasPrefix(c, "launchctl print") })
	want := []string{"launchctl bootout gui/501/local.sessionbay", "launchctl bootstrap gui/501 /p.plist"}
	if !slices.Equal(calls, want) || !j.loaded {
		t.Fatalf("reload changed enablement: %v", calls)
	}
}

func TestLaunchdExplicitDisablement(t *testing.T) {
	for _, state := range []string{"disabled", "true", "enabled", "false"} {
		run := func(_ context.Context, name string, args ...string) (string, error) {
			if name != "launchctl" || !slices.Equal(args, []string{"print-disabled", "gui/501"}) {
				t.Fatalf("unexpected launchctl call: %s %v", name, args)
			}
			return "disabled services = {\n\t\"local.sessionbay.other\" => disabled\n\t\"local.sessionbay.editor\" => " + state + "\n}", nil
		}
		l := Launchd{Run: run, UID: 501, Label: "local.sessionbay.editor"}
		if disabled, err := l.Disabled(t.Context()); err != nil || disabled != (state == "disabled" || state == "true") {
			t.Errorf("%s: disabled=%t, error=%v", state, disabled, err)
		}
	}
}
