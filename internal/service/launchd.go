package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// macOS: the daemon is a LaunchAgent of the user's desktop session, where the keychain that
// holds the agents' logins is open. It starts when the user logs in.
const (
	// Label is the daemon's job.
	Label = "local.sessionbay"
	// AgentFile is the name of its property list in ~/Library/LaunchAgents.
	AgentFile = Label + ".plist"
	// LaunchdRestart is the command that restarts the daemon, for hints.
	LaunchdRestart = "launchctl kickstart -k gui/$(id -u)/" + Label
	// SystemdStart is the command that starts it on Linux.
	SystemdStart = "systemctl --user start sessionbay"

	// maxFiles replaces launchd's limit of 256 open files, which the agents would inherit.
	maxFiles = 10240
	// exitTimeout is how long the daemon has to end before it is killed.
	exitTimeout = 90 * time.Second
	pause       = 200 * time.Millisecond
	// restartRefusal is how long launchctl has to refuse a restart of the daemon by itself.
	restartRefusal = 500 * time.Millisecond
	// loadTries is how often a bootstrap is tried: launchd refuses one for a moment after
	// the same job was booted out.
	loadTries = 25
)

// Agent is what the property list of the daemon says.
type Agent struct {
	// Shell is the login shell that runs Program.
	Shell, Program, Log string
	Env                 map[string]string
}

// LaunchAgent is the property list. AbandonProcessGroup keeps launchd from killing what is left
// of the daemon's process group when the daemon ends: the tmux server must live on. KeepAlive
// restarts a daemon that failed, and "serve --launchd" ends well where a restart is of no use.
func LaunchAgent(a Agent) ([]byte, error) {
	return Job{
		Label: Label, By: "sessionbay install", Args: []string{a.Shell, "-lc", `exec "$0" serve --launchd`, a.Program},
		Log: a.Log, Env: a.Env, KeepGroup: true, ExitTimeout: exitTimeout,
	}.Plist()
}

// Job is a service of the user under launchd.
type Job struct {
	Label string
	// By is the command that writes the property list and replaces it.
	By   string
	Args []string
	Log  string
	Env  map[string]string
	// KeepGroup leaves what the job started alive when it ends.
	KeepGroup   bool
	ExitTimeout time.Duration
}

// Mark is the line of a property list by which its writer knows it again.
func Mark(by string) string { return "<!-- Written by " + by + ", which replaces it. -->" }

// Plist is the job's property list. launchd starts the job at login, and again when it failed.
func (j Job) Plist() ([]byte, error) {
	var bad error
	text := func(s string) string {
		if strings.ContainsAny(s, "\r\n\x00") {
			bad = fmt.Errorf("service: %q holds a line break or a zero byte", s)
		}
		var out bytes.Buffer
		_ = xml.EscapeText(&out, []byte(s)) // a buffer takes everything
		return out.String()
	}
	var env strings.Builder
	for _, name := range slices.Sorted(maps.Keys(j.Env)) {
		fmt.Fprintf(&env, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", text(name), text(j.Env[name]))
	}
	var args strings.Builder
	for _, arg := range j.Args {
		fmt.Fprintf(&args, "\t\t<string>%s</string>\n", text(arg))
	}
	out := fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
%s
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
%s	</array>
	<key>EnvironmentVariables</key>
	<dict>
%s	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>AbandonProcessGroup</key>
	<%t/>
	<key>ExitTimeOut</key>
	<integer>%d</integer>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>SoftResourceLimits</key>
	<dict>
		<key>NumberOfFiles</key>
		<integer>%d</integer>
	</dict>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, Mark(j.By), text(j.Label), args.String(), env.String(),
		j.KeepGroup, int(j.ExitTimeout/time.Second), maxFiles, text(j.Log), text(j.Log))
	return out, bad
}

// PlistEnvironment are the EnvironmentVariables of a property list of a Job.
func PlistEnvironment(plist []byte) map[string]string {
	env := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(plist))
	var key, name string
	within := false
	for {
		token, err := d.Token()
		if err != nil {
			return env
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				within = key == "EnvironmentVariables"
				key = ""
			case "key", "string":
				var value string
				if d.DecodeElement(&value, &t) != nil {
					return env
				}
				switch {
				case t.Name.Local == "key" && within:
					name = value
				case t.Name.Local == "key":
					key = value
				case within:
					env[name] = value
				}
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				within = false
			}
		}
	}
}

// Launchd is the user's launchd.
type Launchd struct {
	Run Runner
	UID int
	// Label is the job's; "" is the daemon's.
	Label string
	// Pause is between two looks at a job that is ending or starting; zero is the usual.
	Pause time.Duration
}

