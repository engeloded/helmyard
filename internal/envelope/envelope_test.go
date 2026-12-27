package envelope

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ExecCommand {
		os.Stderr.WriteString(Exec(os.Args[2:]).Error())
		os.Exit(75)
	}
	os.Exit(m.Run())
}

func launch(argv ...string) Launch {
	return Launch{RunID: "run-1", Argv: argv, Cwd: "/", Env: map[string]string{"TOKEN": "s3cret"}}
}

func run(t *testing.T, args []string, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestExecRunsTheLaunchOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "launch")
	l := launch("/bin/sh", "-c", `pwd; printf '%s|%s|%s\n' "$TOKEN" "$KEPT" "${GONE-unset}$1"`, "sh", "a b\n'$(x)")
	l.Unset = []string{"GONE"}
	l.Cwd = t.TempDir()
	args, err := Write(dir, l)
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(args, " "); strings.Contains(joined, "s3cret") {
		t.Fatalf("the arguments hold the secret: %s", joined)
	}
	info, err := os.Stat(filepath.Join(dir, "run-1.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}
	out, err := run(t, args, "TOKEN=old", "KEPT=yes", "GONE=no")
	if want := l.Cwd + "\ns3cret|yes|unseta b\n'$(x)\n"; err != nil || out != want {
		t.Fatalf("got %q, %v; want %q", out, err, want)
	}
	if out, err := run(t, args); err == nil || !strings.Contains(out, ErrRevoked.Error()) {
		t.Fatalf("a second start: %q, %v", out, err)
	}
}

func TestARevokedLaunchNeverStarts(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(dir, "started")
	args, err := Write(dir, launch("/bin/touch", mark))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Revoke(dir, "run-1"); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := run(t, args); err == nil {
		t.Fatalf("it ran: %q", out)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the agent started")
	}
}

func TestOneTakerWins(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, launch("/bin/true")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() { _, err := take(dir, "run-1"); results <- err })
	}
	wg.Wait()
	close(results)
	won := 0
	for err := range results {
		if err == nil {
			won++
		} else if !errors.Is(err, ErrRevoked) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d takers won", won)
	}
}

func TestLeftovers(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, launch("/bin/true")); err != nil {
		t.Fatal(err)
	}
	if got, err := Leftovers(dir); err != nil || len(got) != 1 || got[0] != "run-1" {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := Leftovers(filepath.Join(dir, "missing")); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
}

func TestRemoveBefore(t *testing.T) {
	dir := t.TempDir()
	newer := launch("/bin/true")
	newer.RunID = "run-2"
	for _, l := range []Launch{launch("/bin/true"), newer} {
		if _, err := Write(dir, l); err != nil {
			t.Fatal(err)
		}
	}
	boot := time.Now().Add(-time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "run-1.json"), boot, boot.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := RemoveBefore(dir, boot); err != nil {
		t.Fatal(err)
	}
	if got, err := Leftovers(dir); err != nil || len(got) != 1 || got[0] != "run-2" {
		t.Fatalf("%v %v", got, err)
	}
	if err := RemoveBefore(filepath.Join(dir, "missing"), boot); err != nil {
		t.Fatal(err)
	}
}

func TestWriteRefuses(t *testing.T) {
	long := launch("/bin/true", strings.Repeat("x", maxArg+1))
	other := launch("/bin/true")
	other.RunID = "../run"
	badEnv := launch("/bin/true")
	badEnv.Env = map[string]string{"A=B": "c"}
	for name, l := range map[string]Launch{
		"a relative program": launch("true"), "no program": launch(), "an argument Linux refuses": long,
		"an id that is a path": other, "a bad variable": badEnv,
	} {
		if _, err := Write(t.TempDir(), l); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestTakeRefusesAFileOthersCanRead(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, launch("/bin/true")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "run-1.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := take(dir, "run-1"); err == nil {
		t.Fatal("took a readable launch")
	}
}
