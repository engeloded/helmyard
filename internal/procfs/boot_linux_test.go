package procfs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fakeProc is a /proc of one system. Its host started long before it.
type fakeProc struct {
	t   *testing.T
	dir string
}

func newFakeProc(t *testing.T) fakeProc {
	p := fakeProc{t, t.TempDir()}
	p.put("sys/kernel/random/boot_id", "abc\n")
	p.put("stat", "cpu 1 2\nbtime 1700000000\nprocesses 3\n")
	return p
}

func (p fakeProc) put(name, content string) {
	p.t.Helper()
	path := filepath.Join(p.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// startInit gives the system a first process that began at this time since the host's start.
func (p fakeProc) startInit(since time.Duration) {
	p.t.Helper()
	p.put("1/stat", fmt.Sprintf("1 (sys) temd) S 0 1 1 0 -1 4194560 1 2 3 4 5 6 7 8 20 0 1 0 %d 30105600 3404\n", since/(time.Second/ticksPerSecond)))
}

func (p fakeProc) read() Boot {
	p.t.Helper()
	b, err := readBoot(p.dir)
	if err != nil {
		p.t.Fatal(err)
	}
	return b
}

func sinceHostStart(t *testing.T) time.Duration {
	t.Helper()
	var up unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &up); err != nil {
		t.Fatal(err)
	}
	return time.Duration(up.Nano())
}

func TestAContainerThatStartsAgainIsANewBoot(t *testing.T) {
	proc := newFakeProc(t)
	up := sinceHostStart(t)
	proc.startInit(up / 2)
	first := proc.read()
	if again := proc.read(); again.ID != first.ID {
		t.Errorf("one boot has two ids: %q and %q", first.ID, again.ID)
	}
	// The host goes on, so its boot id and btime stay.
	proc.startInit(up)
	second := proc.read()
	if second.ID == first.ID {
		t.Errorf("both boots are %q", first.ID)
	}
	if d := time.Since(second.StartedAt); d < -time.Second || d > 5*time.Second {
		t.Errorf("started %v ago, want just now", d)
	}
	if d := second.StartedAt.Sub(first.StartedAt) - up/2; d.Abs() > time.Second {
		t.Errorf("the starts are %v off", d)
	}
}

func TestAHostThatStartsAgainIsANewBoot(t *testing.T) {
	proc := newFakeProc(t)
	proc.startInit(220 * time.Millisecond)
	first := proc.read()
	proc.put("sys/kernel/random/boot_id", "def\n")
	if second := proc.read(); second.ID == first.ID {
		t.Errorf("both boots are %q", first.ID)
	}
}

// With hidepid a user does not see the first process. The host's boot is known still.
func TestBootWithoutTheFirstProcess(t *testing.T) {
	proc := newFakeProc(t)
	want := Boot{ID: "abc", StartedAt: time.Unix(1700000000, 0)}
	if got := proc.read(); got != want {
		t.Errorf("hidden: %+v", got)
	}
	proc.startInit(time.Second)
	if err := os.Chmod(filepath.Join(proc.dir, "1/stat"), 0); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		if got := proc.read(); got != want {
			t.Errorf("refused: %+v", got)
		}
	}
	proc.put("stat", "cpu 1 2\n")
	if _, err := readBoot(proc.dir); err == nil && os.Getuid() != 0 {
		t.Error("no boot time")
	}
}

func TestBootThatCannotBeRead(t *testing.T) {
	proc := newFakeProc(t)
	proc.put("1/stat", "1 (systemd) S 0\n")
	if got, err := readBoot(proc.dir); err == nil {
		t.Errorf("a broken stat gave %+v", got)
	}
	proc.startInit(time.Second)
	proc.put("sys/kernel/random/boot_id", "\n")
	if got, err := readBoot(proc.dir); err == nil {
		t.Errorf("an empty boot id gave %+v", got)
	}
}
