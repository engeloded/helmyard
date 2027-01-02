package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/authkeys"
)

const (
	testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBUcqbRVBPCrdM5hXAlC7lbhuSuBwKYzBt2ZDVtqgLK4"
	ownKeys = "# mine\n" + testKey + " me@laptop\nfrom=\"10.0.0.1\" " + testKey + " about sessionbay-peer\n"

	idOne, idTwo, idThree, idFour = "0123456789abcdef", "fedcba9876543210", "00000000000000aa", "00000000000000bb"
	// loginKey is a key with which the user logs in, and that only looks like a line of ours.
	loginKey = testKey + " sessionbay-peer " + idThree + " laptop\n"
	stays    = `laptop (` + idThree + `): it has no restrict; desk (` + idFour + `): it runs "/opt/other/sessionbay"`
)

func (r *rig) peerLine(program, id, name string) string {
	r.t.Helper()
	out, err := authkeys.Line(program, authkeys.Entry{ID: id, Name: name}, testKey)
	r.check(err)
	return out + "\n"
}

func (r *rig) keys(text ...string) (file string) {
	r.t.Helper()
	file = authkeys.Path(r.home)
	r.check(os.MkdirAll(filepath.Dir(file), 0o700))
	r.check(os.WriteFile(file, []byte(strings.Join(text, "")), 0o600))
	return file
}

// withPeers gives the user keys of their own, three lines of this install and one of another.
func (r *rig) withPeers() (file, kept string) {
	r.t.Helper()
	program, other := r.paths().program, r.peerLine("/opt/other/sessionbay", idFour, "desk")
	one := r.peerLine(program, idOne, "main1")
	return r.keys(ownKeys, one, loginKey, "from=\"10.0.0.0/8\","+r.peerLine(program, idTwo, "box"), other, one), ownKeys + loginKey + other
}

func (r *rig) purges() string {
	r.t.Helper()
	r.out.Reset()
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	r.check(r.uninstall(Removal{Purge: true}))
	return r.out.String()
}

const both = "main1 (" + idOne + "), box (" + idTwo + ")"

func TestAPurgeTakesOutTheLinesOfThisInstallAlone(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	file, kept := r.withPeers()
	before := r.read(file)
	r.host.In = strings.NewReader("no\n")
	if err := r.uninstall(Removal{Purge: true}); err == nil || r.read(file) != before {
		t.Fatalf("without the word: %v", err)
	}
	said := r.purges()
	if got := r.read(file); got != kept {
		t.Errorf("the file is now\n%s", got)
	}
	asked, done, _ := strings.Cut(said, "Type \"delete\"")
	if !strings.Contains(asked, "  in "+file+": the lines that let other SessionBays in: "+both+"\n    not made by this SessionBay, so they stay: "+stays+"\n") {
		t.Error(asked)
	}
	if !strings.Contains(done, "Removed from "+file+": the lines that let other SessionBays in: "+both+".\n") || !strings.Contains(done, "Left in "+file+", as this SessionBay did not make them: "+stays+". ") {
		t.Error(done)
	}
	asked, done, _ = strings.Cut(r.purges(), "Type \"delete\"")
	if strings.Contains(asked, "let other SessionBays in") || !strings.Contains(asked, "  in "+file+": nothing\n    not made by this SessionBay, so they stay: "+stays+"\n") ||
		strings.Contains(done, "Removed from "+file) || r.read(file) != kept {
		t.Error(asked, done)
	}
}

// Two lines with one id are still two lines.
func TestATwinOfOurLineStays(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	twin := testKey + " sessionbay-peer " + idOne + " main1\n"
	file := r.keys(twin, r.peerLine(r.paths().program, idOne, "main1"))
	if said := r.purges(); r.read(file) != twin {
		t.Errorf("%s\n%s", r.read(file), said)
	}
}

