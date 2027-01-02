package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/editor"
)

// editorHost has a fake systemd and a server with a tiny fake program in place of Microsoft's.
type editorHost struct {
	downloads atomic.Int32
	// wait holds each download until it is closed or the request ends.
	wait chan struct{}
	// cut says that a held download saw its request end.
	cut chan struct{}
	pin editor.Pin
}

func (r *rig) editorHost() *editorHost {
	r.t.Helper()
	h := &editorHost{cut: make(chan struct{}, 1)}
	var raw bytes.Buffer
	zipped := gzip.NewWriter(&raw)
	files := tar.NewWriter(zipped)
	r.check(files.WriteHeader(&tar.Header{Name: "code", Mode: 0o755, Size: 4, Typeflag: tar.TypeReg}))
	_, err := files.Write([]byte("fake"))
	r.check(errors.Join(err, files.Close(), zipped.Close()))
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		h.downloads.Add(1)
		if h.wait != nil {
			select {
			case <-h.wait:
			case <-q.Context().Done():
				h.cut <- struct{}{}
				return
			}
		}
		_, _ = w.Write(raw.Bytes())
	}))
	r.t.Cleanup(web.Close)
	run, err := os.MkdirTemp("", "hy") // short, for the socket's path
	r.check(err)
	r.t.Cleanup(func() { _ = os.RemoveAll(run) })
	var server *http.Server
	stop := func() {
		if server != nil {
			_ = server.Close()
		}
	}
	r.t.Cleanup(stop)
	systemd := func(_ context.Context, name string, args ...string) (string, error) {
		switch args[1] {
		case "is-system-running":
			return "running\n", nil
		case "restart":
			stop()
			dir := filepath.Join(run, "sessionbay-editor")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return "", err
			}
			l, err := net.Listen("unix", filepath.Join(dir, "editor.sock"))
			if err != nil {
				return "", err
			}
			server = &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
			go func(s *http.Server) { _ = s.Serve(l) }(server)
		case "disable", "stop":
			stop()
		}
		return "", nil
	}
	sum := sha256.Sum256(raw.Bytes())
	h.pin = editor.Pin{Version: "1.2.3", Commit: "abc", SHA256: map[string]string{"cli-linux-x64": hex.EncodeToString(sum[:])}}
	r.server.cfg.Editor = func(out io.Writer) *editor.Editor {
		return &editor.Editor{Home: filepath.Join(r.dir, "home"), DataDir: r.dir, RuntimeDir: run, OS: "linux", Arch: "amd64", Run: systemd, Out: out,
			Pin: h.pin, Downloads: web.URL, Client: web.Client(), Timeout: 5 * time.Second, Poll: 5 * time.Millisecond}
	}
	return h
}

type editorAnswer struct {
	Supported, Installed, Running, Accepted bool
	Offered, License, Version               string
	Job                                     *editorJobView
}

func (r *rig) editorAnswer(method, path, body string, want int) (a editorAnswer) {
	r.t.Helper()
	status, raw := r.call(method, path, body)
	if status != want {
		r.t.Fatalf("%s %s %s: %d %s", method, path, body, status, raw)
	}
	r.check(json.Unmarshal([]byte(raw), &a))
	return a
}

