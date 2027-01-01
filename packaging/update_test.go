package packaging_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// releases is a stand-in for the pages of the repository on GitHub.
type releases struct {
	dir    string // a folder for each version
	latest atomic.Value
	agents chan string
}

func (r *releases) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	select {
	case r.agents <- q.UserAgent():
	default:
	}
	latest := r.latest.Load().(string)
	switch file, isLatest := strings.CutPrefix(q.URL.Path, "/releases/latest/download/"); {
	case q.URL.Path == "/releases/latest":
		http.Redirect(w, q, "/releases/tag/v"+latest, http.StatusFound)
	case isLatest:
		http.Redirect(w, q, "/releases/download/v"+latest+"/"+file, http.StatusFound)
	case strings.HasPrefix(q.URL.Path, "/releases/download/v"):
		http.ServeFile(w, q, filepath.Join(r.dir, path.Clean(strings.TrimPrefix(q.URL.Path, "/releases/download/v"))))
	default:
		http.NotFound(w, q)
	}
}

// publish builds a version and puts its files on the server.
func (r *releases) publish(t *testing.T, source, version string) {
	t.Helper()
	build(t, source, version)
	check(t, os.Rename(filepath.Join(source, "dist"), filepath.Join(r.dir, version)))
}

// commit changes the source, as the next version would.
func commit(t *testing.T, source string, changes map[string][2]string) {
	t.Helper()
	for name, change := range changes {
		file := filepath.Join(source, name)
		raw, err := os.ReadFile(file)
		check(t, err)
		if strings.Count(string(raw), change[0]) != 1 {
			t.Fatalf("%s has not once %q", name, change[0])
		}
		check(t, os.WriteFile(file, []byte(strings.Replace(string(raw), change[0], change[1], 1)), 0o600))
	}
	command(t, source, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qam", "next")
}

type updateHealth struct {
	Version string
	Update  struct {
		Offer *struct{ Version, Notes string }
		Error string
		Job   *struct {
			To, Phase, Error string
			Running          bool
		}
	}
}

// ask calls the daemon as the command line does. The answer is nil while no daemon runs.
func (s *sandbox) ask(method, path, body string) (int, []byte) {
	s.t.Helper()
	token, err := os.ReadFile(filepath.Join(s.data, "token"))
	check(s.t, err)
	raw, err := os.ReadFile(filepath.Join(s.data, "daemon.json"))
	if err != nil {
		return 0, nil
	}
	var info struct{ Address string }
	check(s.t, json.Unmarshal(raw, &info))
	req, err := http.NewRequest(method, "http://"+info.Address+path, strings.NewReader(body))
	check(s.t, err)
	req.Header.Set("X-SessionBay-Token", strings.TrimSpace(string(token)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil
	}
	return res.StatusCode, answer
}

// update has the app update itself, and waits for the end.
func (s *sandbox) update(version string) updateHealth {
	s.t.Helper()
	if status, raw := s.ask("POST", "/api/update/check", ""); status != 200 {
		s.t.Fatalf("%d %s", status, raw)
	}
	if status, raw := s.ask("POST", "/api/update", `{"version":"`+version+`"}`); status != 202 {
		s.t.Fatalf("%d %s", status, raw)
	}
	var last []byte
	for range 600 {
		if status, raw := s.ask("GET", "/api/healthz", ""); status == 200 {
			var got updateHealth
			check(s.t, json.Unmarshal(raw, &got))
			if job := got.Update.Job; job != nil && job.To == version && !job.Running {
				return got
			}
			last = raw
		}
		time.Sleep(100 * time.Millisecond)
	}
	log, _ := os.ReadFile(filepath.Join(s.data, "update", "log"))
	s.t.Fatalf("the update does not end: %s\n%s", last, log)
	return updateHealth{}
}

// The whole way with the real programs and installers: from one line in a shell to an update that
// the app makes, one that does not work and has to go back, and one that does.
func TestInstallFromTheWebUpdateAndGoBack(t *testing.T) {
	needSystemdStubs(t)
	before := untouched(t)
	defer func() {
		if after := untouched(t); after != before {
			t.Errorf("the account's own files changed:\n%s\nwere\n%s", after, before)
		}
	}()
	web, address := threeReleases(t)
	s := newSandbox(t)
	for _, name := range []string{"curl", "mktemp", "grep", "head", "cut", "tar", "gzip", "sha256sum", "rm", "ssh-keygen", "sed", "sort", "tail"} {
		at, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("no %s: %v", name, err)
		}
		check(t, os.Symlink(at, filepath.Join(s.stub, name)))
	}
	s.env = append(s.env, "SESSIONBAY_RELEASES_URL="+address)
	installUpdateAndGoBack(t, s, web, nil)
}

const (
	unitSource  = "internal/service/service.go"
	oldStatuses = "RestartPreventExitStatus=2 3\n"
	newStatuses = "RestartPreventExitStatus=78 69\n"
)

// hasUnit checks which statuses the installed unit does not restart after.
func (s *sandbox) hasUnit(statuses string) {
	s.t.Helper()
	if runtime.GOOS != "linux" {
		return // the property list has none
	}
	unit, err := os.ReadFile(filepath.Join(s.home, ".config", "systemd", "user", "sessionbay.service"))
	check(s.t, err)
	if !strings.Contains(string(unit), statuses) {
		s.t.Errorf("no %q in\n%s", statuses, unit)
	}
}

// threeReleases serves 1.0.0, which is the newest at first, 1.1.0, which does not work, and 1.2.0.
func threeReleases(t *testing.T) (web *releases, address string) {
	t.Helper()
	source := sourceCopy(t)
	pages(t, source)
	web = &releases{dir: t.TempDir(), agents: make(chan string, 100)}
	main, spare := newKey(t), newKey(t)
	write(t, filepath.Join(source, keyFile), main.public+spare.public, 0o600)
	command(t, source, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qam", "keys")
	// The first has the unit of the releases up to 0.5, which did not restart after a panic.
	commit(t, source, map[string][2]string{unitSource: {newStatuses, oldStatuses}})
	web.publish(t, source, "1.0.0")
	main.sign(t, filepath.Join(web.dir, "1.0.0"))
	commit(t, source, map[string][2]string{unitSource: {oldStatuses, newStatuses}})
	web.publish(t, source, "1.2.0")
	spare.sign(t, filepath.Join(web.dir, "1.2.0"))
	// It upgrades the database, and then it does not start.
	commit(t, source, map[string][2]string{
		"internal/store/goback.go":    {"// restoring is", "func init() { migrations = append(migrations, \"CREATE TABLE of_the_next (x INTEGER)\") }\n\n// restoring is"},
		"cmd/sessionbay/serve.go":     {"	log.Printf(\"listening on", "	if err := d.Close(); err != nil || version != \"\" {\n		return errors.New(\"a broken release\")\n	}\n	log.Printf(\"listening on"},
		"internal/install/install.go": {"healthTimeout = 60 * time.Second", "healthTimeout = 3 * time.Second"},
	})
	web.publish(t, source, "1.1.0")
	main.sign(t, filepath.Join(web.dir, "1.1.0"))
	web.latest.Store("1.0.0")
	server := httptest.NewServer(web)
	t.Cleanup(server.Close)
	return web, server.URL
}

// installUpdateAndGoBack takes the newest release from the web to its removal. updated, if any, is
// called with the last release in place.
func installUpdateAndGoBack(t *testing.T, s *sandbox, web *releases, updated func()) {
	t.Helper()
	before, err := os.ReadDir(s.home)
	check(t, err)
	script, err := os.ReadFile(filepath.Join(web.dir, "1.0.0", "install.sh"))
	check(t, err)
	program := filepath.Join(s.home, ".local", "bin", "sessionbay")

	// A download that is cut off runs nothing.
	for _, cut := range []int{len(script) / 4, len(script) / 2, len(script) - len("main \"$@\"\n")} {
		cmd := exec.Command("sh")
		cmd.Stdin, cmd.Env, cmd.Dir = strings.NewReader(string(script[:cut])), s.env, s.home
		_ = cmd.Run() // most end with a syntax error
		if entries, err := os.ReadDir(s.home); err != nil || len(entries) != len(before) {
			t.Fatalf("%d bytes of the script wrote %v", cut, entries)
		}
	}
	out := s.answer(string(script), "sh")
	if !strings.Contains(out, "SessionBay 1.0.0 is installed") || !strings.Contains(out, "/login#code=") || strings.Count(out, "export PATH=") != 1 {
		t.Fatal(out)
	}
	s.hasUnit(oldStatuses)
	if out := s.run(program, "update", "--yes"); !strings.Contains(out, "up to date") {
		t.Error(out)
	}
	id, _, _ := strings.Cut(s.run(program, "launch", "--cwd", s.home), "\n")
	lives := func() {
		t.Helper()
		if list := s.run(program, "list"); !strings.Contains(list, id) || !strings.Contains(list, "running") {
			t.Fatalf("the session did not live on:\n%s", list)
		}
	}

	web.latest.Store("1.1.0")
	if status, raw := s.ask("POST", "/api/update", `{"version":"1.1.0"}`); status != 409 {
		t.Errorf("a version that nobody was shown: %d %s", status, raw)
	}
	got := s.update("1.1.0")
	if job := got.Update.Job; got.Version != "1.0.0" || job.Phase != "went_back" || !strings.Contains(job.Error, "1.0.0 is back") {
		log, _ := os.ReadFile(filepath.Join(s.data, "update", "log"))
		t.Fatalf("%+v %+v\n%s", got, job, log)
	}
	if out := s.run(program, "version"); !strings.Contains(out, "1.0.0") {
		t.Error(out)
	}
	if kept, _ := filepath.Glob(filepath.Join(s.data, "ledger.db.backup-v*")); len(kept) != 2 {
		t.Errorf("not both databases are kept: %q", kept)
	}
	s.hasUnit(oldStatuses)
	lives()

	// The signature of another release is as good as none.
	signature := filepath.Join(web.dir, "1.2.0", "SHA256SUMS.sig")
	right, err := os.ReadFile(signature)
	check(t, err)
	wrong, err := os.ReadFile(filepath.Join(web.dir, "1.0.0", "SHA256SUMS.sig"))
	check(t, err)
	check(t, os.WriteFile(signature, wrong, 0o600))
	web.latest.Store("1.2.0")
	if got := s.update("1.2.0"); got.Version != "1.0.0" || got.Update.Job.Phase != "failed" || !strings.Contains(got.Update.Job.Error, "signature") {
		t.Fatalf("%+v %+v", got, got.Update.Job)
	}
	check(t, os.WriteFile(signature, right, 0o600))
	if out := s.run(program, "update", "--check"); !strings.Contains(out, "1.2.0 is available") {
		t.Error(out)
	}
	if got := s.update("1.2.0"); got.Version != "1.2.0" || got.Update.Job.Phase != "done" || got.Update.Job.Error != "" {
		t.Fatalf("%+v %+v", got, got.Update.Job)
	}
	s.hasUnit(newStatuses)
	lives()
	if updated != nil {
		updated()
		lives()
	}
	web.latest.Store("1.0.0")
	cmd := exec.Command("sh")
	cmd.Stdin, cmd.Env, cmd.Dir = strings.NewReader(string(script)), s.env, s.home
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "1.2.0 is installed, and the release 1.0.0 is older") {
		t.Errorf("an older release: %v %s", err, out)
	}
	log, err := os.ReadFile(filepath.Join(s.data, "update", "log"))
	check(t, err)
	if strings.Contains(string(log), "#code=") || strings.Contains(string(log), "export PATH=") {
		t.Error("the log has a login")
	}
	if left, _ := filepath.Glob(filepath.Join(s.data, "update", "stage-*")); len(left) != 0 {
		t.Errorf("left: %q", left)
	}
	close(web.agents)
	for agent := range web.agents {
		if agent != "sessionbay" && !strings.HasPrefix(agent, "curl/") {
			t.Errorf("the server was told %q", agent)
		}
	}
	s.run(program, "uninstall", "--stop-sessions")
	if out := s.answer("delete\n", filepath.Join(unpack(t, archiveOf(t, web.dir, "1.2.0")), "sessionbay"), "uninstall", "--purge"); strings.Contains(out, "left:") {
		t.Error(out)
	}
}

func archiveOf(t *testing.T, dir, version string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, version, "sessionbay-"+version+"-"+target+".tar.gz"))
	check(t, err)
	return raw
}
