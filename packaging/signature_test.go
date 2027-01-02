package packaging_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const keyFile = "internal/update/release-keys"

// signer is a key for one test, without a passphrase.
type signer struct{ file, public string }

func newKey(t *testing.T) signer {
	t.Helper()
	file := filepath.Join(t.TempDir(), "key")
	command(t, ".", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", file)
	public, err := os.ReadFile(file + ".pub")
	check(t, err)
	return signer{file, string(public)}
}

// sign does what sign-release.sh does to the checksums in a folder.
func (k signer) sign(t *testing.T, dir string) { k.signAs(t, dir, "sessionbay-release") }

func (k signer) signAs(t *testing.T, dir, namespace string) {
	t.Helper()
	sums := filepath.Join(dir, "SHA256SUMS")
	_ = os.Remove(sums + ".sig") // there is none at first
	command(t, dir, "ssh-keygen", "-q", "-Y", "sign", "-f", k.file, "-n", namespace, sums)
}

// installer is install.sh as release.sh makes it.
func installer(t *testing.T, dir, keys string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "install.sh"))
	check(t, err)
	if strings.Count(string(raw), "'@RELEASE_KEYS@'") != 1 {
		t.Fatal("install.sh has no place for the keys")
	}
	file := filepath.Join(dir, "web-install.sh")
	write(t, file, strings.Replace(string(raw), "@RELEASE_KEYS@", strings.TrimSpace(keys), 1), 0o600)
	return file
}

// smallRelease is one whose installer only says that it ran.
func smallRelease(t *testing.T, dir, version string) {
	t.Helper()
	var sums strings.Builder
	for _, system := range []string{"darwin-amd64", "darwin-arm64", "linux-amd64"} {
		name, script := "sessionbay-"+version+"-"+system, "echo it ran\n"
		var packed bytes.Buffer
		zipped := gzip.NewWriter(&packed)
		files := tar.NewWriter(zipped)
		check(t, files.WriteHeader(&tar.Header{Name: name + "/install.sh", Mode: 0o755, Typeflag: tar.TypeReg, Size: int64(len(script))}))
		_, err := files.Write([]byte(script))
		check(t, err)
		check(t, files.Close())
		check(t, zipped.Close())
		write(t, filepath.Join(dir, name+".tar.gz"), packed.String(), 0o600)
		fmt.Fprintf(&sums, "%x  %s.tar.gz\n", sha256.Sum256(packed.Bytes()), name)
	}
	write(t, filepath.Join(dir, "install.sh"), "installer", 0o600)
	fmt.Fprintf(&sums, "%x  install.sh\n", sha256.Sum256([]byte("installer")))
	scripts, err := filepath.Glob("migrate-*.sh")
	check(t, err)
	for _, script := range scripts {
		write(t, filepath.Join(dir, script), "moves", 0o600)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256([]byte("moves")), script)
	}
	write(t, filepath.Join(dir, "SHA256SUMS"), sums.String(), 0o600)
}

func change(t *testing.T, file, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	check(t, err)
	changed := strings.ReplaceAll(string(raw), from, to)
	if changed == string(raw) {
		t.Fatalf("%s has no %q", file, from)
	}
	check(t, os.WriteFile(file, []byte(changed), 0o600))
}

