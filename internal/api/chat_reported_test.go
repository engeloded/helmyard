package api

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const aReport = `{"run":"r1","conversation":"a","model":"claude-opus-5-6","mode":"plan"}`

func TestChatHasWhatTheAgentReports(t *testing.T) {
	r, chats, _ := newChat(t)
	post := func(target, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7070"+target, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:40000"
		req.Header.Set(claudemod.Header, testDraftKey.SettingsSecret("s1"))
		if change != nil {
			change(req)
		}
		res := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(res, req)
		return res
	}
	get := func(query string) string {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7070/api/sessions/s1/chat"+query, nil)
		req.Header.Set(tokenHeader, testToken)
		res := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(res, req)
		return res.Body.String()
	}
	path := claudemod.Path("s1")
	others := notTheAgent(claudemod.Header, testDraftKey.SettingsSecret("s2"))
	// That one is in the command line of the agent.
	others["the secret for drafts"] = func(r *http.Request) { r.Header.Set(claudemod.Header, testDraftKey.Secret("s1")) }
	for name, change := range others {
		if res := post(path, aReport, change); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.Code)
		}
		withToken := func(r *http.Request) { change(r); r.Header.Set(tokenHeader, testToken) }
		if res := post(path, aReport, withToken); res.Code != http.StatusForbidden {
			t.Errorf("%s with the token: %d", name, res.Code)
		}
	}
	for name, body := range map[string]string{"no report": `{}`, "far too long": strings.Repeat(" ", maxReport) + aReport} {
		if res := post(path, body, nil); res.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, res.Code)
		}
	}
	if body := get(""); strings.Contains(body, "reported") {
		t.Fatalf("nothing was reported: %s", body)
	}
	if res := post(path, aReport, nil); res.Code != http.StatusNoContent || res.Body.Len() > 0 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	body := get("")
	if !strings.Contains(body, `"reported":{"model":"Opus 5.6","model_id":"claude-opus-5-6","mode":"plan mode"}`) {
		t.Errorf("page: %s", body)
	}
	_, rest, _ := strings.Cut(body, `"newer":"`)
	newer, _, _ := strings.Cut(rest, `"`)
	if older := get("?before=" + newer); strings.Contains(older, "reported") {
		t.Errorf("older page: %s", older)
	}

	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	// Only a conflict and a failure of the daemon have the plugin say it again.
	for err, want := range map[error]int{
		supervisor.ErrEarlyReport: http.StatusConflict, supervisor.ErrStaleReport: http.StatusNotFound,
		store.ErrRunChanged: http.StatusNotFound, store.ErrNotFound: http.StatusNotFound, errors.New("the disk is full"): http.StatusInternalServerError,
	} {
		chats.reportErr = err
		if res := post(path, aReport, nil); res.Code != want {
			t.Errorf("%v: %d", err, res.Code)
		}
	}
	if got := logged.String(); strings.Contains(got, "opus") || strings.Contains(got, testDraftKey.SettingsSecret("s1")) {
		t.Errorf("logged: %s", got)
	}
}
