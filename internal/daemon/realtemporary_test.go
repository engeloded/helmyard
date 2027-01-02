//go:build realagents

// TestRealTemporary costs about seven short turns of Claude and five of Codex, and takes some
// five minutes. The head of realagents_test.go says how to run it.
package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	slowScript = "slow.sh" // NAME SECONDS: tells in files when it starts and ends
	// realIdle stands for the 10 minutes.
	realIdle = 5 * time.Second
	// claudeNotice is longer than Claude waits before it says that it is idle. Only then does a turn
	// count as finished, so what has to keep a session must last longer.
	claudeNotice = 90
)

// temporary starts a session as an agent would, with the command line.
func (r *realHooks) temporary(t *testing.T, model, permissions, prompt string) *realHooks {
	t.Helper()
	one := *r
	one.rig = &rig{t: t, dir: r.dir, opts: r.opts}
	out := one.cli("launch", "--temporary", "--agent", "real", "--model", model, "--permissions", permissions, "--", prompt)
	id, _, _ := strings.Cut(out, "\n")
	one.row = one.now(id)
	return &one
}

func (r *realHooks) cli(args ...string) string {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.dir, "sessionbay"), args...)
	cmd.Dir = filepath.Join(r.dir, "work")
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "SESSIONBAY_DATA_DIR=" + r.opts.DataDir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("sessionbay %s: %v: %s", args[0], err, out)
	}
	return string(out)
}

func (r *realHooks) now(id string) store.Session {
	r.t.Helper()
	row, err := r.d.Store().GetSession(id)
	r.check(err)
	return row
}

func (r *realHooks) did(file string) bool {
	_, err := os.Stat(filepath.Join(r.dir, "work", file))
	return err == nil
}

// staysUntil waits, and fails if the session is stopped before that.
func (r *realHooks) staysUntil(what string, ok func() bool) {
	r.t.Helper()
	start := time.Now()
	r.await(what, func() bool {
		done := ok() // first, since the session may be stopped right after it
		if state := r.now(r.row.ID).State; !done && state != store.StateRunning {
			r.t.Fatalf("it is %s after %s, before %s", state, time.Since(start).Round(time.Second), what)
		}
		return done
	})
	r.t.Logf("it stayed %s, until %s", time.Since(start).Round(time.Second), what)
}

func (r *realHooks) staysFor(d time.Duration) {
	r.t.Helper()
	until := time.Now().Add(d)
	r.staysUntil(d.String()+" passed", func() bool { return time.Now().After(until) })
}

func (r *realHooks) isStopped() {
	r.t.Helper()
	start := time.Now()
	r.await("the stop", func() bool { return r.now(r.row.ID).State == store.StateDead })
	r.t.Logf("it was stopped %s later", time.Since(start).Round(time.Second))
	signals, _, err := r.d.Store().Signals(context.Background(), store.SignalFilter{Limit: 100})
	r.check(err)
	if !slices.ContainsFunc(signals, func(s store.Signal) bool { return s.SessionID == r.row.ID && s.Reason == "temporary_done" }) {
		r.t.Errorf("not for being done: %+v", signals)
	}
}

func (r *realHooks) finished() bool { return r.asks(marker.Message) }