// The line has the path that the system told, which goes through no link of a folder. A program that
// is a link itself, or that is only spelled like ours, can be another one.
func TestTheProgramOfALineIsOurs(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	program := r.paths().program
	local := filepath.Join(r.home, ".local")
	r.check(os.Rename(local, filepath.Join(r.home, "elsewhere")))
	r.check(os.Symlink("elsewhere", local))
	real, err := filepath.EvalSymlinks(filepath.Dir(program))
	r.check(err)
	link := filepath.Join(r.home, "link")
	r.check(os.Symlink(program, link))
	ours := r.peerLine(program, idOne, "a") + r.peerLine(filepath.Join(real, "sessionbay"), idOne, "b")
	others := ""
	for _, path := range []string{link, program + "2", program + "'", filepath.Dir(program) + "/../bin/sessionbay", "/x" + program, strings.ToUpper(program)} {
		others += r.peerLine(path, idTwo, "c")
	}
	file := r.keys(ours, others)
	if said := r.purges(); r.read(file) != others {
		t.Errorf("%s\n%s", r.read(file), said)
	}

	r = newRig(t)
	r.check(r.install())
	at := filepath.Join(r.home, "bin of another")
	r.check(os.WriteFile(at, nil, 0o700))
	program = r.paths().program
	r.check(os.Remove(program))
	r.check(os.Symlink(at, program))
	others = r.peerLine(at, idTwo, "c")
	file = r.keys(others)
	r.out.Reset()
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	if err := r.uninstall(Removal{Purge: true}); r.read(file) != others {
		t.Errorf("%v %s", err, r.out)
	}
}

func TestAPurgeLeavesAFileThatIsNotPlainlyTheUsers(t *testing.T) {
	for name, spoil := range map[string]func(file string) error{
		"is a link": func(file string) error {
			at := file + ".elsewhere"
			return errors.Join(os.Rename(file, at), os.Symlink(at, file))
		},
		"others may write to": func(file string) error { return os.Chmod(file, 0o620) },
	} {
		r := newRig(t)
		r.check(r.install())
		file, _ := r.withPeers()
		before := r.read(file)
		r.check(spoil(file))
		asked, done, _ := strings.Cut(r.purges(), "Type \"delete\"")
		if r.read(file) != before || !strings.Contains(asked, "  in "+file+": nothing, since ") || !strings.Contains(asked, name) || !strings.Contains(asked, "so they stay: "+both+"\n") ||
			strings.Contains(done, "Removed from "+file) || !strings.Contains(done, "Left in "+file+": the lines that let other SessionBays in: "+both+". It was not changed: ") {
			t.Errorf("%s: %s\n%s", name, asked, done)
		}
	}
}

func TestAPurgeNamesWhatWasChangedAfterTheQuestion(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	one, two := r.peerLine(r.paths().program, idOne, "main1"), r.peerLine(r.paths().program, idTwo, "box")
	file := r.keys(one, two)
	r.out.Reset()
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	r.check(r.uninstall(Removal{Purge: true, After: func(step string) error {
		if step == "linger" {
			r.keys("pty,"+one, two, strings.ReplaceAll(two, idTwo, idThree))
		}
		return nil
	}}))
	said := r.out.String()
	for _, want := range []string{
		"Removed from " + file + ": the lines that let other SessionBays in: box (" + idTwo + ").\n",
		"Left in " + file + ": the lines that let other SessionBays in: box (" + idThree + "). The file was changed by something else meanwhile. ",
		"Left in " + file + ", as this SessionBay did not make them: main1 (" + idOne + `): it has the option "pty". `,
	} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in\n%s", want, said)
		}
	}
}

func TestAnUninstallNamesTheLinesOfOtherSessionBays(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	file, _ := r.withPeers()
	before := r.read(file)
	r.check(r.uninstall(Removal{}))
	want := "Kept in " + file + ": the lines that let other SessionBays in: " + both + ". Without the program they are of no use. " +
		"To remove them, delete the lines that run \"" + r.paths().program + "\" and have \"sessionbay-peer\" near their end.\n" +
		"Left in " + file + ", as this SessionBay did not make them: " + stays + ". Look before you delete one: it can be your own login, or serve another SessionBay.\n"
	if r.read(file) != before || !strings.Contains(r.out.String(), want) {
		t.Error(r.out)
	}
}
