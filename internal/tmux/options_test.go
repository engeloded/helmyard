package tmux

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// userConf is a tmux.conf of the test's own HOME, read as the server starts.
func userConf(t *testing.T, r *rig, lines string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", r.Dir())
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".tmux.conf"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pane starts a session as the daemon does.
func (r *rig) pane(name string) {
	r.t.Helper()
	if err := r.start(name, "r1"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) option(name, option string) string {
	r.t.Helper()
	return r.run("show-options", "-Av", "-t", exactPane(name), option)
}

func (r *rig) historyOf(name string) string {
	r.t.Helper()
	return r.run("display-message", "-p", "-t", exactPane(name), "#{history_limit}")
}

func TestOwnSessionsScrollWithoutAStatusLine(t *testing.T) {
	for _, conf := range []string{"", "set -g mouse off\nset -g status on\n"} {
		r := newRig(t)
		userConf(t, r, conf)
		r.pane("a")
		if mouse, status := r.option("a", "mouse"), r.option("a", "status"); mouse != "on" || status != "off" {
			t.Errorf("with %q: mouse %q, status %q", conf, mouse, status)
		}
	}
}

func TestAttachSetsUpASessionThatRanAlready(t *testing.T) {
	r := newRig(t)
	r.shell("old", "sleep 60")
	r.shell("other", "sleep 60")
	r.run("set-option", "-g", "mouse", "off") // on by default from tmux 3.8
	r.attach("old", 80, 24)
	r.until("old", "#{mouse} #{status}", "1 off")
	if got := r.option("other", "mouse"); got != "off" {
		t.Errorf("another session has mouse %q", got)
	}
}

func TestHistoryLimit(t *testing.T) {
	for _, c := range []struct {
		name, conf string
		want       int
	}{
		{"no tmux.conf", "", 50000},
		{"the user asks for less", "set -g history-limit 100\n", 50000},
		{"the user asks for more", "set -g history-limit 90000\n", 90000},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			userConf(t, r, c.conf)
			r.historyLimit = 50000
			r.pane("a")
			r.pane("b")
			for _, name := range []string{"a", "b"} {
				if got := r.historyOf(name); got != strconv.Itoa(c.want) {
					t.Errorf("%s keeps %s lines, want %d", name, got, c.want)
				}
			}
		})
	}
}

// A server that runs on over a restart of the daemon follows the setting as it is now.
func TestHistoryLimitOfARunningServer(t *testing.T) {
	r := newRig(t)
	userConf(t, r, "set -g history-limit 3000\n")
	r.historyLimit = 50000
	r.pane("a")
	for i, c := range []struct{ setting, want int }{{60000, 60000}, {4000, 4000}, {2000, 3000}} {
		r.historyLimit = c.setting
		name := "s" + strconv.Itoa(i)
		r.pane(name)
		if got := r.historyOf(name); got != strconv.Itoa(c.want) {
			t.Errorf("set to %d: %s lines, want %d", c.setting, got, c.want)
		}
	}
	if got := r.historyOf("a"); got != "50000" {
		t.Errorf("a session that ran already keeps %s lines", got)
	}
}

// A limit the user sets while the server runs, as by reloading their tmux.conf, is theirs.
func TestHistoryLimitRaisedWhileTheServerRuns(t *testing.T) {
	r := newRig(t)
	userConf(t, r, "set -g history-limit 3000\n")
	r.historyLimit = 50000
	r.pane("a")
	for i, c := range []struct{ user, setting, want int }{{90000, 50000, 90000}, {90000, 100000, 100000}, {90000, 4000, 90000}, {100, 50000, 50000}} {
		if i == 0 || c.user != 90000 {
			r.run("set-option", "-g", "history-limit", strconv.Itoa(c.user))
		}
		r.historyLimit = c.setting
		name := "s" + strconv.Itoa(i)
		r.pane(name)
		if got := r.historyOf(name); got != strconv.Itoa(c.want) {
			t.Errorf("user %d, setting %d: %s lines, want %d", c.user, c.setting, got, c.want)
		}
	}
}

// The limit that counts is the server's. A session with one of its own, which tmux takes for
// the current one, must not lend it to the sessions that follow the server's.
func TestHistoryLimitIsTheServersNotASessions(t *testing.T) {
	r := newRig(t)
	r.shell("inherits", "sleep 60")
	r.shell("own", "sleep 60")
	r.run("set-option", "-g", "history-limit", "50000")
	r.run("set-option", "-t", exactPane("own"), "history-limit", "2000")
	r.historyLimit = 60000
	r.pane("new")
	if got := r.option("inherits", "history-limit"); got != "50000" {
		t.Errorf("a session that followed the server keeps %s lines", got)
	}
}