// jobDone waits for the end of the job.
func (r *rig) jobDone() editorAnswer {
	r.t.Helper()
	for range 500 {
		if a := r.editorAnswer("GET", "/api/editor", "", 200); a.Job != nil && !a.Job.Running {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("the job does not end")
	return editorAnswer{}
}

const acceptEditor = `{"accept_license":true,"version":"1.2.3"}`

func TestTheEditorIsInstalledOnlyWithTheLicenseAccepted(t *testing.T) {
	r := newRig(t)
	h := r.editorHost()
	if a := r.editorAnswer("GET", "/api/editor", "", 200); !a.Supported || a.Installed || a.Accepted || a.Offered != "1.2.3" || a.License != editor.LicenseLink || a.Job != nil {
		t.Fatalf("%+v", a)
	}
	for body, want := range map[string]int{
		`{}`: 400, `{"version":"1.2.3"}`: 400, `{"accept_license":false,"version":"1.2.3"}`: 400,
		// Another version has another license.
		`{"accept_license":true}`: 409, `{"accept_license":true,"version":"1.2.2"}`: 409,
	} {
		if status, raw := r.call("POST", "/api/editor/install", body); status != want {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if _, err := os.Stat(editor.Dir(r.dir)); h.downloads.Load() != 0 || r.server.editorJob.view() != nil || !os.IsNotExist(err) {
		t.Fatal("something began without the license")
	}

	h.wait = make(chan struct{})
	if a := r.editorAnswer("POST", "/api/editor/install", acceptEditor, 202); a.Job == nil || !a.Job.Running || a.Job.Action != "install" {
		t.Fatalf("%+v", a.Job)
	}
	for _, path := range []string{"install", "uninstall"} {
		if status, _ := r.call("POST", "/api/editor/"+path, acceptEditor); status != 409 {
			t.Errorf("%s during an install: %d", path, status)
		}
	}
	close(h.wait)
	a := r.jobDone()
	if a.Job.Error != "" || !a.Installed || !a.Running || !a.Accepted || a.Version != "1.2.3" || !strings.Contains(strings.Join(a.Job.Steps, "\n"), "Downloading VS Code 1.2.3") {
		t.Fatalf("%+v %+v", a, a.Job)
	}
	// No restart is needed for the page to have it.
	if _, raw := r.call("GET", "/api/healthz", ""); !strings.Contains(raw, `"editor":{"installed":true,"running":true}`) {
		t.Error(raw)
	}

	r.editorAnswer("POST", "/api/editor/uninstall", "", 202)
	if a := r.jobDone(); a.Job.Error != "" || a.Installed || a.Accepted || a.Job.Action != "uninstall" {
		t.Errorf("%+v %+v", a, a.Job)
	}
}

func TestAFailedInstallOfTheEditorSaysWhy(t *testing.T) {
	r := newRig(t)
	h := r.editorHost()
	h.pin.SHA256 = nil
	r.editorAnswer("POST", "/api/editor/install", acceptEditor, 202)
	if a := r.jobDone(); a.Installed || !strings.Contains(a.Job.Error, "checksum") {
		t.Errorf("%+v %+v", a, a.Job)
	}
}

func TestAnInstallOfTheEditorHoldsARestartAndEndsWithTheDaemon(t *testing.T) {
	r := newRig(t)
	h := r.editorHost()
	h.wait = make(chan struct{})
	r.editorAnswer("POST", "/api/editor/install", acceptEditor, 202)
	raw, err := os.ReadFile(r.configPath())
	r.check(err)
	writeFile(t, r.configPath(), string(raw)+"group_by: [folder]\n")
	if status, body := r.call("POST", "/api/config/apply", ""); status != 409 || !strings.Contains(body, "editor_busy") || r.service.restarted != 0 {
		t.Errorf("%d %s", status, body)
	}
	for range 500 {
		if h.downloads.Load() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.server.Stop()
	r.server.Wait()
	<-h.cut
	if view := r.server.editorJob.view(); view.Running || !strings.Contains(view.Error, "stopped") {
		t.Errorf("%+v", view)
	}
}

func TestWhereTheEditorCannotBeInstalledItIsNotOffered(t *testing.T) {
	r := newRig(t)
	if a := r.editorAnswer("GET", "/api/editor", "", 200); a.Supported {
		t.Errorf("%+v", a)
	}
	for _, path := range []string{"install", "uninstall"} {
		if status, _ := r.call("POST", "/api/editor/"+path, acceptEditor); status != 404 {
			t.Errorf("%s: %d", path, status)
		}
	}
}

func TestEditorUpdateRequiresAnOfferAndLicense(t *testing.T) {
	r := newRig(t)
	h := r.editorHost()
	r.server.cfg.EditorReleases = editor.NewReleases(r.server.cfg.Editor(io.Discard), false)
	r.editorAnswer("POST", "/api/editor/update", `{"version":"1.2.4","offer_id":"other"}`, 400)
	r.editorAnswer("POST", "/api/editor/update", `{"version":"1.2.4","offer_id":"other","accept_license":true}`, 409)
	if h.downloads.Load() != 0 || r.server.editorJob.view() != nil {
		t.Fatal("an unapproved VS Code update began")
	}
}

func TestInterruptedEditorUpdateReappearsAfterDaemonRestart(t *testing.T) {
	r := newRig(t)
	r.editorHost()
	r.editorAnswer("POST", "/api/editor/install", acceptEditor, 202)
	r.jobDone()
	attempt := editor.UpdateAttempt{From: "1.2.3", To: "1.2.4", Started: time.Now().UTC()}
	r.check(attempt.Save(r.dir))

	// Rebuild the in-memory job from the installed record and interrupted attempt.
	r.server.restoreEditorAttempt()
	answer := r.editorAnswer("GET", "/api/editor", "", 200)
	if answer.Job == nil || answer.Job.Running || answer.Job.Action != "update" ||
		answer.Job.Version != attempt.To || !answer.Job.Started.Equal(attempt.Started) ||
		!strings.Contains(answer.Job.Error, "VS Code 1.2.3 remains installed") {
		t.Fatalf("the interrupted job was lost: %+v", answer.Job)
	}
	saved, err := editor.ReadUpdateAttempt(r.dir)
	r.check(err)
	if saved == nil || !saved.Finished || saved.Error != answer.Job.Error {
		t.Fatalf("the recovered outcome was not persisted: %+v", saved)
	}
}

func TestBundledReplacementPersistsItsExactAttempt(t *testing.T) {
	r := newRig(t)
	h := r.editorHost()
	r.editorAnswer("POST", "/api/editor/install", acceptEditor, 202)
	r.jobDone()
	h.pin.Version, h.pin.Commit = "1.2.4", strings.Repeat("a", 40)
	h.wait = make(chan struct{})
	body := `{"accept_license":true,"version":"1.2.4"}`
	r.editorAnswer("POST", "/api/editor/install", body, 202)
	attempt, err := editor.ReadUpdateAttempt(r.dir)
	close(h.wait)
	r.check(err)
	if attempt == nil || attempt.From != "1.2.3" || attempt.To != h.pin.Version || attempt.Commit != h.pin.Commit || attempt.Finished {
		t.Errorf("the bundled replacement did not persist what was approved: %+v", attempt)
	}
	answer := r.jobDone()
	if answer.Job == nil || answer.Job.Action != "update" || answer.Job.Error != "" || answer.Version != h.pin.Version {
		t.Fatalf("bundled update: %+v %+v", answer, answer.Job)
	}
}
