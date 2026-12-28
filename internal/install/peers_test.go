package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/authkeys"
)

const (
	testKey   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBUcqbRVBPCrdM5hXAlC7lbhuSuBwKYzBt2ZDVtqgLK4"
	ownKeys   = "# mine\n" + testKey + " me@laptop\nfrom=\"10.0.0.1\" " + testKey + " about helmyard-peer\n"
	firstPeer = "0123456789abcdef"
)

// withPeers gives the user two keys of their own and three lines for two other Helmyards.
func (r *rig) withPeers() (file string) {
	r.t.Helper()
	line := func(id, name string) string {
		out, err := authkeys.Line("/x/helmyard", authkeys.Entry{ID: id, Name: name}, testKey)
		r.check(err)
		return out + "\n"
	}
	file = authkeys.Path(r.home)
	r.check(os.MkdirAll(filepath.Dir(file), 0o700))
	mine, rest, _ := strings.Cut(ownKeys, "from=")
	r.check(os.WriteFile(file, []byte(mine+line(firstPeer, "main1")+"from="+rest+line("fedcba9876543210", "box")+line(firstPeer, "main1")), 0o600))
	return file
}

func (r *rig) purges() string {
	r.t.Helper()
	r.out.Reset()
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	r.check(r.uninstall(Removal{Purge: true}))
	return r.out.String()
}

func TestAPurgeTakesOutTheLinesOfOtherHelmyards(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	file := r.withPeers()
	before := r.read(file)
	r.host.In = strings.NewReader("no\n")
	if err := r.uninstall(Removal{Purge: true}); err == nil || r.read(file) != before {
		t.Fatalf("without the word: %v", err)
	}
	said := r.purges()
	if got := r.read(file); got != ownKeys {
		t.Errorf("the file is now\n%s", got)
	}
	asked, done, _ := strings.Cut(said, "Type \"delete\"")
	if !strings.Contains(asked, "  in "+file+": the lines that let other Helmyards in: main1, box\n") ||
		!strings.Contains(done, "Removed from "+file+": the lines that let other Helmyards in: main1, box.\n") {
		t.Error(said)
	}
	if said := r.purges(); strings.Contains(said, "authorized_keys") {
		t.Errorf("there are none any more: %s", said)
	}
}

func TestAPurgeLeavesAFileThatIsNotPlainlyTheUsers(t *testing.T) {
	for name, spoil := range map[string]func(file string) error{
		"is a link": func(file string) error {
			at := file + ".elsewhere"
			if err := os.Rename(file, at); err != nil {
				return err
			}
			return os.Symlink(at, file)
		},
		"others may write to": func(file string) error { return os.Chmod(file, 0o620) },
	} {
		r := newRig(t)
		r.check(r.install())
		file := r.withPeers()
		before := r.read(file)
		r.check(spoil(file))
		said := r.purges()
		if r.read(file) != before || !strings.Contains(said, name) || strings.Contains(said, "Removed from "+file) ||
			strings.Count(said, "the lines that let other Helmyards in") != 1 ||
			!strings.Contains(said, "Left in "+file+": the lines that let other Helmyards in: main1, box.") {
			t.Errorf("%s: %s", name, said)
		}
	}
}

func TestAnUninstallNamesTheLinesOfOtherHelmyards(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	file := r.withPeers()
	before := r.read(file)
	r.check(r.uninstall(Removal{}))
	want := "Kept in " + file + ": the lines that let other Helmyards in: main1, box. Without the program they are of no use. " +
		"To remove them, delete the lines that have \"helmyard-peer\" and one of these names at their end.\n"
	if r.read(file) != before || !strings.Contains(r.out.String(), want) {
		t.Error(r.out)
	}

	// One that was changed by hand may let its key in for more.
	r = newRig(t)
	r.check(r.install())
	file = r.withPeers()
	r.check(os.WriteFile(file, []byte(strings.ReplaceAll(r.read(file), "restrict,", "")), 0o600))
	r.check(r.uninstall(Removal{}))
	if said := r.out.String(); strings.Contains(said, "of no use") || !strings.Contains(said, "SSH may still let the keys of main1, box in") {
		t.Error(said)
	}
}
