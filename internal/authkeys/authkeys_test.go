package authkeys

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const (
	key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"
	id    = "0123456789abcdef"
	other = "fedcba9876543210"

	program = "/home/me/.local/bin/sessionbay"
)

func line(t *testing.T, id, name string) string {
	t.Helper()
	got, err := Line(program, Entry{ID: id, Name: name}, key+" some comment")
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
	want := `restrict,command="/home/me/.local/bin/sessionbay bridge --peer ` + id + `" ` + key + " sessionbay-peer " + id + " laptop"
	if got := line(t, id, "laptop"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for program, want := range map[string]string{
		"/home/a b/sessionbay": `command="'/home/a b/sessionbay' bridge`,
		"/home/a'b/sessionbay": `command="'/home/a'\"'\"'b/sessionbay' bridge`,
		"/home/$(id)/helmyar":  `command="'/home/$(id)/helmyar' bridge`,
	} {
		got, err := Line(program, Entry{ID: id, Name: "x"}, key)
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("%s: %s %v", program, got, err)
		}
		if e, ours := parse(got); !ours || e.ID != id || e.Problem != "" || e.Program != program || e.Login {
			t.Errorf("%s: not read back", program)
		}
	}
	for name, bad := range map[string]func() (string, error){
		"two lines":          func() (string, error) { return Line("/x", Entry{ID: id, Name: "a\nb"}, key) },
		"a name with spaces": func() (string, error) { return Line("/x", Entry{ID: id, Name: "a b"}, key) },
		"an id":              func() (string, error) { return Line("/x", Entry{ID: "x", Name: "a"}, key) },
		"no key":             func() (string, error) { return Line("/x", Entry{ID: id, Name: "a"}, "nonsense") },
		"a key with options": func() (string, error) { return Line("/x", Entry{ID: id, Name: "a"}, "no-pty "+key) },
		"two keys":           func() (string, error) { return Line("/x", Entry{ID: id, Name: "a"}, key+"\n"+key) },
		"a relative program": func() (string, error) { return Line("sessionbay", Entry{ID: id, Name: "a"}, key) },
		"a quote":            func() (string, error) { return Line(`/a"b`, Entry{ID: id, Name: "a"}, key) },
	} {
		if got, err := bad(); err == nil {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAddAndRemoveTouchNothingElse(t *testing.T) {
	before := "# mine\n\nssh-rsa AAAA not really a key\r\n" + key + " not-sessionbay-peer " + id + " laptop"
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
	if got, err := List(path); err != nil || !slices.Equal(got, []Entry{{ID: id, Name: "laptop", Program: program}, {ID: other, Name: "desk", Program: program}}) {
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
		"what is off anyway":  "no-pty,no-port-forwarding,no-agent-forwarding,no-X11-forwarding,no-user-rc," + ours,
		"in capitals":         strings.Replace(ours, "restrict,command", "Restrict,Command", 1),
	} {
		path := Path(t.TempDir())
		if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(key+" mine\n"+changed+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		if got, err := List(path); err != nil || !slices.Equal(got, []Entry{{ID: id, Name: "laptop", Program: program}}) || Allows(path, id) != nil {
			t.Errorf("%s: %v %v", name, got, err)
		}
		if err := Remove(path, id); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, path); got != key+" mine\n" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A line with our mark that allows more than the bridge, or something else, is shown with what is
// wrong and can be removed, but it lets no bridge in.
func TestALineThatAllowsMore(t *testing.T) {
	ours := line(t, id, "laptop")
	command := func(value string) string {
		return `restrict,command="` + value + `" ` + key + " sessionbay-peer " + id + " laptop"
	}
	bridge := " bridge --peer " + id
	for name, changed := range map[string]string{
		"no options":                   key + " sessionbay-peer " + id + " laptop",
		"not restricted":               strings.Replace(ours, "restrict,", "", 1),
		"only in a value":              strings.Replace(ours, "restrict,", `environment="A=restrict",`, 1),
		"restrict with a value":        strings.Replace(ours, "restrict,", `restrict="no",`, 1),
		"no command":                   "restrict " + key + " sessionbay-peer " + id + " laptop",
		"another command":              command("/bin/sh"),
		"the bridge of another":        strings.Replace(ours, "--peer "+id, "--peer "+other, 1),
		"two commands":                 `command="/bin/sh",` + ours,
		"a command before":             command("id; /bin/sessionbay" + bridge),
		"one without a space":          command("/bin/id;/bin/sessionbay" + bridge),
		"a command behind":             command("/bin/sessionbay" + bridge + "; id"),
		"an argument before":           command("/bin/sh /bin/sessionbay" + bridge),
		"a variable before":            command("A=b /bin/sessionbay" + bridge),
		"a program run for the path":   command("/bin/$(id)/sessionbay" + bridge),
		"one in double quotes":         command(`\"/bin/$(id)/sessionbay\"` + bridge),
		"two words in quotes":          command("'/bin/sh' '/bin/sessionbay'" + bridge),
		"a command between the quotes": command("'/a';id;'/b'" + bridge),
		"a quote that stays open":      command("'/a" + bridge),
		"a program from the PATH":      command("sessionbay" + bridge),
		"no program":                   command("bridge --peer " + id),
		"a terminal":                   strings.Replace(ours, "restrict,", "restrict,pty,", 1),
		"forwarding":                   strings.Replace(ours, "restrict,", "restrict,Port-Forwarding,", 1),
		"a terminal behind":            strings.Replace(ours, `" ssh-`, `",pty ssh-`, 1),
		"an authority":                 "cert-authority," + ours,
		"a variable":                   `environment="LD_PRELOAD=/x",` + ours,
		"no touch of the key":          "no-touch-required," + ours, // the one no- that opens more
		"an unknown option":            "new-thing," + ours,
	} {
		path := Path(t.TempDir())
		if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(key+" mine\n"+changed+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		if got, err := List(path); err != nil || len(got) != 1 || got[0].ID != id || got[0].Name != "laptop" || got[0].Problem == "" || got[0].Program != "" || got[0].Login == strings.Contains(changed, "command=") {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		if !errors.Is(Allows(path, id), ErrChanged) {
			t.Errorf("%s: let in", name)
		}
		if err := Add(path, changed); err == nil {
			t.Errorf("%s: added", name)
		}
		if err := Remove(path, id); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, path); got != key+" mine\n" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if e, is := parse("# " + ours); is {
		t.Errorf("turned off: taken as %v", e)
	}
}

func file(t *testing.T, text string) string {
	t.Helper()
	path := Path(t.TempDir())
	if err := errors.Join(os.Mkdir(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOnlyWhatIsAskedForGoes(t *testing.T) {
	login := key + " sessionbay-peer " + id + " laptop\n"
	one, two := line(t, id, "laptop")+"\n", line(t, other, "desk")+"\r\n"
	path := file(t, login+one+two+login)
	removed, err := RemoveWhere(path, func(e Entry) bool { return e.Problem == "" })
	if err != nil || len(removed) != 2 || read(t, path) != login+login {
		t.Errorf("%v %v\n%s", removed, err, read(t, path))
	}
	path = file(t, login+one+"no-pty,"+one+two)
	if err := RemoveLine(path, strings.TrimSpace(one)); err != nil || read(t, path) != login+"no-pty,"+one+two {
		t.Errorf("%v\n%s", err, read(t, path))
	}
	if err := RemoveLine(path, key); !errors.Is(err, ErrNone) || read(t, path) != login+"no-pty,"+one+two {
		t.Errorf("%v\n%s", err, read(t, path))
	}

	// All or none, also when it cannot be written.
	path = file(t, one+two)
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(filepath.Dir(path), 0o700) }()
	if removed, err := RemoveWhere(path, func(Entry) bool { return true }); os.Geteuid() != 0 && (err == nil || removed != nil || read(t, path) != one+two) {
		t.Errorf("%v %v", removed, err)
	}
}

func TestAFileOfAnotherUser(t *testing.T) {
	text := line(t, id, "laptop") + "\n"
	path := file(t, text)
	user = func() int { return os.Geteuid() + 1 }
	defer func() { user = os.Geteuid }()
	if err := Remove(path, id); !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), "belongs to another user") || read(t, path) != text {
		t.Error(err)
	}
	if err := Add(path, line(t, other, "desk")); !errors.Is(err, ErrUnsafe) {
		t.Error(err)
	}
}

func TestTheFileKeepsItsGroup(t *testing.T) {
	path := file(t, line(t, id, "laptop")+"\n")
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range groups {
		if one != os.Getegid() && os.Chown(path, -1, one) == nil {
			break
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := int(info.Sys().(*syscall.Stat_t).Gid)
	if err := errors.Join(os.Chmod(path, 0o640), Remove(path, id)); err != nil {
		t.Fatal(err)
	}
	if info, err = os.Stat(path); err != nil || int(info.Sys().(*syscall.Stat_t).Gid) != want || info.Mode().Perm() != 0o640 {
		t.Errorf("%v %+v, want the group %d", err, info, want)
	}
}

// Root made the file and gave it to the user, but not its group.
func TestAForeignGroupDoesNotKeepALine(t *testing.T) {
	was := keepGroup
	defer func() { keepGroup = was }()
	ours := line(t, id, "laptop")
	removals := map[string]func(path string) error{
		"Remove":     func(path string) error { return Remove(path, id) },
		"RemoveLine": func(path string) error { return RemoveLine(path, ours) },
		"RemoveWhere": func(path string) error {
			_, err := RemoveWhere(path, func(Entry) bool { return true })
			return err
		},
	}
	for name, remove := range removals {
		keepGroup = func(f *os.File, _ os.FileInfo) error {
			return &os.PathError{Op: "chown", Path: f.Name(), Err: syscall.EPERM}
		}
		for mode, want := range map[os.FileMode]os.FileMode{0o600: 0o600, 0o640: 0o600, 0o644: 0o604, 0o604: 0o600} {
			path := file(t, key+" mine\n"+ours+"\n")
			if err := errors.Join(os.Chmod(path, mode), remove(path)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want || read(t, path) != key+" mine\n" {
				t.Errorf("%s: %v became %v, %v\n%s", name, mode, info.Mode(), err, read(t, path))
			}
		}
		keepGroup = func(*os.File, os.FileInfo) error { return syscall.EIO }
		path := file(t, ours+"\n")
		if err := remove(path); !errors.Is(err, syscall.EIO) || read(t, path) != ours+"\n" {
			t.Errorf("%s: %v", name, err)
		}
		if all, _ := os.ReadDir(filepath.Dir(path)); len(all) != 1 {
			t.Errorf("%s: something was left: %v", name, all)
		}
	}
}

func TestALineThatIsBackIsSaid(t *testing.T) {
	was := written
	defer func() { written = was }()
	ours := line(t, id, "laptop") + "\n"
	written = func(path string) {
		if err := os.WriteFile(path, []byte(ours), 0o600); err != nil {
			t.Error(err)
		}
	}
	if err := Remove(file(t, ours), id); !errors.Is(err, ErrStill) || !strings.Contains(err.Error(), "laptop ("+id+")") {
		t.Error(err)
	}
	if removed, err := RemoveWhere(file(t, ours), func(Entry) bool { return true }); !errors.Is(err, ErrStill) || len(removed) != 1 {
		t.Errorf("%v %v", removed, err)
	}
	written = func(path string) {
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
			t.Error(err)
		}
	}
	if err := Remove(file(t, ours), id); !errors.Is(err, ErrUnsure) {
		t.Error(err)
	}
}

func TestAFileThatIsTooLargeOrNoneIsNotRead(t *testing.T) {
	path := file(t, line(t, id, "laptop")+"\n")
	if err := os.Truncate(path, maxFile+1); err != nil {
		t.Fatal(err)
	}
	if got, err := List(path); got != nil || !errors.Is(err, ErrUnsafe) || !strings.Contains(err.Error(), "too large") {
		t.Errorf("%v %v", got, err)
	}
	if err := errors.Join(os.Remove(path), syscall.Mkfifo(path, 0o600)); err != nil {
		t.Fatal(err)
	}
	if got, err := List(path); got != nil || !errors.Is(err, ErrUnsafe) {
		t.Errorf("a pipe: %v %v", got, err)
	}
}

func TestAllows(t *testing.T) {
	path := Path(t.TempDir())
	if err := Allows(path, id); !errors.Is(err, ErrNone) {
		t.Errorf("without a file: %v", err)
	}
	if err := Add(path, line(t, id, "laptop")); err != nil {
		t.Fatal(err)
	}
	if err := Allows(path, id); err != nil {
		t.Error(err)
	}
	if err := Allows(path, other); !errors.Is(err, ErrNone) {
		t.Errorf("one without a line: %v", err)
	}
	// Nobody can tell through which of two lines with one id a bridge was started.
	if err := os.WriteFile(path, []byte(read(t, path)+"pty,"+line(t, id, "laptop")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Allows(path, id); !errors.Is(err, ErrChanged) {
		t.Errorf("with a second line that allows more: %v", err)
	}
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := Allows(path, id); err == nil || errors.Is(err, ErrNone) || errors.Is(err, ErrChanged) {
		t.Errorf("one that cannot be read: %v", err)
	}
}
