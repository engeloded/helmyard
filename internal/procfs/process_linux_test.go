package procfs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseStatWithAnOddName(t *testing.T) {
	raw := []byte("42 (a) b) S 7 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 998877 0")
	got, err := parseStat(42, raw)
	if err != nil || got.Parent != 7 || got.Start != 998877 || got.Ended {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := parseStat(42, []byte("42 (x) S 7")); err == nil {
		t.Fatal("accepted a short record")
	}
	late := []byte("42 (x) S 7 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 9223372036854775808 0")
	if _, err := parseStat(42, late); err == nil {
		t.Fatal("accepted a start that no time holds")
	}
}

func TestEndFindsADetachedProcessAndKillsAStubbornOne(t *testing.T) {
	value := t.Name() + time.Now().String()
	// The first shell ends at once, so its child has no parent that leads to it.
	start(t, "PROCFS_TEST="+value, "sh", "-c", `setsid sh -c 'trap "" TERM; while :; do sleep 1; done' &`)
	find := func() ([]Process, error) {
		all, err := WithEnv("PROCFS_TEST", value)
		if err != nil {
			return nil, err
		}
		return StillAlive(all)
	}
	waitFor(t, "the detached process", func() bool { found, err := find(); return err == nil && len(found) > 0 })
	if err := End(context.Background(), 200*time.Millisecond, find); err != nil {
		t.Fatal(err)
	}
	if left, err := find(); err != nil || len(left) != 0 {
		t.Fatalf("left %v, %v", left, err)
	}
}

func TestWithEnvMatchesTheWholeValue(t *testing.T) {
	cmd := start(t, "PROCFS_TEST2=abc-1", "sleep", "60")
	has := func(value string) bool {
		all, err := WithEnv("PROCFS_TEST2", value)
		return err == nil && slices.ContainsFunc(all, func(p Process) bool { return p.PID == cmd.Process.Pid })
	}
	waitFor(t, "its environment", func() bool { return has("abc-1") })
	if has("abc") {
		t.Fatal("matched part of a value")
	}
}

// On macOS a search finds a hidden process only by its parent, and that goes first.
func TestEndKeepsToAProcessThatTheSearchLost(t *testing.T) {
	cmd := start(t, "A=1", "sh", "-c", `sh -c 'trap "" TERM; while :; do sleep 1; done' & wait`)
	parent := cmd.Process.Pid
	var tree []Process
	waitFor(t, "the child", func() bool {
		var err error
		tree, err = Tree(parent)
		return err == nil && len(tree) == 3 // with its sleep, so the trap is set
	})
	find := func() ([]Process, error) {
		if alive, err := tree[0].Alive(); err != nil || !alive {
			return nil, err
		}
		return Tree(parent)
	}
	if err := End(context.Background(), 200*time.Millisecond, find); err != nil {
		t.Fatal(err)
	}
	if left, err := StillAlive(tree); err != nil || len(left) != 0 {
		t.Fatalf("left %v, %v", left, err)
	}
}

// linuxKin is a Kin that sees what macOS would show, here by way of /proc: only the agent's
// environment.
func linuxKin(t *testing.T, agent int) *Kin {
	k := NewKin("RUN", filepath.Join(t.TempDir(), "kin.json"))
	k.boot = "abc"
	k.classify = func(pid int, _, _ string) (marked, hidden bool) { return pid == agent, pid != agent }
	k.snapshot = func() ([]member, error) {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return nil, err
		}
		var all []member
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
			if err != nil {
				continue
			}
			stat, err := parseStat(pid, raw)
			if err != nil {
				return nil, err
			}
			session, _ := strconv.Atoi(strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))[3])
			all = append(all, member{Stat: stat, session: session})
		}
		return all, nil
	}
	return k
}

func TestAScriptThatOutlivesItsShellIsStillOfTheRun(t *testing.T) {
	// The agent's shell leads a session, leaves a script behind and ends.
	cmd := start(t, "A=1", "sh", "-c", `setsid sh -c 'nohup sh -c "while :; do sleep 1; done" >/dev/null 2>&1 & sleep 0.5'; sleep 60`)
	agent := cmd.Process.Pid
	bystander := start(t, "A=1", "sleep", "60").Process.Pid
	var script Process
	k := linuxKin(t, agent)
	waitFor(t, "the script", func() bool {
		tree, err := Tree(agent)
		if err == nil && len(tree) >= 4 {
			if err := k.Follow("run", agent); err != nil {
				t.Fatal(err)
			}
			for _, p := range tree[2:] {
				if kids, err := ReadChildren(p.PID); err == nil && len(kids) > 0 {
					script = p
				}
			}
		}
		return script.PID != 0
	})
	waitFor(t, "the end of its shell", func() bool {
		tree, err := Tree(agent)
		return err == nil && !slices.Contains(tree, script)
	})
	if err := k.Save(); err != nil {
		t.Fatal(err)
	}
	next := linuxKin(t, agent) // of the next daemon
	next.file = k.file
	next.load()
	find := func() ([]Process, error) { return next.Of("run") }
	if found, err := find(); err != nil || !slices.Contains(found, script) {
		t.Fatalf("%v, %v without the script %v", found, err, script)
	}
	if err := End(context.Background(), time.Second, find); err != nil {
		t.Fatal(err)
	}
	if alive, err := script.Alive(); err != nil || alive {
		t.Fatalf("the script lives: %v, %v", alive, err)
	}
	if stat, err := ReadStat(bystander); err != nil || stat.Ended {
		t.Fatalf("a bystander was ended: %+v, %v", stat, err)
	}
	next.Forget("run")
	if found, err := find(); err != nil || len(found) != 0 {
		t.Fatalf("%v, %v", found, err)
	}
}