func TestRealTemporary(t *testing.T) {
	every, idle := temporaryEvery, temporaryIdle
	t.Cleanup(func() { temporaryEvery, temporaryIdle = every, idle })
	temporaryEvery, temporaryIdle = time.Second, realIdle

	setup := func(t *testing.T, kind store.Harness) (*realHooks, string) {
		r, model := realDaemon(t, kind)
		r.check(os.WriteFile(filepath.Join(r.dir, "work", slowScript),
			[]byte("#!/bin/sh\ntouch \"$1.began\"\nsleep \"$2\"\ntouch \"$1.ended\"\n"), 0o700))
		return r, model
	}
	doneAndBack := func(r *realHooks) {
		r.isStopped()
		before := r.now(r.row.ID)
		r.cli("resume", r.row.ID)
		r.row = r.now(r.row.ID)
		if r.row.Temporary || r.row.State != store.StateRunning || before.ConversationID == "" || r.row.ConversationID != before.ConversationID {
			r.t.Fatalf("resumed as %s of %q, was %q; temporary %v", r.row.State, r.row.ConversationID, before.ConversationID, r.row.Temporary)
		}
		time.Sleep(5 * time.Second) // it draws
		r.keys("-l", "Which word did you reply with before? Reply with only that word, in capitals.")
		time.Sleep(time.Second)
		r.keys("Enter")
		r.staysUntil("it remembers", func() bool {
			return strings.Contains(r.tmux("capture-pane", "-p", "-t", "="+r.row.TmuxSession+":"), "PINEAPPLE")
		})
		r.staysUntil("the end of that turn", r.finished)
		r.staysFor(4 * realIdle)
	}
	const word = "Reply with only this word: pineapple"

	t.Run("claude", func(t *testing.T) {
		r, model := setup(t, store.HarnessClaude)
		for name, tc := range map[string]struct {
			prompt string
			check  func(r *realHooks)
		}{
			"done, and resumed": {word, doneAndBack},
			"a turn": {fmt.Sprintf("Run this exact command with the Bash tool, in the foreground, with a timeout of 5 minutes: "+
				"./slow.sh turn %d . When it has ended reply with only: ok", claudeNotice), func(r *realHooks) {
				r.staysUntil("the start of the command", func() bool { return r.did("turn.began") })
				r.staysUntil("the end of the command", func() bool { return r.did("turn.ended") })
				r.isStopped()
			}},
			"a question": {"Use the AskUserQuestion tool once to ask me whether I prefer tea or coffee. After my answer reply with only: ok",
				func(r *realHooks) {
					r.staysUntil("the question", func() bool { return r.asks(marker.Question) })
					r.staysFor(claudeNotice * time.Second)
					r.keys("Enter")
					r.isStopped()
				}},
			"a permission": {"Run this exact command with the Bash tool: touch made-by-test . Then reply with only: ok", func(r *realHooks) {
				r.staysUntil("the dialog", func() bool { return r.asks(marker.Dialog) })
				r.staysFor(claudeNotice * time.Second)
				r.keys("Enter")
				r.isStopped()
			}},
			"a background command": {fmt.Sprintf("Run this exact command with the Bash tool, with run_in_background set to true: "+
				"./slow.sh behind %d . Do not wait for it: end your turn at once and reply with only: ok", claudeNotice+10), func(r *realHooks) {
				r.staysUntil("the start of the command", func() bool { return r.did("behind.began") })
				r.staysUntil("the end of the command", func() bool { return r.did("behind.ended") })
				r.isStopped()
			}},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				tc.check(r.temporary(t, model, "ask", tc.prompt))
			})
		}
	})
	t.Run("codex", func(t *testing.T) {
		r, model := setup(t, store.HarnessCodex)
		for name, tc := range map[string]struct {
			permissions, prompt string
			check               func(r *realHooks)
		}{
			"done, and resumed": {"ask", word, doneAndBack},
			"a turn": {"accept_edits", "Run ./slow.sh turn 40 and wait until it has ended. Then reply with only: ok", func(r *realHooks) {
				r.staysUntil("the start of the command", func() bool { return r.did("turn.began") })
				r.staysUntil("the end of the command", func() bool { return r.did("turn.ended") })
				r.isStopped()
			}},
			"a permission": {"ask", "Run the shell command `touch made-by-test` here. The sandbox is read-only, so " +
				"ask for approval to run it outside the sandbox. Then reply with only: ok", func(r *realHooks) {
				r.staysUntil("the dialog", func() bool { return r.asks(marker.Dialog) })
				r.staysFor(6 * realIdle)
				r.keys("y")
				r.isStopped()
			}},
			// What it starts in its first minute is taken for its servers.
			"a command left running": {"accept_edits", "First run ./slow.sh first 65 and wait until it has ended. Then run ./slow.sh left 60 in a " +
				"terminal session, without & or nohup, and leave it running: do not wait for it, end your turn at once and reply with only: ok",
				func(r *realHooks) {
					r.staysUntil("the end of the first command", func() bool { return r.did("first.ended") })
					r.staysUntil("the start of the second", func() bool { return r.did("left.began") })
					r.staysUntil("the end of its turn", r.finished)
					if r.did("left.ended") {
						r.t.Fatal("it waited for the command, so this shows nothing")
					}
					r.staysUntil("the end of the second", func() bool { return r.did("left.ended") })
					r.isStopped()
				}},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				tc.check(r.temporary(t, model, tc.permissions, tc.prompt))
			})
		}
	})
}
