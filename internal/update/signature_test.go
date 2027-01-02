package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestTheReleaseKeysAreNoneOrTwo(t *testing.T) {
	keys, err := parseKeys(releaseKeys)
	if err != nil || len(keys) == 1 {
		t.Errorf("%d keys, %v: there has to be a spare one", len(keys), err)
	}
}

// testKey is a real key of ssh-keygen, which also signs, so that the formats are compared too.
func testKey(t *testing.T, kind string) (file, public string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	file = filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", kind, "-N", "", "-C", "test", "-f", file).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, err := os.ReadFile(file + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return file, string(raw)
}

func signWith(t *testing.T, key, message string, options ...string) string {
	t.Helper()
	cmd := exec.Command("ssh-keygen", append([]string{"-q", "-Y", "sign", "-f", key}, options...)...)
	cmd.Stdin = strings.NewReader(message)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestOnlyEd25519KeysAreRead(t *testing.T) {
	_, good := testKey(t, "ed25519")
	_, other := testKey(t, "ecdsa")
	if keys, err := parseKeys("# text\n\n" + good + good); err != nil || len(keys) != 2 {
		t.Errorf("%d %v", len(keys), err)
	}
	for _, bad := range []string{good + "text\n", other, "ssh-ed25519 AAAA\n", `command="x" ` + good} {
		if keys, err := parseKeys(bad); err == nil {
			t.Errorf("%q gave %d keys", bad, len(keys))
		}
	}
}

func TestFetchTakesSignedReleasesOnly(t *testing.T) {
	main, mainPublic := testKey(t, "ed25519")
	spare, sparePublic := testKey(t, "ed25519")
	stranger, _ := testKey(t, "ed25519")
	keys, err := parseKeys(mainPublic + sparePublic)
	if err != nil {
		t.Fatal(err)
	}
	packed := archive(t, entry{inner, "the program", '0'})
	sums := sumsOf(packed)
	older := strings.ReplaceAll(sums, "1.1.0", "1.0.0")
	release := []string{"-n", "sessionbay-release"}
	good := signWith(t, main, sums, release...)
	for name, c := range map[string]struct {
		keys            []ssh.PublicKey
		sums, signature string
		says            string
	}{
		"main key":          {keys, sums, good, ""},
		"spare key":         {keys, sums, signWith(t, spare, sums, release...), ""},
		"sha256":            {keys, sums, signWith(t, main, sums, append(release, "-O", "hashalg=sha256")...), ""},
		"no keys yet":       {nil, sums, "", ""},
		"another key":       {keys, sums, signWith(t, stranger, sums, release...), "not one that this SessionBay trusts"},
		"another purpose":   {keys, sums, signWith(t, main, sums, "-n", "file"), "not made for a release"},
		"changed checksums": {keys, sums + "\n", good, "does not fit"},
		"no signature":      {keys, sums, "", "404"},
		"text":              {keys, sums, "text", "no signature"},
		"cut off":           {keys, sums, "-----BEGIN SSH SIGNATURE-----\nU1NIU0lHAAAAAQ==\n-----END SSH SIGNATURE-----\n", "cannot be read"},
		"an older release":  {keys, older, signWith(t, main, older, release...), "not those of 1.1.0"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			answer := map[string]string{"SHA256SUMS": c.sums, "SHA256SUMS.sig": c.signature,
				"sessionbay-1.1.0-linux-amd64.tar.gz": string(packed)}[filepath.Base(q.URL.Path)]
			if answer == "" {
				http.NotFound(w, q)
				return
			}
			_, _ = w.Write([]byte(answer))
		}))
		source := Source{base: server.URL, local: true, keys: c.keys}
		to := filepath.Join(t.TempDir(), "next")
		err := source.Fetch(context.Background(), "1.1.0", "linux", "amd64", to)
		server.Close()
		_, missing := os.Stat(to)
		if (err == nil) != (c.says == "") || (missing == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, file: %v", name, err, missing)
		}
	}
}