func TestInstallTakesSignedReleasesOnly(t *testing.T) {
	if runtime.GOOS == "linux" && runtime.GOARCH != "amd64" {
		t.Skip("there is no release for this system")
	}
	main, spare, stranger := newKey(t), newKey(t), newKey(t)
	trusted := main.public + spare.public
	archive := "sessionbay-1.2.0-" + target + ".tar.gz"
	for name, c := range map[string]struct {
		keys      string
		installed string
		prepare   func(dir string)
		says      string // empty when it installs
	}{
		"main key":                         {trusted, "", func(dir string) { main.sign(t, dir) }, ""},
		"spare key":                        {trusted, "", func(dir string) { spare.sign(t, dir) }, ""},
		"no keys yet":                      {"", "", func(string) {}, ""},
		"another key":                      {trusted, "", func(dir string) { stranger.sign(t, dir) }, "signature of the release is not valid"},
		"another purpose":                  {trusted, "", func(dir string) { main.signAs(t, dir, "file") }, "signature of the release is not valid"},
		"no signature":                     {trusted, "", func(string) {}, "cannot download"},
		"changed checksums":                {trusted, "", func(dir string) { main.sign(t, dir); change(t, filepath.Join(dir, "SHA256SUMS"), "a", "b") }, "signature of the release is not valid"},
		"changed archive":                  {trusted, "", func(dir string) { main.sign(t, dir); write(t, filepath.Join(dir, archive), "x", 0o600) }, "the checksum of"},
		"an older release":                 {trusted, "1.10.0", func(dir string) { main.sign(t, dir) }, "the release 1.2.0 is older"},
		"the same release":                 {trusted, "1.2.0", func(dir string) { main.sign(t, dir) }, ""},
		"after an older one":               {trusted, "1.1.9", func(dir string) { main.sign(t, dir) }, ""},
		"an older one than the prerelease": {trusted, "1.3.0-rc.1", func(dir string) { main.sign(t, dir) }, "the release 1.2.0 is older"},
		"the release after its prerelease": {trusted, "1.2.0-rc.1", func(dir string) { main.sign(t, dir) }, ""},
		"the source itself":                {"@RELEASE_KEYS@", "", func(dir string) { main.sign(t, dir) }, "the source of the installer"},
	} {
		t.Run(name, func(t *testing.T) {
			web := &releases{dir: t.TempDir(), agents: make(chan string, 100)}
			web.latest.Store("1.2.0")
			smallRelease(t, filepath.Join(web.dir, "1.2.0"), "1.2.0")
			c.prepare(filepath.Join(web.dir, "1.2.0"))
			server := httptest.NewServer(web)
			defer server.Close()
			home := t.TempDir()
			if c.installed != "" {
				write(t, filepath.Join(home, ".local", "bin", "sessionbay"), "#!/bin/sh\necho 'sessionbay "+c.installed+" (commit x)'\n", 0o700)
			}
			cmd := exec.Command("/bin/sh", installer(t, home, c.keys))
			cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "PATH=" + os.Getenv("PATH"), "SESSIONBAY_RELEASES_URL=" + server.URL}
			raw, err := cmd.CombinedOutput()
			ran := strings.Contains(string(raw), "it ran")
			if c.says == "" && (err != nil || !ran) || c.says != "" && (err == nil || ran || !strings.Contains(string(raw), c.says)) {
				t.Errorf("%v: %s", err, raw)
			}
		})
	}
}

// fakeGh stands in for GitHub: the assets of the draft are in assets/, the keys of each tag in keys/.
const fakeGh = `#!/bin/sh
echo "$*" >>"$STATE/calls"
case "$1 $2" in
"release view") cat "$STATE/draft" ;;
"release download") cp "$STATE/assets/"* "$5" ;;
"release list") cat "$STATE/list" ;;
"release upload") cp "$4" "$STATE/assets/" ;;
"release edit") ;;
"api --silent")
	[ ! -f "$STATE/refused" ] || { echo "gh: Update is not a fast forward (HTTP 422)" >&2; exit 1; } ;;
"api -H")
	file=$STATE/keys/${4##*ref=}
	[ -f "$file" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
	cat "$file" ;;
api*) cat "$STATE/commit" ;;
*) exit 1 ;;
esac
`

// moveRelease is how the branch release is moved to a commit: without force.
func moveRelease(commit string) string {
	return "api --silent --method PATCH repos/engeloded/sessionbay/git/refs/heads/release -f sha=" + commit + " -F force=false"
}

// signClone is a clone with the script and a build that takes its files from $STATE/built.
func signClone(t *testing.T, tag string) (dir, commit string) {
	t.Helper()
	dir = t.TempDir()
	script, err := os.ReadFile("sign-release.sh")
	check(t, err)
	write(t, filepath.Join(dir, "packaging", "sign-release.sh"), string(script), 0o700)
	scripts, err := filepath.Glob("migrate-*.sh")
	check(t, err)
	for _, name := range scripts {
		write(t, filepath.Join(dir, "packaging", name), "moves", 0o600)
	}
	write(t, filepath.Join(dir, "Makefile"), "release:\n\tcp -R \"$$STATE/built\" dist\n\techo $(VERSION) >\"$$STATE/version\"\n", 0o600)
	command(t, dir, "git", "init", "-q")
	command(t, dir, "git", "add", "-A")
	command(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "one")
	command(t, dir, "git", "tag", tag)
	return dir, strings.TrimSpace(command(t, dir, "git", "rev-parse", "HEAD"))
}

