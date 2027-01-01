package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	// Repository is where the releases are.
	Repository = "https://github.com/engeloded/sessionbay"
	// SourceEnv names another place, for tests: only one on this machine is taken.
	SourceEnv = "SESSIONBAY_RELEASES_URL"

	userAgent    = "sessionbay"
	askTimeout   = 30 * time.Second
	fetchTimeout = 15 * time.Minute
	maxRedirects = 10
	maxSums      = 64 << 10
	maxArchive   = 200 << 20
	maxProgram   = 500 << 20
	programName  = "sessionbay"
)

// ErrNoRelease means that nothing was released yet.
var ErrNoRelease = errors.New("there is no release yet")

// Source is where releases come from.
type Source struct {
	base  string
	local bool
	keys  []ssh.PublicKey // one of them must have signed a release; without any, none is signed
}

// NewSource is the repository, or with an address the server of a test on this machine.
func NewSource(address string) (Source, error) {
	keys, err := parseKeys(releaseKeys)
	if err != nil {
		return Source{}, err
	}
	if address == "" {
		return Source{base: Repository, keys: keys}, nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || !loopback(u) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Source{}, fmt.Errorf("$%s is for tests: it needs an address such as http://127.0.0.1:8000", SourceEnv)
	}
	return Source{base: strings.TrimRight(address, "/"), local: true, keys: keys}, nil
}

func loopback(u *url.URL) bool {
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

// Notes is the page with the release notes of a version.
func (s Source) Notes(version string) string { return s.base + "/releases/tag/v" + version }

func (s Source) allowed(r *http.Request) error {
	if r.URL.Scheme == "https" || s.local && r.URL.Scheme == "http" && loopback(r.URL) {
		return nil
	}
	return errors.New("only https is allowed")
}

// get asks for an address. The caller closes the body.
func (s Source) get(ctx context.Context, address string, redirect func(*http.Request, []*http.Request) error) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if err := s.allowed(req); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	client := http.Client{CheckRedirect: redirect}
	return client.Do(req)
}

func (s Source) follow(r *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	r.Header.Del("Referer")
	return s.allowed(r)
}

// Latest is the version of the newest release. GitHub tells it by where its page of the latest
// release leads, which needs neither an account nor its API.
func (s Source) Latest(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	res, err := s.get(ctx, s.base+"/releases/latest", func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse })
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	to, err := res.Location()
	if err != nil {
		return "", fmt.Errorf("the server answered %s", res.Status)
	}
	if to.String() == s.base+"/releases" {
		return "", ErrNoRelease
	}
	version, ok := strings.CutPrefix(to.String(), s.Notes(""))
	if !ok || !IsRelease(version) {
		return "", errors.New("the newest release has no version of the form x.y.z")
	}
	return version, nil
}

// Fetch puts the program of a release for the system at the path to, which must not exist. It is
// only written when the archive has the checksum that the release names, and when a trusted key signed
// the checksums of this very version.
func (s Source) Fetch(ctx context.Context, version, goos, arch, to string) (err error) {
	if !IsRelease(version) {
		return fmt.Errorf("%q is not the version of a release", version)
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	folder := "sessionbay-" + version + "-" + goos + "-" + arch
	name, from := folder+".tar.gz", s.base+"/releases/download/v"+version+"/"
	sums, err := s.checksums(ctx, from, version)
	if err != nil {
		return err
	}
	want, err := sumOf(sums, name)
	if err != nil {
		return err
	}
	archive := to + ".tar.gz"
	defer func() { err = errors.Join(err, removeIfThere(archive)) }()
	got, err := s.download(ctx, from+name, archive)
	if err != nil {
		return fmt.Errorf("download %s: %w", name, err)
	}
	if got != want {
		return fmt.Errorf("the checksum of %s is %s and not %s", name, got, want)
	}
	if err := unpack(archive, folder+"/"+programName, to); err != nil {
		return errors.Join(fmt.Errorf("unpack %s: %w", name, err), removeIfThere(to))
	}
	return nil
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var sumLine = regexp.MustCompile(`^([0-9a-f]{64}) [ *]([^/]+)$`)

// checksums are those of a release, of which nothing is used before the signature is verified.
func (s Source) checksums(ctx context.Context, from, version string) ([]byte, error) {
	sums, err := s.small(ctx, from+"SHA256SUMS")
	if err != nil {
		return nil, fmt.Errorf("download the checksums: %w", err)
	}
	if len(s.keys) > 0 {
		signature, err := s.small(ctx, from+"SHA256SUMS.sig")
		if err != nil {
			return nil, fmt.Errorf("download the signature of the release, without which it is not installed: %w", err)
		}
		if err := verify(s.keys, sums, signature); err != nil {
			return nil, fmt.Errorf("the signature of the release is not valid, so it is not installed: %w", err)
		}
	}
	// The names of the archives have the version. So the signed checksums of an older release
	// cannot be passed off as those of a newer one.
	for line := range strings.Lines(string(sums)) {
		m := sumLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m != nil && strings.HasPrefix(m[2], "sessionbay-") && !strings.HasPrefix(m[2], "sessionbay-"+version+"-") {
			return nil, fmt.Errorf("the checksums are not those of %s: they name %s", version, m[2])
		}
	}
	return sums, nil
}

// small downloads a short text.
func (s Source) small(ctx context.Context, address string) ([]byte, error) {
	res, err := s.get(ctx, address, s.follow)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxSums))
}

// sumOf is the checksum that the release names for a file.
func sumOf(sums []byte, name string) (string, error) {
	for line := range strings.Lines(string(sums)) {
		if m := sumLine.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil && m[2] == name {
			return m[1], nil
		}
	}
	return "", fmt.Errorf("the release has no %s", name)
}

// download writes a new file and returns its checksum.
func (s Source) download(ctx context.Context, address, to string) (sum string, err error) {
	res, err := s.get(ctx, address, s.follow)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the server answered %s", res.Status)
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	hash := sha256.New()
	if err := copyAtMost(io.MultiWriter(f, hash), res.Body, maxArchive); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyAtMost(to io.Writer, from io.Reader, most int64) error {
	n, err := io.Copy(to, io.LimitReader(from, most+1))
	if err == nil && n > most {
		err = errors.New("it is too large")
	}
	return err
}

// unpack takes the one program out of the archive. No name in the archive becomes a path here.
func unpack(archive, name, to string) (err error) {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	zipped, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	files := tar.NewReader(zipped)
	for {
		head, err := files.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("there is no %s in it", name)
		}
		if err != nil {
			return err
		}
		if head.Name == name && head.Typeflag == tar.TypeReg {
			return writeProgram(to, files)
		}
	}
}

func writeProgram(to string, from io.Reader) (err error) {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	return copyAtMost(out, from, maxProgram)
}
