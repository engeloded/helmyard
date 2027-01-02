package loginshell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// adoptArg has the test program do what ours does in a pane: ask, take all over, and become another program.
const adoptArg = "adopt"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case ReportCommand:
			if Report(os.Stdout) != nil {
				os.Exit(1)
			}
			os.Exit(0)
		case adoptArg:
			self, err := os.Executable()
			if err == nil {
				var state State
				if state, _, err = Ask(context.Background(), self, Shell{}, 10*time.Second); err == nil {
					err = errors.Join(state.SetAll(), syscall.Exec(Sh, append([]string{"sh", "-c"}, os.Args[2:]...), os.Environ()))
				}
			}
			_, _ = os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

const posix = "echo hello\nexport NAMED='with a\nbreak' PATH=/of/the/profile:$PATH\nunset GONE\numask 027\nulimit -S -n 200\nulimit -S -c 0\n"

// profiles are the files of each shell that say the same in its syntax. Those that this computer has are tried. CI
// installs zsh and fish.
var profiles = map[string]struct{ file, text string }{
	"bash": {".bash_profile", posix}, "zsh": {".zshrc", posix}, "dash": {".profile", posix}, "sh": {".profile", posix},
	"ash": {".profile", posix}, "ksh": {".profile", posix}, "mksh": {".profile", posix}, "yash": {".yash_profile", posix},
	"fish": {".config/fish/config.fish", "echo hello\nset -gx NAMED 'with a\nbreak'\nset -gx PATH /of/the/profile $PATH\nset -e GONE\numask 027\nulimit -S -n 200\nulimit -S -c 0\n"},
	"tcsh": {".login", "echo hello\nsetenv NAMED 'with a\\\nbreak'\nsetenv PATH /of/the/profile:$PATH\nunsetenv GONE\numask 027\nlimit descriptors 200\nlimit coredumpsize 0\n"},
}

// eachShell calls do for each shell that is there, with an empty home.
func eachShell(t *testing.T, do func(t *testing.T, shell, profile, text string)) {
	t.Helper()
	for name, p := range profiles {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			for _, other := range []string{"XDG_CONFIG_HOME", "ZDOTDIR", "ENV", "BASH_ENV"} {
				t.Setenv(other, "")
				_ = os.Unsetenv(other)
			}
			t.Setenv("HOME", home)
			t.Setenv("SHELL", shell)
			do(t, shell, filepath.Join(home, p.file), p.text)
		})
	}
}

func write(t *testing.T, file, text string, mode os.FileMode) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(text), mode)); err != nil {
		t.Fatal(err)
	}
}

func TestVariablesOfEachShell(t *testing.T) {
	eachShell(t, func(t *testing.T, shell, profile, text string) {
		write(t, profile, text, 0o600)
		t.Setenv("GONE", "x")
		t.Setenv("KEPT", "of this process")
		found, by, err := Variables(t.Context(), []string{"GIVEN=1"}, []string{"NAMED", "GONE", "KEPT", "no name", "GIVEN", "PATH"}, 10*time.Second)
		if err != nil || by.Path != shell {
			t.Fatalf("%+v, %v", by, err)
		}
		if found["NAMED"] != "with a\nbreak" || found["GONE"] != "" || found["KEPT"] != "of this process" || found["no name"] != "" || found["GIVEN"] != "1" ||
			!strings.HasPrefix(found["PATH"], "/of/the/profile:") {
			t.Errorf("%q", found)
		}
	})
}

// What becomes the agent has the variables, the umask and the limits of a terminal, and nothing of the question.
func TestAProgramTakesAllOver(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	eachShell(t, func(t *testing.T, _, profile, text string) {
		write(t, profile, text, 0o600)
		t.Setenv("GONE", "x")
		t.Setenv("PWD", "/as/it/was")
		out, err := exec.Command(self, adoptArg, `printf '%s|' "$NAMED" "${GONE-}" "$(umask)" "$(ulimit -S -n)" "$(ulimit -S -c)"; env | grep -c SESSIONBAY_LOGIN`).Output()
		got := strings.Split(string(out), "|")
		if len(got) != 6 || got[0] != "with a\nbreak" || got[1] != "" || strings.TrimLeft(got[2], "0") != "27" || got[3] != "200" || got[4] != "0" || got[5] != "0\n" {
			t.Errorf("%q, %v", out, err)
		}
	})
}

