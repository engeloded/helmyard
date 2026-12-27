package procfs

import (
	"maps"
	"slices"
	"testing"
	"time"
)

func TestKinOfARun(t *testing.T) {
	at := func(pid, parent, session int, start uint64) member {
		return member{Stat: Stat{Process: Process{PID: pid, Start: start}, Parent: parent}, session: session}
	}
	now := time.Now()
	run := kinRun{10: {Start: 1, Seen: now.UnixMilli()}}
	foreign := map[int]bool{30: true}
	look := func(what string, later time.Duration, want []int, all ...member) {
		t.Helper()
		now = now.Add(later)
		run.observe(append(all, at(2, 1, 2, 1), at(3, 2, 2, 1)), now, func(pid int) bool { return !foreign[pid] })
		if got := slices.Sorted(maps.Keys(run)); !slices.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
	pane, agent := at(10, 1, 10, 1), at(11, 10, 10, 2)
	// 30 visibly lacks the mark, such as another tmux server, and 31 is below it.
	look("a tool shell", 0, []int{10, 11, 20}, pane, agent, at(20, 11, 20, 3), at(30, 11, 30, 3), at(31, 30, 31, 3))
	look("what it left behind", time.Second, []int{10, 11, 20, 21}, pane, agent, at(21, 1, 20, 4))
	look("much later", time.Hour, []int{10, 11, 20, 21, 22}, pane, agent, at(21, 1, 20, 4), at(22, 21, 20, 5))
	look("the pid of a dead shell in other hands", kinMemory+time.Second, []int{10, 11}, pane, agent, at(20, 1, 20, 9), at(23, 20, 20, 10))
	look("a shell again", time.Second, []int{10, 11, 24}, pane, agent, at(24, 11, 24, 11))
	look("it ended", time.Second, []int{10, 11, 24}, pane, agent)
	look("too long ago to say", kinMemory+time.Second, []int{10, 11}, pane, agent, at(25, 1, 24, 12))
	look("all is over", time.Second, []int{10, 11})
	look("and forgotten", kinMemory+time.Second, nil)
}
