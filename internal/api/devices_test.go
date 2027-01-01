package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/photos"
	"github.com/engeloded/sessionbay/internal/store"
)

// loginAs logs a browser in that calls itself so.
func (r *rig) loginAs(name string, more ...func(*http.Request)) *http.Cookie {
	r.t.Helper()
	said, err := json.Marshal(map[string]string{"code": r.code(), "name": name})
	r.check(err)
	res := r.send("POST", "/api/login", string(said), append([]func(*http.Request){noToken, func(q *http.Request) {
		q.Host = strings.TrimPrefix(r.page, "http://")
		q.Header.Set("Origin", r.page)
	}}, more...)...)
	if res.StatusCode != 204 || len(res.Cookies()) != 1 {
		r.t.Fatalf("%d %d cookies", res.StatusCode, len(res.Cookies()))
	}
	return res.Cookies()[0]
}

// send is call for those who need the answer's headers.
func (r *rig) send(method, path, body string, change ...func(*http.Request)) *http.Response {
	r.t.Helper()
	req, err := http.NewRequest(method, r.http.URL+path, strings.NewReader(body))
	r.check(err)
	req.Header.Set(tokenHeader, testToken)
	for _, c := range change {
		c(req)
	}
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	_ = res.Body.Close()
	return res
}

func (r *rig) devices(change ...func(*http.Request)) []Device {
	r.t.Helper()
	status, raw := r.call("GET", "/api/logins", "", change...)
	var got struct{ Items []Device }
	if err := json.Unmarshal([]byte(raw), &got); err != nil || status != 200 {
		r.t.Fatalf("%d %s", status, raw)
	}
	return got.Items
}

func (r *rig) isIn(cookie *http.Cookie) bool {
	status, _ := r.call("GET", "/api/login", "", browser(cookie))
	return status == 204
}

func TestTheListOfDevices(t *testing.T) {
	r := newRig(t)
	if status, raw := r.call("GET", "/api/logins", ""); status != 200 || raw != `{"items":[]}` {
		t.Errorf("without any: %d %s", status, raw)
	}
	phone := r.loginAs("Safari on iPhone")
	r.later.Add(int64(time.Second))
	laptop := r.loginAs(" Firefox\x1b[31m\n on   \u202eLinux" + strings.Repeat("x", 100))
	r.dialBrowser(phone, "/api/ws", feedProtocol)
	eventually(t, "a connection", func() bool { return r.server.gate.held() == 1 })
	got := r.devices(browser(phone))
	if len(got) != 2 || !got[1].Current || got[0].Current || !got[1].Active || got[0].Active || got[1].Name != "Safari on iPhone" ||
		!got[0].CreatedAt.Equal(r.now()) || !got[0].LastUsedAt.Equal(r.now()) {
		t.Fatalf("%+v", got)
	}
	if name := got[0].Name; len(name) != maxDeviceName || !strings.HasPrefix(name, "Firefox[31m on Linuxxx") {
		t.Errorf("%q", name)
	}
	if of := r.devices(); of[0].Current || of[1].Current {
		t.Error("the command line is no device")
	}
	// What proves a login is in no answer.
	_, raw := r.call("GET", "/api/logins", "")
	for _, cookie := range []*http.Cookie{phone, laptop} {
		if strings.Contains(raw, cookie.Value) || strings.Contains(raw, hashSecret(cookie.Value)) {
			t.Error("a secret is in the list")
		}
	}
	r.later.Add(int64(store.LoginLifetime))
	if got := r.devices(); len(got) != 0 {
		t.Errorf("those that are over: %+v", got)
	}
}