// No profile, however broken, keeps an answer waiting for longer than it may, and none is taken for an answer.
func TestBrokenProfiles(t *testing.T) {
	eachShell(t, func(t *testing.T, shell, profile, _ string) {
		for text, want := range map[string]error{"exit 3\n": nil, "sleep 300\n": context.DeadlineExceeded, "kill -9 $$\n": nil} {
			if filepath.Base(shell) == "fish" {
				text = strings.Replace(text, "$$", "$fish_pid", 1)
			}
			write(t, profile, text, 0o600)
			began := time.Now()
			found, _, err := Variables(t.Context(), nil, []string{"PATH"}, time.Second)
			if filepath.Base(shell) == "zsh" { // then it is asked without the files of an interactive one
				if err != nil || found["PATH"] == "" {
					t.Errorf("%q: %q, %v", text, found, err)
				}
			} else if name := filepath.Base(shell); want == nil && (name == "fish" || name == "tcsh") && err == nil {
				if found["PATH"] == "" { // these end only the file at "exit"
					t.Errorf("%q: %q", text, found)
				}
			} else if err == nil || want != nil && !errors.Is(err, want) {
				t.Errorf("%q: %q, %v", text, found, err)
			}
			if took := time.Since(began); took > 8*time.Second {
				t.Errorf("%q took %s", text, took)
			}
		}
	})
}

// stub is a shell of the test, in a folder of its own.
func stub(t *testing.T, name, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	write(t, path, "#!/bin/sh\n"+script, 0o700)
	return path
}

