package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestStartAsPsShowsIt(t *testing.T) {
	for want, at := range map[string]time.Time{
		"Sat Dec 26 10:02:03 2026": time.Date(2026, 12, 26, 11, 2, 3, 999999000, time.FixedZone("", 3600)),
		"Tue Jun  2 00:00:00 2026": time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC),
	} {
		if got := psStart(uint64(at.UnixMicro())); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// In the format of lsof on macOS.
const macLsof = "p501\nfcwd\na \ntDIR\nn/Users/me/w\n" +
	"f0\nau\ntCHR\nn/dev/ttys003\n" +
	"f12\nar\ntREG\nn/Users/me/.codex/sessions/a.jsonl\n" +
	"f13\naw\ntREG\ni77\nn/Users/me/a\\\\b \\xc3\\xa4\\n/sessions/b.jsonl\n" +
	"p502\nfcwd\na \ntDIR\nn/\nf0\nar\ntPIPE\nn->0x5f0c1d2e\n" +
	"p503\nfcwd\na \ntDIR\nn/\nf0\nau\ntunix\nn->0x6a7b8c9d\n" +
	"p504\nfcwd\na \ntDIR\nn/\nf1\naw\ntREG\nn/x\n" +
	"p505\nfcwd\na \ntDIR\nn/\nf0\nau\ntKQUEUE\n"

func TestParseLsof(t *testing.T) {
	files, err := parseLsof(macLsof)
	if err != nil {
		t.Fatal(err)
	}
	want := []openFile{
		{501, "cwd", false, "DIR", "/Users/me/w", 0}, {501, "0", true, "CHR", "/dev/ttys003", 0},
		{501, "12", false, "REG", "/Users/me/.codex/sessions/a.jsonl", 0}, {501, "13", true, "REG", "/Users/me/a\\b ä\n/sessions/b.jsonl", 77},
	}
	if !reflect.DeepEqual(files[:4], want) {
		t.Errorf("%+v", files[:4])
	}
	if _, err := parseLsof("px\n"); err == nil {
		t.Error("accepted a broken list")
	}
}

// The lsof of this system has the same fields.
func TestListOpenFiles(t *testing.T) {
	lsof, err := exec.LookPath("lsof")
	if err != nil {
		t.Skip("no lsof")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ä b\\c.jsonl")
	putFile(t, path, "")
	hold(t, path, os.O_WRONLY|os.O_APPEND)
	hold(t, path, os.O_RDONLY)
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	self := strconv.Itoa(os.Getpid())
	files, err := listOpenFiles(lsof, "-p", self+","+strconv.Itoa(gone.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	var writes []bool
	for _, f := range files {
		if f.name == path && f.pid == os.Getpid() {
			writes = append(writes, f.writes)
		}
	}
	if len(writes) != 2 || writes[0] == writes[1] {
		t.Errorf("%v of %+v", writes, files)
	}
	if none, err := listOpenFiles(lsof, "-p", strconv.Itoa(gone.Process.Pid)); err != nil || len(none) != 0 {
		t.Errorf("an ended process: %+v, %v", none, err)
	}
	if _, err := listOpenFiles(lsof, "-p", "x"); err == nil {
		t.Error("a complaint of lsof is no answer")
	}
	if _, err := listOpenFiles(filepath.Join(dir, "none"), "-p", self); err == nil {
		t.Error("answered without lsof")
	}
}

func TestWrittenFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	putFile(t, path, "")
	files := []openFile{
		{1, "3", true, "REG", path, 7}, {1, "4", true, "REG", path, 7}, {2, "3", true, "REG", path, 7},
		{1, "5", false, "REG", path, 7}, {1, "6", true, "PIPE", "->0x1", 0}, {1, "7", true, "REG", path + ".gone", 8},
	}
	if got, want := writtenFiles(files), []OpenFile{{path, path}, {path, path}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestStandardOutputs(t *testing.T) {
	files := []openFile{
		{1, "0", true, "REG", "/in", 1}, {1, "2", true, "REG", "/err", 2}, {1, "1", true, "REG", "/out", 3}, {1, "12", true, "REG", "/other", 4},
		{2, "1", true, "PIPE", "->0x1", 0}, {2, "2", false, "REG", "/read", 5}, {3, "2", true, "REG", "/err", 2},
	}
	if got, want := standardOutputs(files), []StandardOutput{{1, "/out", 3}, {1, "/err", 2}, {3, "/err", 2}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}
