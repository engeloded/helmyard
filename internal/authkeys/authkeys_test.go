package authkeys

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"
	id    = "0123456789abcdef"
	other = "fedcba9876543210"
)

func line(t *testing.T, id, name string) string {
	t.Helper()
	got, err := Line("/home/me/.local/bin/helmyard", Entry{id, name}, key+" some comment")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestLine(t *testing.T) {
	want := `restrict,command="/home/me/.local/bin/helmyard bridge --peer ` + id + `" ` + key + " helmyard-peer " + id + " laptop"
	if got := line(t, id, "laptop"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for program, want := range map[string]string{
		"/home/a b/helmyard":  `command="'/home/a b/helmyard' bridge`,
		"/home/a'b/helmyard":  `command="'/home/a'\"'\"'b/helmyard' bridge`,
		"/home/$(id)/helmyar": `command="'/home/$(id)/helmyar' bridge`,
	} {
		got, err := Line(program, Entry{id, "x"}, key)
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("%s: %s %v", program, got, err)
		}
		if e, ours := parse(got); !ours || e.ID != id {
			t.Errorf("%s: not read back", program)
		}
	}
	for name, bad := range map[string]func() (string, error){
		"two lines":          func() (string, error) { return Line("/x", Entry{id, "a\nb"}, key) },
		"a name with spaces": func() (string, error) { return Line("/x", Entry{id, "a b"}, key) },
		"an id":              func() (string, error) { return Line("/x", Entry{"x", "a"}, key) },
		"no key":             func() (string, error) { return Line("/x", Entry{id, "a"}, "nonsense") },
		"a key with options": func() (string, error) { return Line("/x", Entry{id, "a"}, "no-pty "+key) },
		"two keys":           func() (string, error) { return Line("/x", Entry{id, "a"}, key+"\n"+key) },
		"a relative program": func() (string, error) { return Line("helmyard", Entry{id, "a"}, key) },
		"a quote":            func() (string, error) { return Line(`/a"b`, Entry{id, "a"}, key) },
	} {
		if got, err := bad(); err == nil {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAddAndRemoveTouchNothingElse(t *testing.T) {
	before := "# mine\n\nssh-rsa AAAA not really a key\r\n" + key + " helmyard-peer " + id + " not-ours-since-not-restricted"
	path := Path(t.TempDir())
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(before), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Chmod(path, 0o640), Add(path, line(t, id, "laptop")), Add(path, line(t, other, "desk"))); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != before+"\n"+line(t, id, "laptop")+"\n"+line(t, other, "desk")+"\n" {
		t.Errorf("%s", got)
	}
	if got, err := List(path); err != nil || !slices.Equal(got, []Entry{{id, "laptop"}, {other, "desk"}}) {
		t.Errorf("%v %v", got, err)
	}
	if err := errors.Join(Remove(path, id), Remove(path, other)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != before+"\n" {
		t.Errorf("%q", got)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("%v %v", info.Mode(), err)
	}
	if err := Remove(path, id); !errors.Is(err, ErrNone) {
		t.Errorf("%v", err)
	}
	if all, _ := os.ReadDir(filepath.Dir(path)); len(all) != 1 {
		t.Errorf("something was left: %v", all)
	}
}

func TestAddMakesThePrivateFile(t *testing.T) {
	path := Path(t.TempDir())
	if exists, err := Check(path); exists || err != nil {
		t.Errorf("%v %v", exists, err)
	}
	if err := Remove(path, id); !errors.Is(err, ErrNone) {
		t.Errorf("%v", err)
	}
	if got, err := List(path); got != nil || err != nil {
		t.Errorf("%v %v", got, err)
	}
	if err := Add(path, line(t, id, "laptop")); err != nil {
		t.Fatal(err)
	}
	for one, mode := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		if info, err := os.Stat(one); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", one, info.Mode(), err)
		}
	}
	if err := Add(path, key); err == nil {
		t.Error("added a line that is not restricted")
	}
}

func TestWhatIsNotPlainlyOurs(t *testing.T) {
	for name, prepare := range map[string]func(path string) error{
		"a link": func(path string) error {
			return errors.Join(os.WriteFile(path+"-real", nil, 0o600), os.Symlink(path+"-real", path))
		},
		"a link to nowhere": func(path string) error { return os.Symlink(path+"-none", path) },
		"a folder":          func(path string) error { return os.Mkdir(path, 0o700) },
		"open to others":    func(path string) error { return errors.Join(os.WriteFile(path, nil, 0o600), os.Chmod(path, 0o620)) },
		"in an open folder": func(path string) error { return os.Chmod(filepath.Dir(path), 0o770) },
	} {
		path := Path(t.TempDir())
		if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), prepare(path)); err != nil {
			t.Fatal(err)
		}
		if err := Add(path, line(t, id, "laptop")); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: %v", name, err)
		}
		if err := Remove(path, id); err == nil {
			t.Errorf("%s: removed", name)
		}
	}
}

// The user may narrow a line further, such as to an address, and it is still ours.
func TestALineWithOptionsOfTheUserIsStillOurs(t *testing.T) {
	ours := line(t, id, "laptop")
	for name, changed := range map[string]string{
		"an address in front": `from="10.0.0.0/8,!10.0.0.9",` + ours,
		"two in front":        `from="10.0.0.0/8",expiry-time="20300101",` + ours,
		"one between":         strings.Replace(ours, "restrict,", `restrict,from="10.0.0.1",`, 1),
		"one behind":          strings.Replace(ours, `" ssh-`, `",from="10.0.0.1" ssh-`, 1),
		"in capitals":         strings.Replace(ours, "restrict,command", "Restrict,Command", 1),
	} {
		path := Path(t.TempDir())
		if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(key+" mine\n"+changed+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		if got, err := List(path); err != nil || !slices.Equal(got, []Entry{{id, "laptop"}}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
		if err := Remove(path, id); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, path); got != key+" mine\n" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, other := range map[string]string{
		"not restricted":        strings.Replace(ours, "restrict,", "", 1),
		"only in a value":       strings.Replace(ours, "restrict,", `environment="A=restrict",`, 1),
		"no command":            "restrict " + key + " helmyard-peer " + id + " laptop",
		"another command":       `restrict,command="/bin/sh" ` + key + " helmyard-peer " + id + " laptop",
		"the bridge of another": strings.Replace(ours, "--peer "+id, "--peer fedcba9876543210", 1),
		"two commands":          `command="/bin/sh",` + ours,
		"turned off":            "# " + ours,
	} {
		if e, is := parse(other); is {
			t.Errorf("%s: taken as %v", name, e)
		}
	}
}