func TestWhatHangsIsEnded(t *testing.T) {
	note := filepath.Join(t.TempDir(), "pid")
	t.Setenv("SHELL", stub(t, "bash", "sleep 300 & echo $! > '"+note+"'; wait\n"))
	if _, _, err := Variables(t.Context(), nil, []string{"PATH"}, time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(note)
	pid, bad := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || bad != nil {
		t.Fatal(err, bad)
	}
	for range 100 { // what it started too
		if stat, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output(); err != nil || strings.HasPrefix(strings.TrimSpace(string(stat)), "Z") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("what the profile hung in goes on")
}

// What a profile leaves running has our pipe open, and holds nobody up.
func TestAProfileThatLeavesSomethingRunning(t *testing.T) {
	t.Setenv("SHELL", stub(t, "bash", "sleep 4 &\nexec /bin/sh \"$@\"\n"))
	began := time.Now()
	if found, _, err := Variables(t.Context(), nil, []string{"PATH"}, 10*time.Second); err != nil || found["PATH"] == "" || time.Since(began) > 3*time.Second {
		t.Errorf("%q, %v after %s", found, err, time.Since(began))
	}
}

// Some /bin/sh drop variables that are no names, so the functions of bash must not go through one.
func TestExportedFunctions(t *testing.T) {
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Log("no bash here")
		return
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", shell)
	write(t, filepath.Join(home, ".bash_profile"), "greet() { echo hi; }\nexport -f greet\n", 0o600)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := Ask(t.Context(), self, Shell{}, 10*time.Second)
	if err != nil || !slices.ContainsFunc(state.Env, func(kv string) bool { return strings.HasPrefix(kv, "BASH_FUNC_greet") }) {
		t.Errorf("no function, %v", err)
	}
}

func TestEndlessNoise(t *testing.T) {
	began := time.Now()
	t.Setenv("SHELL", stub(t, "bash", "exec yes\n"))
	if _, _, err := Variables(t.Context(), nil, []string{"PATH"}, 10*time.Second); err == nil || time.Since(began) > 8*time.Second {
		t.Error("noise was taken for an answer")
	}
}

// A shell that nobody knows is asked as a login shell and, if it refuses that, without.
func TestAnUnknownShell(t *testing.T) {
	t.Setenv("SHELL", stub(t, "other", "[ \"$1\" = -l ] && exit 2\nexec /bin/sh \"$@\"\n"))
	if found, by, err := Variables(t.Context(), nil, []string{"PATH"}, 10*time.Second); err != nil || found["PATH"] == "" || len(by.Flags) != 0 {
		t.Errorf("%q by %+v, %v", found, by, err)
	}
}

func TestFind(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "zsh")
	write(t, plain, "", 0o600)
	other := Find("")
	if !usable(other) {
		t.Fatalf("found %q", other)
	}
	for env, want := range map[string]string{
		Sh: Sh, "sh": other, "/no/such/shell": other, "/usr/sbin/nologin": other, "/bin/false": other, plain: other, filepath.Dir(plain): other,
	} {
		if got := Find(env); got != want {
			t.Errorf("%q: %q, want %q", env, got, want)
		}
	}
	for _, goos := range []string{"linux", "darwin"} {
		if got := fallback(goos); !usable(got) {
			t.Errorf("%s: %q", goos, got)
		}
	}
	passwd := "root:x:0:0:root:/root:/bin/bash\nbroken:10\nme:x:10:10:Me,,,:/home/me:/usr/bin/fish\nnone:x:11:11::/:\n"
	for uid, want := range map[string]string{"10": "/usr/bin/fish", "11": "", "1": ""} {
		if got, found := inPasswd(passwd, uid); got != want || found != (uid != "1") {
			t.Errorf("%s: %q %v", uid, got, found)
		}
	}
}

func TestHowAShellIsStarted(t *testing.T) {
	for path, want := range map[string]string{
		"/bin/bash": "/bin/bash -l -c x", "/bin/zsh": "/bin/zsh -l -i -c x", "/bin/tcsh": "-tcsh -c x", "/usr/bin/fish": "/usr/bin/fish -l -c x", "/opt/nu": "/opt/nu -l -c x",
	} {
		shell := ways(path)[0]
		if got := strings.Join(shell.argv("x"), " "); got != want {
			t.Errorf("%s: %q", path, got)
		}
		if back := FromArgs(shell.Args()); back.Path != path || !slices.Equal(back.Flags, shell.Flags) {
			t.Errorf("%s: %+v", path, back)
		}
		if stays, flag := shell.Interactive(); stays != path || flag != "-l" {
			t.Errorf("%s: %q %q", path, stays, flag)
		}
		if slices.Contains(shell.Plain().Flags, "-i") {
			t.Errorf("%s: %+v", path, shell.Plain())
		}
	}
	for _, shell := range []Shell{{}, {Path: "/bin/bash", Flags: []string{"-l"}, Silent: true}} {
		if stays, flag := shell.Interactive(); stays != Sh || flag != "" {
			t.Errorf("%+v: %q %q", shell, stays, flag)
		}
	}
	if stays, flag := (Shell{Path: "/opt/other"}).Interactive(); stays != "/opt/other" || flag != "" {
		t.Errorf("%q %q", stays, flag)
	}
	if FromArgs(Shell{}.Args()).Path != "" {
		t.Error("no shell became one")
	}
}

func TestADamagedReport(t *testing.T) {
	for _, answer := range []string{"", "18", strings.Repeat("x\x00", 9)} {
		if s, err := parse(answer); err == nil {
			t.Errorf("%q: %+v", answer, s)
		}
	}
	for text, want := range map[string]bool{"1024 unlimited": true, "": false, "a b": false} {
		if limit, ok := readLimit(text); ok != want || ok && (limit.Cur != 1024 || limit.Max != unix.RLIM_INFINITY) {
			t.Errorf("%q: %+v %v", text, limit, ok)
		}
	}
}