// What GitHub holds is signed only when the maintainer's own build gives the same.
func TestSignReleaseBuildsItAgain(t *testing.T) {
	key := newKey(t)
	for name, c := range map[string]struct {
		options []string
		answer  string
		prepare func(clone, state string)
		says    string
		signs   bool
	}{
		"the same": {nil, "", nil, "exactly what", true},
		"another program, with fitting checksums": {nil, "", func(_, state string) {
			check(t, os.RemoveAll(filepath.Join(state, "built")))
			smallRelease(t, filepath.Join(state, "built"), "1.2.0")
			change(t, filepath.Join(state, "built", "SHA256SUMS"), "a", "b")
		}, "do not trust the draft", false},
		"a moved tag": {nil, "", func(_, state string) {
			write(t, filepath.Join(state, "commit"), strings.Repeat("0", 40), 0o600)
		}, "somebody moved the tag", false},
		"no tag here": {nil, "", func(clone, _ string) { command(t, clone, "git", "tag", "-d", "v1.2.0") }, "has no tag v1.2.0", false},
		"the build fails": {nil, "", func(_, state string) {
			check(t, os.RemoveAll(filepath.Join(state, "built")))
		}, "the build of v1.2.0 failed", false},
		"not built, confirmed":       {[]string{"--no-rebuild"}, "unchecked\n", nil, "WARNING: --no-rebuild", true},
		"not built, not confirmed":   {[]string{"--no-rebuild"}, "yes\n", nil, "nothing was signed", false},
		"not a clone, no answer":     {nil, "", func(clone, _ string) { check(t, os.RemoveAll(filepath.Join(clone, ".git"))) }, "not in a clone", false},
		"not a clone, but confirmed": {nil, "unchecked\n", func(clone, _ string) { check(t, os.RemoveAll(filepath.Join(clone, ".git"))) }, "not in a clone", true},
	} {
		t.Run(name, func(t *testing.T) {
			clone, commit := signClone(t, "v1.2.0")
			state, stub := signState(t, "v1.2.0", commit)
			keys := key.public + newKey(t).public
			write(t, filepath.Join(state, "list"), "v1.1.0\n", 0o600)
			write(t, filepath.Join(state, "keys", "v1.1.0"), keys, 0o600)
			write(t, filepath.Join(state, "keys", "v1.2.0"), keys, 0o600)
			if c.prepare != nil {
				c.prepare(clone, state)
			}
			raw, err := runSign(clone, state, stub, c.answer, append(c.options, "v1.2.0", key.file)...)
			_, unsigned := os.Stat(filepath.Join(state, "assets", "SHA256SUMS.sig"))
			if (err == nil) != c.signs || (unsigned == nil) != c.signs || !strings.Contains(raw, c.says) {
				t.Errorf("%v: %s", err, raw)
			}
		})
	}
}

// signState is what the stand-in for GitHub has, with a draft that is equal to what is built.
func signState(t *testing.T, tag, commit string) (state, stub string) {
	t.Helper()
	state, stub = t.TempDir(), t.TempDir()
	write(t, filepath.Join(stub, "gh"), fakeGh, 0o700)
	for _, name := range []string{"go", "node", "npm"} {
		write(t, filepath.Join(stub, name), "#!/bin/sh\n", 0o700)
	}
	write(t, filepath.Join(state, "draft"), "true\n", 0o600)
	write(t, filepath.Join(state, "commit"), commit+"\n", 0o600)
	for _, dir := range []string{"assets", "built"} {
		smallRelease(t, filepath.Join(state, dir), strings.TrimPrefix(tag, "v"))
	}
	return state, stub
}

func runSign(clone, state, stub, answer string, args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(clone, "packaging", "sign-release.sh"), args...)
	cmd.Stdin = strings.NewReader(answer)
	cmd.Env = []string{"HOME=" + state, "TMPDIR=" + state, "STATE=" + state, "PATH=" + stub + ":" + os.Getenv("PATH")}
	raw, err := cmd.CombinedOutput()
	return string(raw), err
}