func (l Launchd) domain() string { return "gui/" + strconv.Itoa(l.UID) }
func (l Launchd) target() string { return l.domain() + "/" + cmp.Or(l.Label, Label) }

func (l Launchd) launchctl(ctx context.Context, args ...string) error {
	return Manager{Run: l.Run}.do(ctx, "launchctl", args...)
}

// Reachable is nil when the user has a desktop session that takes jobs.
func (l Launchd) Reachable(ctx context.Context) error {
	if err := l.launchctl(ctx, "print", l.domain()); err != nil {
		return errors.New("launchd has no desktop session of this user (" + l.domain() + ")")
	}
	return nil
}

func (l Launchd) print(ctx context.Context) (string, bool) {
	out, err := l.Run(ctx, "launchctl", "print", l.target())
	return out, err == nil
}

// Loaded reports whether launchd has the job.
func (l Launchd) Loaded(ctx context.Context) bool {
	_, ok := l.print(ctx)
	return ok
}

// PID is the job's process, or 0 where the job does not run.
func (l Launchd) PID(ctx context.Context) int {
	out, ok := l.print(ctx)
	if !ok {
		return 0
	}
	for line := range strings.Lines(out) {
		if value, found := strings.CutPrefix(strings.TrimSpace(line), "pid = "); found {
			pid, _ := strconv.Atoi(value)
			return pid
		}
	}
	return 0
}

func (l Launchd) wait(ctx context.Context) error {
	d := l.Pause
	if d == 0 {
		d = pause
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Unload stops the job and takes the job from launchd, and waits until that is done.
func (l Launchd) Unload(ctx context.Context) error {
	if !l.Loaded(ctx) {
		return nil
	}
	out := l.launchctl(ctx, "bootout", l.target())
	for range int((exitTimeout + 10*time.Second) / pause) {
		if !l.Loaded(ctx) {
			return nil
		}
		if err := l.wait(ctx); err != nil {
			return err
		}
	}
	return errors.Join(errors.New("launchd does not let go of "+l.target()), out)
}

// Load makes launchd read the property list and start the job, also in place of one that
// is loaded. It starts it at each login from now on.
func (l Launchd) Load(ctx context.Context, plist string) error {
	return l.load(ctx, plist, true)
}

// Reload replaces a loaded job without changing launchd's enablement.
func (l Launchd) Reload(ctx context.Context, plist string) error {
	return l.load(ctx, plist, false)
}

// Disabled reports whether launchd has an explicit disabled override for the job.
func (l Launchd) Disabled(ctx context.Context) (bool, error) {
	out, err := l.Run(ctx, "launchctl", "print-disabled", l.domain())
	if err != nil {
		return false, fmt.Errorf("read launchd job enablement: %w", err)
	}
	label := strconv.Quote(cmp.Or(l.Label, Label))
	for line := range strings.Lines(out) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), label); ok {
			value = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "=>"))
			return value == "disabled" || value == "true", nil
		}
	}
	return false, nil
}

func (l Launchd) load(ctx context.Context, plist string, enable bool) error {
	if err := l.Unload(ctx); err != nil {
		return err
	}
	if enable {
		if err := l.launchctl(ctx, "enable", l.target()); err != nil {
			return err
		}
	}
	var err error
	for range loadTries {
		if err = l.launchctl(ctx, "bootstrap", l.domain(), plist); err == nil {
			return nil
		}
		if waited := l.wait(ctx); waited != nil {
			return waited
		}
	}
	return err
}

// restartSelf has launchd restart the job that this process is. launchctl returns only once the old
// process is gone, for which that must not wait: so what it says counts for a moment only, and is
// logged after that. It outlives the daemon, whose process group launchd leaves alone.
func (l Launchd) restartSelf(ctx context.Context) error {
	done := make(chan error, 1)
	go func() {
		err := l.launchctl(context.WithoutCancel(ctx), "kickstart", "-k", l.target())
		if err != nil {
			log.Printf("service: restart: %v", err)
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(restartRefusal):
		return nil
	}
}

// Tail are the last lines of a log.
func Tail(path string, lines int) string {
	const most = 64 << 10
	f, err := os.Open(path)
	if err != nil {
		return err.Error() + "\n"
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > most {
		if _, err := f.Seek(-most, io.SeekEnd); err != nil {
			return err.Error() + "\n"
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return err.Error() + "\n"
	}
	all := slices.Collect(strings.Lines(string(raw)))
	return strings.Join(all[max(0, len(all)-lines):], "")
}