func TestADeviceIsRenamed(t *testing.T) {
	r := newRig(t)
	cookie := r.loginAs("Browser")
	own := browser(cookie, with("Origin", r.page))
	path := "/api/logins/" + r.devices()[0].ID
	for body, want := range map[string]int{
		`{"name":""}`: 400, `{"name":" \u001b\n "}`: 400, `{}`: 400, `{"name":"` + strings.Repeat("é", 61) + `"}`: 400, `{"name":"x","id":"y"}`: 400,
	} {
		if status, raw := r.call("PATCH", path, body, own); status != want {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if status, _ := r.call("PATCH", "/api/logins/nobody", `{"name":"x"}`, own); status != 404 {
		t.Errorf("nobody's: %d", status)
	}
	if status, _ := r.call("PATCH", path, `{"name":"x"}`, browser(cookie)); status != 401 {
		t.Errorf("from no page of the app: %d", status)
	}
	if got := r.devices()[0].Name; got != "Browser" {
		t.Errorf("%q", got)
	}
	long := strings.Repeat("é", 60)
	if status, raw := r.call("PATCH", path, `{"name":" `+long+` "}`, own); status != 204 || r.devices()[0].Name != long {
		t.Errorf("%d %s", status, raw)
	}
}

// One login ends with all that it holds open. The others keep theirs.
func TestEndingOneLogin(t *testing.T) {
	r := newRig(t)
	one, two := r.loginAs("one"), r.loginAs("two")
	idOf := func(name string) string {
		all := r.devices()
		return all[slices.IndexFunc(all, func(d Device) bool { return d.Name == name })].ID
	}
	subscribe := func(cookie *http.Cookie) string {
		id, err := r.store.UseLogin(hashSecret(cookie.Value))
		r.check(err)
		r.check(r.store.AddPushSubscription(id, store.PushSubscription{Endpoint: "https://push.example/" + id}))
		return "https://push.example/" + id
	}
	subscribe(one)
	kept := subscribe(two)
	theirs, own := r.dialBrowser(one, "/api/ws", feedProtocol), r.dialBrowser(two, "/api/ws", feedProtocol)
	script := r.dial("/api/ws", feedProtocol)
	eventually(t, "three clients", func() bool { return r.server.gate.held() == 3 })

	first := "/api/logins/" + idOf("one")
	if status, _ := r.call("DELETE", first, "", browser(two)); status != 401 || !r.isIn(one) {
		t.Errorf("from no page of the app: %d", status)
	}
	res := r.send("DELETE", first, "", browser(two, with("Origin", r.page)))
	if res.StatusCode != 204 || len(res.Cookies()) != 0 {
		t.Fatalf("%s %v", res.Status, res.Cookies())
	}
	ended(t, theirs)
	if r.isIn(one) || !r.isIn(two) {
		t.Error("the wrong login ended")
	}
	if subs, err := r.store.PushSubscriptions(); err != nil || len(subs) != 1 || subs[0].Endpoint != kept {
		t.Errorf("%+v %v", subs, err)
	}
	eventually(t, "two clients", func() bool { return r.server.gate.held() == 2 })
	r.read(own)
	r.read(script)
	if status, _ := r.call("DELETE", first, ""); status != 404 {
		t.Errorf("once more: %d", status)
	}

	// The own one: a logout.
	res = r.send("DELETE", "/api/logins/"+idOf("two"), "", browser(two, with("Origin", r.page)))
	if c := res.Cookies(); res.StatusCode != 204 || len(c) != 1 || c[0].Name != two.Name || c[0].MaxAge >= 0 || c[0].Value != "" {
		t.Errorf("%s %+v", res.Status, res.Cookies())
	}
	ended(t, own)
	if r.isIn(two) || len(r.devices()) != 0 || r.server.gate.held() != 1 {
		t.Error("still logged in")
	}
}

// A logout, and a browser that logs in again, close their own connections alone.
func TestALogoutLeavesTheOthersConnected(t *testing.T) {
	r := newRig(t)
	one, two, three := r.login(), r.login(), r.login()
	again, out, stays := r.dialBrowser(one, "/api/ws", feedProtocol), r.dialBrowser(two, "/api/ws", feedProtocol), r.dialBrowser(three, "/api/ws", feedProtocol)
	eventually(t, "three clients", func() bool { return r.server.gate.held() == 3 })
	r.loginAs("", with("Cookie", one.Name+"="+one.Value))
	ended(t, again)
	if status, _ := r.call("DELETE", "/api/login", "", browser(two, with("Origin", r.page))); status != 204 {
		t.Fatal(status)
	}
	ended(t, out)
	eventually(t, "one client", func() bool { return r.server.gate.held() == 1 })
	r.read(stays)
	if !r.isIn(three) {
		t.Error("logged out")
	}
}

func TestANewDeviceIsTold(t *testing.T) {
	r := newRig(t)
	var told []notifier.Event
	r.server.cfg.Tell = func(ev notifier.Event) { told = append(told, ev) }
	if got := r.try("000000000000", r.page).StatusCode; got != 401 || len(told) != 0 {
		t.Fatalf("a wrong code: %d %+v", got, told)
	}
	cookie := r.loginAs("Safari on iPhone")
	if len(told) != 1 || told[0].Message != "Safari on iPhone" || told[0].Key != "device|"+r.devices()[0].ID || told[0].Asks != notifier.NewDevice {
		t.Fatalf("%+v", told)
	}
	again := r.loginAs("Safari on iPhone", with("Cookie", cookie.Name+"="+cookie.Value))
	if len(told) != 2 || told[1].Title != "A device logged in again" || told[0].Title != "A new device logged in" {
		t.Errorf("a browser that replaces its own login: %+v", told[1:])
	}
	// Anybody can send a cookie. One that is worth nothing makes no known device.
	for i, value := range []string{strings.Repeat("A", secretLength), cookie.Value} {
		r.loginAs("", with("Cookie", cookie.Name+"="+value))
		if len(told) != i+3 || told[i+2].Message != notifier.UnknownDevice || told[i+2].Title != "A new device logged in" {
			t.Errorf("%+v", told)
		}
	}
	if !r.isIn(again) {
		t.Error("a stranger's cookie ended a login")
	}
}

// What is about the devices here is for the user here.
func TestAnotherSessionBayHearsOfNoDevice(t *testing.T) {
	r := newRig(t)
	registration, _ := r.connectPeer()
	cookie := r.login()
	id := r.devices()[0].ID
	for _, route := range []string{"GET /api/logins", "PATCH /api/logins/" + id, "DELETE /api/logins/" + id} {
		method, path, _ := strings.Cut(route, " ")
		if status, raw := r.call(method, path, `{"name":"x"}`, asPeer(registration.Secret)); status != 403 || !strings.Contains(raw, "not_forwarded") {
			t.Errorf("%s: %d %s", route, status, raw)
		}
	}
	r.check(r.bell.Send(t.Context(), notifier.Event{Title: "app needs you", Message: "Question", Asks: "question", SessionID: "c"}))
	r.check(r.bell.Send(t.Context(), notifier.DeviceEvent(id, "Safari on iPhone", false)))
	for name, c := range map[string]struct {
		change func(*http.Request)
		sees   bool
	}{"the browser": {browser(cookie), true}, "the command line": {func(*http.Request) {}, true}, "another SessionBay": {asPeer(registration.Secret), false}} {
		for _, path := range []string{"/api/notifications", "/api/notifications?limit=1"} {
			_, raw := r.call("GET", path, "", c.change)
			if strings.Contains(raw, "Safari on iPhone") != c.sees || strings.Contains(raw, "new_device") != c.sees {
				t.Errorf("%s, %s: %s", name, path, raw)
			}
			if !c.sees && !strings.Contains(raw, `"question"`) {
				t.Errorf("%s, %s: the question is missing: %s", name, path, raw)
			}
		}
	}
	// A page of an older version, which the browser kept, knows no other words in the activity.
	if _, raw := r.call("GET", "/api/home", "", browser(cookie)); strings.Contains(raw, "Safari on iPhone") || strings.Contains(raw, "new_device") {
		t.Errorf("the home page: %s", raw)
	}

	conn := r.dialAs(asPeer(registration.Secret), "/api/notifications/ws")
	eventually(t, "a listener", func() bool { return r.server.gate.held() == 2 }) // the bridge is the other
	time.Sleep(50 * time.Millisecond)                                             // it subscribes right after
	r.check(r.bell.Send(t.Context(), notifier.DeviceEvent(id, "Safari on iPhone", false)))
	r.check(r.bell.Send(t.Context(), notifier.Event{Title: "app needs you", Message: "Question", Asks: "question"}))
	if _, first := r.read(conn); strings.Contains(first, "new_device") || !strings.Contains(first, "app needs you") {
		t.Errorf("%s", first)
	}
}

func TestDeviceNames(t *testing.T) {
	for said, want := range map[string]string{
		"Oded\u2019s phone":                                        "Oded\u2019s phone",
		"\u05d4\u05d8\u05dc\u05e4\u05d5\u05df 2":                   "\u05d4\u05d8\u05dc\u05e4\u05d5\u05df 2",
		"e\u0301te\u0301":                                          "e\u0301te\u0301",
		"a" + strings.Repeat("\u0301", 50) + "b":                   "a" + strings.Repeat("\u0301", 5) + "b",
		"Safari   2026-01-02    now":                               "Safari 2026-01-02 now",
		"\u3164\u115f\u2800\u034f":                                 "",
		" \u200b\u202e ":                                           "",
		"\xff\xfe":                                                 "",
		"\u092c\u0922\u093c\u0947\u0902":                           "\u092c\u0922\u093c\u0947\u0902",
		"\u1019\u103c\u102d\u102f\u1037":                           "\u1019\u103c\u102d\u102f\u1037",
		"\u05e9\u05bc\u05b7\u05c1\u05d1":                           "\u05e9\u05bc\u05b7\u05c1\u05d1",
		"Phone\u2800\u2800 2026\u2800now":                          "Phone 2026 now",
		"\u0301Pho\u034f\u17b4ne \u0301x":                          "Phone x",
		"\U00013441\U0001d159":                                     "",
		"a \u200b \u200b \u200b 2026":                              "a 2026",
		"a\u0301\u0301\u0301\u200b\u0301\u0301\u200d\u0301\u0301b": "a\u0301\u0301\u0301\u0301\u0301b",
		"\u200b\u0301Phone":                                        "Phone",
		"a" + invisible + "b":                                      "ab",
	} {
		if got := deviceName(said); got != want {
			t.Errorf("%+q: %+q", said, got)
		}
	}
}

// The guard looks before the body is read, and a sender can wait with it.
func TestARequestUnderWayEndsWithItsLogin(t *testing.T) {
	r := newRig(t)
	r.add("a")
	cookie := r.loginAs("one")
	id := r.devices()[0].ID
	for _, route := range []string{"PATCH /api/sessions/a", "DELETE /api/login"} {
		method, path, _ := strings.Cut(route, " ")
		req, err := http.NewRequest(method, path, strings.NewReader(`{"label":"late"}`))
		r.check(err)
		browser(cookie)(req)
		req.SetPathValue("id", "a")
		answer := httptest.NewRecorder()
		if err := r.store.DeleteLogin(id); err != nil && route == "PATCH /api/sessions/a" {
			t.Fatal(err)
		}
		r.server.table()[strings.Replace(route, "sessions/a", "sessions/{id}", 1)](answer, withLogin(req, id))
		if answer.Code != 401 {
			t.Errorf("%s: %d %s", route, answer.Code, answer.Body)
		}
	}
	if row, err := r.store.GetSession("a"); err != nil || row.Label == "late" {
		t.Errorf("%q %v", row.Label, err)
	}
}

// An open connection is no use of a login, so it can outlast one.
func TestAConnectionEndsWithALoginThatIsOver(t *testing.T) {
	r := newRig(t)
	conn := r.dialBrowser(r.login(), "/api/ws", feedProtocol)
	script := r.dial("/api/ws", feedProtocol)
	eventually(t, "two clients", func() bool { return r.server.gate.held() == 2 })
	r.server.CloseOldLogins()
	r.read(conn)
	r.later.Add(int64(store.LoginLifetime))
	r.server.CloseOldLogins()
	ended(t, conn)
	r.read(script)
}

// Whatever a route does with it: a body that ends after its login has ended is no body.
func TestAnUploadUnderWayEndsWithItsLogin(t *testing.T) {
	r := newRig(t)
	r.add("a")
	r.editorHost()
	folder := filepath.Join(t.TempDir(), "photos")
	r.server.cfg.Photos = photos.New(folder)
	var sent atomic.Int32
	ntfy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
	defer ntfy.Close()
	settings, err := json.Marshal(map[string]string{"text": "agents: {main: {harness: claude}}\nalerts: {ntfy: {enabled: true, server: \"" + ntfy.URL + "\", topic: t, token_env: HY_TEST_KEY}}\n"})
	r.check(err)
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 600)
	for route, body := range map[string]string{
		"POST /api/editor/install":             acceptEditor,
		"POST /api/sessions/a/chat/photos":     png,
		"POST /api/sessions/a/terminal/photos": png,
		"POST /api/ntfy/test":                  string(settings),
		"POST /api/config/validate":            string(settings),
		"PATCH /api/sessions/a":                `{"label":"late"}`,
		"POST /api/sessions/a/chat/stop":       `{"id":"` + uuid.NewString() + `","known":[]}`,
		"POST /api/sessions/a/chat/queue":      `{"id":"` + uuid.NewString() + `","action":"take","known":[]}`,
	} {
		send := func(end func()) int {
			cookie := r.loginAs("one")
			come, more := io.Pipe()
			method, path, _ := strings.Cut(route, " ")
			req, err := http.NewRequest(method, r.http.URL+path, come)
			r.check(err)
			browser(cookie, with("Origin", r.page))(req)
			go func() {
				_, _ = io.WriteString(more, body[:len(body)-1])
				end()
				_, _ = io.WriteString(more, body[len(body)-1:])
				_ = more.Close()
			}()
			res, err := http.DefaultClient.Do(req)
			r.check(err)
			_ = res.Body.Close()
			return res.StatusCode
		}
		if status := send(func() { r.call("DELETE", "/api/logins", "") }); status != 401 {
			t.Errorf("%s: %d", route, status)
		}
		if route == "POST /api/ntfy/test" { // it is the login alone that keeps it back
			if status := send(func() {}); status != 204 || sent.Load() != 1 {
				t.Errorf("%s with its login: %d, sent %d", route, status, sent.Load())
			}
		}
	}
	if left, _ := os.ReadDir(folder); len(left) != 0 || r.server.editorJob.isRunning() || sent.Load() != 1 {
		t.Errorf("%d photos were kept, %d alerts sent, or the editor is being installed", len(left), sent.Load())
	}
	if row, err := r.store.GetSession("a"); err != nil || row.Label == "late" {
		t.Errorf("%q %v", row.Label, err)
	}
}

// With a known length the last bytes come together with the end, and the other side must not have them all.
func TestABodyIsNotPassedOnWhole(t *testing.T) {
	const body = `{"text":"late"}`
	var got atomic.Pointer[string]
	r, _ := newHubRig(t, func(_ http.ResponseWriter, q *http.Request) {
		raw, _ := io.ReadAll(q.Body)
		text := string(raw)
		got.Store(&text)
	})
	f := r.fakeEditor()
	for end, do := range map[string]func(){
		"logged out": func() { r.call("DELETE", "/api/logins", "") },
		// Nothing is closed for one that is over by itself.
		"over": func() {
			_, err := r.store.DeleteLogins()
			r.check(err)
		},
	} {
		for path, want := range map[string]int{"/api/servers/abcdef/api/sessions/a/chat/messages": 401, "/vscode/a": 503} {
			cookie := r.loginAs("one")
			come, more := io.Pipe()
			req, err := http.NewRequest("POST", r.http.URL+path, come)
			r.check(err)
			req.ContentLength = int64(len(body))
			browser(cookie, with("Origin", r.page))(req)
			go func() {
				_, _ = io.WriteString(more, body[:len(body)-1])
				eventually(t, "a request that is passed on", func() bool { return len(r.server.gate.active()) == 1 })
				do()
				_, _ = io.WriteString(more, body[len(body)-1:])
				_ = more.Close()
			}()
			res, err := http.DefaultClient.Do(req)
			r.check(err)
			_ = res.Body.Close()
			for _, text := range []*string{got.Load(), f.body.Load()} {
				if text != nil && *text == body {
					t.Errorf("%s, %s: the other side has it all", end, path)
				}
			}
			if res.StatusCode != want {
				t.Errorf("%s, %s: %d", end, path, res.StatusCode)
			}
			eventually(t, "the end of the request", func() bool { return r.server.gate.held() == 0 })
		}
	}
}

func TestTheBellKnowsItsReadersOwnLogin(t *testing.T) {
	r := newRig(t)
	mine := r.loginAs("mine")
	r.check(r.bell.Send(t.Context(), notifier.DeviceEvent(r.devices()[0].ID, "mine", false)))
	r.check(r.bell.Send(t.Context(), notifier.DeviceEvent("another", "theirs", false)))
	_, raw := r.call("GET", "/api/notifications", "", browser(mine))
	if strings.Count(raw, `"own":true`) != 1 || strings.Index(raw, `"own":true`) < strings.Index(raw, "theirs") {
		t.Error(raw)
	}
	if _, raw := r.call("GET", "/api/notifications", ""); strings.Contains(raw, `"own"`) {
		t.Error(raw)
	}
}

// A login holds codes.mu while it is made, so none is made with a code of a login that ends meanwhile.
func TestALoginEndsOnlyBetweenNewLogins(t *testing.T) {
	r := newRig(t)
	r.login()
	id := r.devices()[0].ID
	r.server.codes.mu.Lock()
	ended := make(chan error, 1)
	go func() { ended <- r.server.deleteLogin(id) }()
	select {
	case err := <-ended:
		r.server.codes.mu.Unlock()
		t.Error("ended while a login is being made", err)
	case <-time.After(100 * time.Millisecond):
		r.server.codes.mu.Unlock()
		r.check(<-ended)
	}
}
