package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadInBatches(t *testing.T) {
	f := newFake(t)
	var ids []string
	for i := 1; i <= 23; i++ {
		ids = append(ids, fmt.Sprintf("PR_%d", i))
	}
	ids = append(ids, "OLD_1")
	review := node{ID: "PR_r", Number: 7, Title: "Fix it"}
	review.Repository.Name = "acme/shop"
	f.write(t, "answer.1", list("someone", 24, ids, review))
	closed := named(pullJSON(opts{}), 2)
	closed.OpenState = "MERGED"
	f.write(t, "answer.2", details(3999, named(pullJSON(opts{}), 1), closed))
	f.write(t, "answer.3", details(3998, named(pullJSON(opts{}), 11)))
	f.write(t, "answer.4", details(3997, named(pullJSON(opts{}), 21)))
	got, err := f.client("GH_DEBUG=1", "DEBUG=1", "GH_REPO=a/b", "GH_FORCE_TTY=1", "CLICOLOR_FORCE=1", "GH_TOKEN=kept", "GH_HOST=github.example.com").read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.login != "someone" || got.mineTotal != 24 || len(got.mine) != 3 || len(got.review) != 1 || got.remaining != 3997 || got.partial {
		t.Errorf("%+v", got)
	}
	if f.read("calls") != "4" {
		t.Errorf("calls %s", f.read("calls"))
	}
	if n := strings.Count(f.read("in.2"), `"PR_`); n != 10 || strings.Contains(f.read("in.2"), "OLD_1") {
		t.Errorf("batch of %d: %s", n, f.read("in.2"))
	}
	if f.read("args") != "api -i graphql --input -" || f.read("pwd") != f.dir {
		t.Errorf("args %q in %q", f.read("args"), f.read("pwd"))
	}
	env := f.read("env")
	for _, gone := range []string{"GH_DEBUG", "\nDEBUG=", "GH_REPO", "GH_FORCE_TTY", "CLICOLOR_FORCE"} {
		if strings.Contains("\n"+env, gone) {
			t.Errorf("%q passed on", gone)
		}
	}
	for _, there := range []string{"GH_TOKEN=kept", "GH_HOST=github.example.com", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_SPINNER_DISABLED=1", "GH_TELEMETRY=false", "NO_COLOR=1"} {
		if !strings.Contains(env, there) {
			t.Errorf("%q missing", there)
		}
	}
}

func TestAFailedBatchFailsTheRead(t *testing.T) {
	f := newFake(t)
	f.write(t, "answer.1", list("someone", 1, []string{"PR_1"}))
	f.write(t, "answer.2", "HTTP/2.0 502 Bad Gateway\r\n\r\n")
	f.write(t, "code.2", "1")
	_, err := f.client().read(context.Background())
	if err == nil || err.Reason != ReasonServerError {
		t.Errorf("%v", err)
	}
}

func TestErrorsWithData(t *testing.T) {
	body := `{"data":{"viewer":{"login":"someone","pullRequests":{"totalCount":0,"nodes":[null]}},"asked":{"issueCount":0,"nodes":[null]}},"errors":[%s]}`
	for errs, partial := range map[string]bool{`{"type":"FORBIDDEN","path":["viewer"]}`: true, `{"type":"NOT_FOUND","path":["nodes",0]}`: false, `{"type":"NOT_FOUND"}`: true} {
		f := newFake(t)
		f.write(t, "answer", http200(fmt.Sprintf(body, errs)))
		f.write(t, "code", "1")
		got, err := f.client().read(context.Background())
		if err != nil || got.partial != partial {
			t.Errorf("%s: partial %t, %v", errs, got.partial, err)
		}
	}
}

