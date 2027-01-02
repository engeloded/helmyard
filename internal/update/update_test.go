package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		version, current string
		want             bool
	}{
		{"1.0.1", "1.0.0", true}, {"1.10.0", "1.9.9", true}, {"2.0.0", "1.99.99", true},
		{"1.0.0", "1.0.0", false}, {"0.9.9", "1.0.0", false}, {"1.9.0", "1.10.0", false},
		{"2.0.0", "dev", false}, {"2.0.0-rc1", "1.0.0", false}, {"v2.0.0", "1.0.0", false}, {"02.0.0", "1.0.0", false},
		{"2.0", "1.0.0", false}, {"", "1.0.0", false}, {"2.0.0", "", false}, {"9999999999.0.0", "1.0.0", false}, {"2.0.0\n", "1.0.0", false},
	} {
		if got := Newer(c.version, c.current); got != c.want {
			t.Errorf("%q after %q: %v", c.version, c.current, got)
		}
	}
}

func TestOnlyAServerOnThisMachineCanStandIn(t *testing.T) {
	if s, err := NewSource(""); err != nil || s.base != Repository || s.local {
		t.Errorf("%+v %v", s, err)
	}
	for _, bad := range []string{"https://evil.example", "http://evil.example", "http://localhost:80", "http://127.0.0.1.evil.example", "http://a@127.0.0.1", "x", "file:///x"} {
		if _, err := NewSource(bad); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	real, _ := NewSource("")
	for address, want := range map[string]bool{"https://objects.example/x": true, "http://github.com/x": false, "http://127.0.0.1/x": false} {
		req := httptest.NewRequest("GET", address, nil)
		if got := real.follow(req, nil) == nil; got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

type entry struct {
	name, content string
	kind          byte
}

func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var raw bytes.Buffer
	zipped := gzip.NewWriter(&raw)
	files := tar.NewWriter(zipped)
	for _, e := range entries {
		head := &tar.Header{Name: e.name, Mode: 0o755, Typeflag: e.kind, Size: int64(len(e.content))}
		if e.kind != tar.TypeReg {
			head.Size, head.Linkname = 0, "/etc/passwd"
		}
		if err := files.WriteHeader(head); err != nil {
			t.Fatal(err)
		}
		if e.kind == tar.TypeReg {
			if _, err := files.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

const inner = "sessionbay-1.1.0-linux-amd64/sessionbay"

// web serves an archive and checksums, and where the latest release leads.
func web(t *testing.T, packed []byte, sums, latest string) Source {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.UserAgent() != "sessionbay" || len(q.Cookies()) > 0 || q.Header.Get("Referer") != "" {
			t.Errorf("the server is told %v", q.Header)
		}
		switch q.URL.Path {
		case "/releases/latest":
			if latest != "" {
				w.Header().Set("Location", strings.ReplaceAll(latest, "HERE", "http://"+q.Host))
				w.WriteHeader(http.StatusFound)
				return
			}
			http.NotFound(w, q)
		case "/releases/download/v1.1.0/SHA256SUMS":
			http.Redirect(w, q, "/sums", http.StatusFound)
		case "/sums":
			_, _ = w.Write([]byte(sums))
		case "/releases/download/v1.1.0/sessionbay-1.1.0-linux-amd64.tar.gz":
			_, _ = w.Write(packed)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(server.Close)
	source, err := NewSource(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	source.keys = nil // signature_test.go is about them
	return source
}

func sumsOf(packed []byte) string {
	return fmt.Sprintf("%064d  other.tar.gz\n%x  sessionbay-1.1.0-linux-amd64.tar.gz\n", 0, sha256.Sum256(packed))
}

func TestLatest(t *testing.T) {
	for leads, want := range map[string]string{
		"HERE/releases/tag/v1.1.0": "1.1.0", "/releases/tag/v1.1.0": "1.1.0", "HERE/releases": "", "HERE/releases/tag/nightly": "",
		"HERE/releases/tag/v1.1.0/../x": "", "https://evil.example/releases/tag/v1.1.0": "", "": "",
	} {
		got, err := web(t, nil, "", leads).Latest(context.Background())
		if got != want || (err == nil) != (want != "") || errors.Is(err, ErrNoRelease) != (leads == "HERE/releases") {
			t.Errorf("%q: %q %v", leads, got, err)
		}
	}
}

func TestFetchTakesTheProgramWithTheRightChecksumOnly(t *testing.T) {
	good := archive(t, entry{"../../evil", "evil", tar.TypeReg}, entry{inner, "the program", tar.TypeReg})
	linked := archive(t, entry{inner, "", tar.TypeSymlink})
	for name, c := range map[string]struct {
		packed []byte
		sums   string
		says   string
	}{
		"good":            {good, sumsOf(good), ""},
		"other bytes":     {append(bytes.Clone(good), 0), sumsOf(good), "checksum"},
		"no checksum":     {good, "", "has no sessionbay-1.1.0-linux-amd64.tar.gz"},
		"a link":          {linked, sumsOf(linked), "there is no"},
		"nothing in it":   {archive(t), sumsOf(archive(t)), "there is no"},
		"no archive":      {[]byte("text"), sumsOf([]byte("text")), "unpack"},
		"sum of a prefix": {good, strings.ReplaceAll(sumsOf(good), "sessionbay-1.1.0", "x-sessionbay-1.1.0"), "has no"},
	} {
		dir := t.TempDir()
		to := filepath.Join(dir, "stage", "next")
		if err := os.Mkdir(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		err := web(t, c.packed, c.sums, "").Fetch(context.Background(), "1.1.0", "linux", "amd64", to)
		left, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
		if c.says != "" {
			if err == nil || !strings.Contains(err.Error(), c.says) || len(left) != 0 {
				t.Errorf("%s: %v, left %q", name, err, left)
			}
			continue
		}
		raw, _ := os.ReadFile(to)
		if err != nil || string(raw) != "the program" || len(left) != 1 {
			t.Errorf("%s: %v %q %q", name, err, raw, left)
		}
	}
	if err := web(t, good, sumsOf(good), "").Fetch(context.Background(), "../1.1.0", "linux", "amd64", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Error("a version that is none was fetched")
	}
}

func TestTheRecord(t *testing.T) {
	dir := t.TempDir()
	if job, err := Last(dir); job != nil || err != nil {
		t.Fatalf("%+v %v", job, err)
	}
	r, err := Begin(dir, "1.0.0", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Begin(dir, "1.0.0", "1.1.0"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second one: %v", err)
	}
	if job, err := Last(dir); err != nil || !job.Running || job.Phase != Downloading || job.To != "1.1.0" {
		t.Errorf("%+v %v", job, err)
	}
	// The process ended without a word.
	if err := errors.Join(r.lock.Close(), r.operation.Close()); err != nil {
		t.Fatal(err)
	}
	if job, err := Last(dir); err != nil || job.Running || job.Phase != Failed || job.Error == "" {
		t.Errorf("%+v %v", job, err)
	}
	if r, err = Begin(dir, "1.0.0", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := r.End(WentBack, errors.New("why")); err != nil {
		t.Fatal(err)
	}
	if job, err := Last(dir); err != nil || job.Running || job.Phase != WentBack || job.Error != "why" {
		t.Errorf("%+v %v", job, err)
	}
}

func TestTheWatcherOffersAndStartsWhatWasApproved(t *testing.T) {
	ctx := context.Background()
	var launched []string
	var ended func(error)
	var notReady error
	w := NewWatcher(Options{
		Current: "1.0.0", Check: true, Source: web(t, nil, "", "HERE/releases/tag/v1.1.0"), DataDir: t.TempDir(),
		Ready:  func(context.Context) error { return notReady },
		Launch: func(v string, e func(error)) error { launched, ended = append(launched, v), e; return nil },
	})
	now := time.Now()
	w.now = func() time.Time { return now }
	if w.isDue() || w.Status().Offer != nil {
		t.Error("asked at once")
	}
	if err := w.Start(ctx, "1.1.0"); !errors.Is(err, ErrNotOffered) {
		t.Errorf("before it was offered: %v", err)
	}
	if err := w.Look(ctx); err != nil {
		t.Fatal(err)
	}
	if o := w.Status().Offer; o == nil || o.Version != "1.1.0" || !strings.HasSuffix(o.Notes, "/releases/tag/v1.1.0") {
		t.Errorf("%+v", o)
	}
	now = now.Add(CheckEvery - time.Minute)
	if w.isDue() {
		t.Error("asked again too early")
	}
	now = now.Add(2 * time.Minute)
	if !w.isDue() {
		t.Error("not asked again")
	}
	notReady = errors.New("no service")
	if err := w.Start(ctx, "1.1.0"); !errors.Is(err, ErrByHand) || !strings.Contains(err.Error(), "no service") {
		t.Errorf("%v", err)
	}
	if err := w.Look(ctx); err != nil || w.Status().ByHand != "no service" {
		t.Errorf("%v %+v", err, w.Status())
	}
	notReady = nil
	if err := w.Start(ctx, "1.0.9"); !errors.Is(err, ErrNotOffered) || len(launched) != 0 {
		t.Errorf("another version: %v %q", err, launched)
	}
	if err := w.Start(ctx, "1.1.0"); err != nil || len(launched) != 1 || !w.Status().Job.Running {
		t.Fatalf("%v %q", err, launched)
	}
	if err := w.Start(ctx, "1.1.0"); !errors.Is(err, ErrBusy) {
		t.Errorf("twice: %v", err)
	}
	ended(errors.New("exit status 1"))
	if job := w.Status().Job; job.Running || job.Phase != Failed || !strings.Contains(job.Error, "update/log") {
		t.Errorf("%+v", job)
	}
}

func TestNoOlderVersionAndNoWebsiteAreNoOffer(t *testing.T) {
	for _, leads := range []string{"HERE/releases/tag/v1.0.0", "HERE/releases/tag/v0.9.0", "HERE/releases"} {
		w := NewWatcher(Options{Current: "1.0.0", Source: web(t, nil, "", leads), DataDir: t.TempDir()})
		if err := w.Look(context.Background()); err != nil || w.Status().Offer != nil || w.Status().CheckedAt == nil {
			t.Errorf("%s: %v %+v", leads, err, w.Status())
		}
	}
	w := NewWatcher(Options{Current: "1.0.0", Source: web(t, nil, "", ""), DataDir: t.TempDir()})
	if err := w.Look(context.Background()); err == nil || w.Status().Error == "" {
		t.Errorf("%v", err)
	}
	// Turned off, it ends without a question.
	done := make(chan struct{})
	go func() { w.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("it looks although that is turned off")
	}
}