func TestSignRelease(t *testing.T) {
	main, spare, next, stranger := newKey(t), newKey(t), newKey(t), newKey(t)
	trusted := main.public + spare.public
	const published = "--draft=false --prerelease=false --latest=true"
	for name, c := range map[string]struct {
		tag, list, before, keys string
		key                     signer
		answer                  string
		prepare                 func(assets string)
		says, edit              string // the end of what publishes it, or empty when nothing may
	}{
		"main key":           {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", nil, "signed and published", published},
		"spare key":          {"v1.2.0", "v1.1.0\n", trusted, trusted, spare, "", nil, "signed and published", published},
		"fix of an old one":  {"v1.2.0", "v1.10.0\nv1.1.0\n", trusted, trusted, main, "", nil, "signed and published", "--prerelease=false --latest=false"},
		"prerelease":         {"v1.2.0-rc.1", "v1.1.0\n", trusted, trusted, main, "", nil, "signed and published", "--prerelease=true --latest=false"},
		"first with keys":    {"v1.2.0", "", "", trusted, main, "yes\n", nil, "signed and published", published},
		"new spare":          {"v1.2.0", "v1.1.0\n", trusted, spare.public + next.public, spare, "yes\n", nil, "signed and published", published},
		"keys not confirmed": {"v1.2.0", "v1.1.0\n", trusted, spare.public + next.public, spare, "", nil, "changes the keys", ""},
		"new key too early":  {"v1.2.0", "v1.1.0\n", trusted, spare.public + next.public, next, "yes\n", nil, "v1.1.0 does not trust this key", ""},
		"key taken out":      {"v1.2.0", "v1.1.0\n", trusted, spare.public + next.public, main, "yes\n", nil, "itself does not trust this key", ""},
		"stranger's key":     {"v1.2.0", "v1.1.0\n", trusted, trusted, stranger, "", nil, "does not trust this key", ""},
		"no keys":            {"v1.2.0", "v1.1.0\n", "", "# none\n", main, "", nil, "has no key", ""},
		"no version":         {"1.2.0", "", trusted, trusted, main, "", nil, "give the tag", ""},
		"changed archive": {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", func(assets string) {
			write(t, filepath.Join(assets, "sessionbay-1.2.0-linux-amd64.tar.gz"), "x", 0o600)
		}, "does not have its checksum", ""},
		"files of another version": {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", func(assets string) {
			check(t, os.RemoveAll(assets))
			smallRelease(t, assets, "1.1.0")
		}, "not just the files of 1.2.0", ""},
		"checksums of another version": {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", func(assets string) {
			change(t, filepath.Join(assets, "SHA256SUMS"), "1.2.0", "1.1.0")
		}, "does not name just the files of 1.2.0", ""},
		"one file more": {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", func(assets string) {
			write(t, filepath.Join(assets, "more"), "x", 0o600)
		}, "not just the files", ""},
		"published": {"v1.2.0", "v1.1.0\n", trusted, trusted, main, "", func(assets string) {
			write(t, filepath.Join(assets, "..", "draft"), "false\n", 0o600)
		}, "published already", ""},
	} {
		t.Run(name, func(t *testing.T) {
			clone, commit := signClone(t, c.tag)
			state, stub := signState(t, c.tag, commit)
			write(t, filepath.Join(state, "list"), c.list, 0o600)
			write(t, filepath.Join(state, "keys", c.tag), c.keys, 0o600)
			if c.before != "" {
				for _, tag := range strings.Fields(c.list) {
					write(t, filepath.Join(state, "keys", tag), c.before, 0o600)
				}
			}
			assets := filepath.Join(state, "assets")
			if c.prepare != nil {
				c.prepare(assets)
			}
			raw, err := runSign(clone, state, stub, c.answer, c.tag, c.key.file)
			if (err == nil) != (c.edit != "") || !strings.Contains(raw, c.says) {
				t.Errorf("%v: %s", err, raw)
			}
			calls, _ := os.ReadFile(filepath.Join(state, "calls")) // none when it ended before
			// Only what becomes the latest release moves the branch, and only once it is published.
			last := c.edit
			if strings.Contains(c.edit, "--latest=true") {
				last = moveRelease(commit)
			} else if strings.Contains(string(calls), "git/refs") {
				t.Errorf("it moved the branch release: %s", calls)
			}
			_, unsigned := os.Stat(filepath.Join(assets, "SHA256SUMS.sig"))
			if c.edit == "" {
				if strings.Contains(string(calls), "release edit") || unsigned == nil {
					t.Errorf("it published: %s", calls)
				}
			} else if !strings.Contains(string(calls), c.edit+"\n") || !strings.HasSuffix(string(calls), last+"\n") || unsigned != nil {
				t.Errorf("it called %s", calls)
			}
		})
	}
}

// The release is out by then, so a branch that does not move is no failure of the script.
func TestSignReleaseSaysHowToMoveTheBranch(t *testing.T) {
	key := newKey(t)
	clone, commit := signClone(t, "v1.2.0")
	state, stub := signState(t, "v1.2.0", commit)
	write(t, filepath.Join(state, "list"), "v1.1.0\n", 0o600)
	write(t, filepath.Join(state, "keys", "v1.1.0"), key.public, 0o600)
	write(t, filepath.Join(state, "keys", "v1.2.0"), key.public, 0o600)
	write(t, filepath.Join(state, "refused"), "", 0o600)
	raw, err := runSign(clone, state, stub, "", "v1.2.0", key.file)
	published := strings.Index(raw, "v1.2.0 is signed and published.")
	byHand := strings.Index(raw, "git fetch origin && git push origin "+commit+":refs/heads/release")
	if err != nil || published < 0 || byHand < published {
		t.Errorf("%v: %s", err, raw)
	}
	calls, _ := os.ReadFile(filepath.Join(state, "calls"))
	if !strings.Contains(string(calls), "--draft=false") || strings.Contains(string(calls), "--draft=true") ||
		strings.Contains(string(calls), "release delete") {
		t.Errorf("it called %s", calls)
	}
}