func TestReasons(t *testing.T) {
	now := time.Now()
	reset := strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10)
	cases := []struct {
		name, answer, code string
		reason             Reason
		wait               time.Duration
	}{
		{"not logged in", "", "4", ReasonAuth, 0},
		{"401", "HTTP/2.0 401 Unauthorized\r\n\r\n{}", "1", ReasonAuth, 0},
		{"429", "HTTP/2.0 429 Too Many\r\nRetry-After: 120\r\n\r\n", "1", ReasonRateLimited, 2 * time.Minute},
		{"403 retry", "HTTP/2.0 403 Forbidden\r\nRetry-After: 90000\r\n\r\n", "1", ReasonRateLimited, time.Hour},
		{"403 none left", "HTTP/2.0 403 Forbidden\r\nX-Ratelimit-Remaining: 0\r\nX-Ratelimit-Reset: " + reset + "\r\n\r\n", "1", ReasonRateLimited, 10 * time.Minute},
		{"403 secondary", "HTTP/2.0 403 Forbidden\r\n\r\nYou have exceeded a secondary rate limit", "1", ReasonRateLimited, time.Minute},
		{"403", "HTTP/2.0 403 Forbidden\r\n\r\nno", "1", ReasonForbidden, 0},
		{"graphql limit", http200(`{"errors":[{"type":"RATE_LIMITED"}]}`), "1", ReasonRateLimited, time.Minute},
		{"graphql limit with a reset", "HTTP/2.0 200 OK\r\nX-Ratelimit-Remaining: 0\r\nX-Ratelimit-Reset: " + reset + "\r\n\r\n" + `{"errors":[{"type":"RATE_LIMITED"}]}`, "1", ReasonRateLimited, 10 * time.Minute},
		{"500", "HTTP/2.0 503 Unavailable\r\n\r\n", "1", ReasonServerError, 0},
		{"404", "HTTP/2.0 404 Not Found\r\n\r\n", "1", ReasonBadAnswer, 0},
		{"no network", "", "1", ReasonUnreachable, 0},
		{"nothing", "", "0", ReasonBadAnswer, 0},
		{"not JSON", http200("<html>"), "0", ReasonBadAnswer, 0},
		{"errors only", http200(`{"errors":[{"type":"undefinedField"}]}`), "1", ReasonBadAnswer, 0},
		{"too much", http200(strings.Repeat("x", maxAnswer)), "0", ReasonBadAnswer, 0},
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	for _, c := range cases {
		f := newFake(t)
		f.write(t, "answer", c.answer)
		f.write(t, "code", c.code)
		f.write(t, "stderr", "planted-secret")
		client := f.client("PLANTED=planted-secret")
		client.now = func() time.Time { return now }
		_, err := client.read(context.Background())
		if err == nil || err.Reason != c.reason || c.wait != 0 && (err.Wait < c.wait-2*time.Second || err.Wait > c.wait) {
			t.Errorf("%s: %+v", c.name, err)
			continue
		}
		if strings.Contains(err.Error()+err.Message()+logged.String(), "planted-secret") {
			t.Errorf("%s: what gh printed is shown", c.name)
		}
	}
}

func TestNoProgram(t *testing.T) {
	c := newFake(t).client()
	c.Program = func() (string, error) { return "", errors.New("none") }
	if _, err := c.read(context.Background()); err == nil || err.Reason != ReasonNoProgram {
		t.Errorf("%v", err)
	}
}

func TestTimeoutEndsTheWholeGroup(t *testing.T) {
	f := newFake(t)
	f.write(t, "sleep", "")
	c := f.client()
	c.timeout = 300 * time.Millisecond
	started := time.Now()
	_, err := c.read(context.Background())
	if err == nil || err.Reason != ReasonTimeout || time.Since(started) > 5*time.Second {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
	child, atoi := strconv.Atoi(f.read("child"))
	if atoi != nil {
		t.Fatal("no child was started")
	}
	for range 50 {
		// A zombie still answers; a child of the killed shell is reaped by its new parent at once.
		if syscall.Kill(child, 0) != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the child of gh still runs")
}
