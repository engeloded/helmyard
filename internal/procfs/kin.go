package procfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"slices"
	"sync"
	"time"
)

// kinMemory is how long a process that ended still leads others to its run, when none of them
// was seen alive since. It is far less than it takes until its pid is given out again. While
// one of its session lives, the kernel does not reuse the pid at all.
const kinMemory = 15 * time.Second

// Kin remembers which processes descend from the root of a run. macOS hides the environment
// of its own programs, so a script that outlives the shell that started it shows no more to
// which run it belongs: its parent is gone, and its session is that of the dead shell. On
// Linux the environment tells, and a Kin does nothing.
type Kin struct {
	mu   sync.Mutex
	key  string // the variable that marks a run's processes with its id
	file string
	boot string
	runs map[string]kinRun
	// saved is what the file holds.
	saved string
	// snapshot is nil where no Kin is needed. classify tells whether a process has key=value,
	// and whether its environment is hidden.
	snapshot func() ([]member, error)
	classify func(pid int, key, value string) (marked, hidden bool)
	watching sync.Once
	// nudge has the watch look at once; nil without one.
	nudge func()
}

// kinRun are the known processes of a run by pid.
type kinRun map[int]relative

type relative struct {
	Start uint64 `json:"start"`
	// Seen is when it, or one of its session, was last seen alive, in Unix milliseconds.
	Seen int64 `json:"seen"`
}

type kinFile struct {
	Boot string            `json:"boot"`
	Runs map[string]kinRun `json:"runs"`
}

// NewKin returns what an earlier daemon saved in the file, as far as it is of this boot.
func NewKin(key, file string) *Kin {
	k := &Kin{key: key, file: file, runs: map[string]kinRun{}, snapshot: kinSnapshot, classify: kinClassify}
	if k.snapshot == nil {
		return k
	}
	boot, err := CurrentBoot()
	if err != nil {
		log.Printf("processes of earlier runs: %v", err)
		return k
	}
	k.boot = boot.ID
	k.load()
	return k
}

func (k *Kin) load() {
	raw, err := os.ReadFile(k.file)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var kept kinFile
	if err == nil {
		err = json.Unmarshal(raw, &kept)
	}
	if err != nil {
		log.Printf("processes of earlier runs: %v", err) // a power loss can leave this
		return
	}
	if !SameBoot(kept.Boot, k.boot) {
		return
	}
	for id, run := range kept.Runs {
		if run != nil {
			k.runs[id] = run
		}
	}
}

// Needed reports whether this system needs a Kin.
func (k *Kin) Needed() bool { return k.snapshot != nil }

// Follow begins to remember what descends from the process. It may be repeated.
func (k *Kin) Follow(run string, root int) error {
	if !k.Needed() {
		return nil
	}
	stat, err := ReadStat(root)
	if Exited(err) {
		return nil
	}
	if err != nil {
		return err
	}
	err = k.add(run, root, stat.Start)
	k.watching.Do(k.watch)
	if k.nudge != nil {
		k.nudge()
	}
	return err
}

func (k *Kin) add(run string, root int, start uint64) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.runs[run] == nil {
		k.runs[run] = kinRun{}
	}
	k.runs[run][root] = relative{Start: start, Seen: time.Now().UnixMilli()}
	_, err := k.observe(time.Now())
	return err
}

// Of returns the living processes of the run whose environment is hidden. WithEnv finds the
// others.
func (k *Kin) Of(run string) ([]Process, error) {
	if !k.Needed() {
		return nil, nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.runs[run] == nil {
		return nil, nil
	}
	all, err := k.observe(time.Now())
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, m := range all {
		if known, ok := k.runs[run][m.PID]; !ok || known.Start != m.Start || m.Ended || m.PID == os.Getpid() {
			continue
		}
		if _, hidden := k.classify(m.PID, k.key, run); hidden {
			out = append(out, m.Process)
		}
	}
	return out, nil
}

// Forget drops a run of which nothing is left.
func (k *Kin) Forget(run string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.runs, run)
}

// Save keeps what is known for the next daemon.
func (k *Kin) Save() error {
	if !k.Needed() {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.observe(time.Now()); err != nil {
		return err
	}
	raw, err := json.Marshal(kinFile{Boot: k.boot, Runs: k.runs})
	if err != nil || string(raw) == k.saved {
		return err
	}
	if err := os.WriteFile(k.file+".tmp", raw, 0o600); err != nil {
		return fmt.Errorf("save the processes of the runs: %w", err)
	}
	if err := os.Rename(k.file+".tmp", k.file); err != nil {
		return fmt.Errorf("save the processes of the runs: %w", err)
	}
	k.saved = string(raw)
	return nil
}

// observe updates all runs. The caller holds the lock.
func (k *Kin) observe(now time.Time) ([]member, error) {
	all, err := k.snapshot()
	if err != nil {
		return nil, err
	}
	for id, run := range k.runs {
		run.observe(all, now, func(pid int) bool {
			marked, hidden := k.classify(pid, k.key, id)
			return marked || hidden
		})
		if len(run) == 0 {
			delete(k.runs, id)
		}
	}
	return all, nil
}

// observe forgets what is over, and adds what descends from the known processes or is in a
// session that one of them led. inherits tells whether a new one can have the run's mark: one
// that visibly lacks it was started as something of its own, and so is all below it.
func (r kinRun) observe(all []member, now time.Time, inherits func(pid int) bool) {
	living := make(map[int]uint64, len(all))
	for _, m := range all {
		living[m.PID] = m.Start
	}
	// Those that live keep the leader of their session known.
	for _, m := range all {
		if known, ok := r[m.PID]; !ok || known.Start != m.Start {
			continue
		}
		r[m.PID] = relative{Start: m.Start, Seen: now.UnixMilli()}
		if leader, ok := r[m.session]; ok {
			r[m.session] = relative{Start: leader.Start, Seen: now.UnixMilli()}
		}
	}
	maps.DeleteFunc(r, func(pid int, known relative) bool {
		if start, ok := living[pid]; ok {
			return start != known.Start // another has the pid now
		}
		return now.Sub(time.UnixMilli(known.Seen)).Abs() > kinMemory
	})
	refused := map[int]bool{}
	for grew := true; grew; {
		grew = false
		for _, m := range all {
			_, known := r[m.PID]
			_, below := r[m.Parent]
			_, within := r[m.session]
			if known || refused[m.PID] || m.Ended || !below && !within {
				continue
			}
			if !inherits(m.PID) {
				refused[m.PID] = true
				continue
			}
			r[m.PID], grew = relative{Start: m.Start, Seen: now.UnixMilli()}, true
		}
	}
}

// living are all known processes, for the watch of macOS.
//
//nolint:unused // Linux has no use for it
func (k *Kin) living() []Process {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []Process
	for _, run := range k.runs {
		for _, pid := range slices.Sorted(maps.Keys(run)) {
			out = append(out, Process{PID: pid, Start: run[pid].Start})
		}
	}
	return out
}
