package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

// connectPeer registers a bridge and returns its secret and what ends it.
func (r *rig) connectPeer() (peer.Registration, *http.Response) {
	r.t.Helper()
	return r.connectPeerAs("") // as with the user's own SSH setup, which has no line
}

func (r *rig) connectPeerAs(name string) (peer.Registration, *http.Response) {
	r.t.Helper()
	request, err := http.NewRequest("GET", r.http.URL+peer.ConnectPath+"?peer="+name, nil)
	r.check(err)
	request.Header.Set(tokenHeader, testToken)
	response, err := http.DefaultClient.Do(request)
	r.check(err)
	r.t.Cleanup(func() { _ = response.Body.Close() })
	line, err := bufio.NewReader(response.Body).ReadBytes('\n')
	r.check(err)
	var got peer.Registration
	r.check(json.Unmarshal(line, &got))
	return got, response
}

func asPeer(secret string) func(*http.Request) {
	return func(q *http.Request) { q.Header.Del(tokenHeader); q.Header.Set(peer.SecretHeader, secret) }
}

// Every route is asked as another SessionBay. What is open is the list and nothing else.
func TestWhatIsOpenToAnotherSessionBay(t *testing.T) {
	r := newRigOf(t, func(c string) string { return c }, &keeps{}) // its boards have settings, so every route is there
	if _, there := r.server.table()["PUT /api/tasks/settings"]; !there {
		t.Fatal("the routes of the settings of boards are not asked about")
	}
	r.add("a")
	registration, _ := r.connectPeer()
	open := peer.Routes()
	for route := range r.server.table() {
		path := strings.NewReplacer("notifications/{id}", "notifications/1", "{id}", "nobody", "{name}", "build", "{message}", "x", "{photo}", "x", "{request}", "x").Replace(route)
		method, path, _ := strings.Cut(path, " ")
		status, body := r.call(method, path, "", asPeer(registration.Secret))
		if refused := status == 403 && strings.Contains(body, "not_forwarded"); refused == slices.Contains(open, route) || status == 401 {
			t.Errorf("%s: %d %s", route, status, body)
		}
	}
	for _, route := range open {
		if _, there := r.server.table()[route]; !there {
			t.Errorf("%s is open and does not exist", route)
		}
	}
	if len(open) != 68 {
		t.Errorf("%d routes are open to other SessionBays: is each meant to be, and does peer.APILevel have to go up?", len(open))
	}
}

// What this one heard from a third SessionBay is for its own pages. Else two that are connected to each
// other would tell each other their own alerts.
func TestAPeerHearsOnlyOfThisSessionBay(t *testing.T) {
	r := newRig(t)
	r.check(r.store.AddServer(store.Server{Key: "abcdef", ServerID: otherID, Name: "Box", Transport: store.TransportSSH, Credential: store.CredentialOwnKey}))
	r.check(r.bell.Send(t.Context(), notifier.Event{Key: "own", Title: "own", LedgerID: "a"}))
	r.check(r.bell.Import("abcdef", 1, notifier.Bell{Key: "abcdef~third", Title: "third"}))
	registration, _ := r.connectPeer()
	if _, body := r.call("GET", "/api/notifications?limit=1", "", asPeer(registration.Secret)); strings.Contains(body, "third") || !strings.Contains(body, "own") {
		t.Errorf("a peer: %s", body)
	}
	if _, body := r.call("GET", "/api/notifications", ""); !strings.Contains(body, `"server":"abcdef"`) {
		t.Errorf("the user: %s", body)
	}
	if _, body := r.call("GET", "/api/home", ""); strings.Contains(body, "third") {
		t.Errorf("home: %s", body)
	}

	conn, _, err := websocket.DefaultDialer.Dial(strings.Replace(r.http.URL, "http", "ws", 1)+"/api/notifications/ws", http.Header{peer.SecretHeader: {registration.Secret}})
	r.check(err)
	defer conn.Close()
	// The handler listens a moment after the handshake, so it is told until it hears.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := uint64(2); ; i++ {
			_ = r.bell.Import("abcdef", i, notifier.Bell{Key: "abcdef~third", Title: "third"})
			_ = r.bell.Send(t.Context(), notifier.Event{Key: "own", Title: "own"})
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	r.check(conn.SetReadDeadline(time.Now().Add(10 * time.Second)))
	for range 3 {
		_, message, err := conn.ReadMessage()
		r.check(err)
		if strings.Contains(string(message), "third") {
			t.Fatalf("%s", message)
		}
	}
}

func TestAPeerIsNothingElse(t *testing.T) {
	r := newRig(t)
	registration, _ := r.connectPeer()
	cookie := r.login()
	for name, change := range map[string]func(*http.Request){
		"with the token too": func(q *http.Request) { q.Header.Set(peer.SecretHeader, registration.Secret) },
		"with a login too": func(q *http.Request) {
			browser(cookie)(q)
			q.Header.Set(peer.SecretHeader, registration.Secret)
		},
	} {
		for _, route := range []string{"POST /api/login/code", "DELETE /api/logins", "GET /api/config", "GET /api/diagnostics"} {
			method, path, _ := strings.Cut(route, " ")
			if status, body := r.call(method, path, "", change); status != 403 {
				t.Errorf("%s, %s: %d %s", name, route, status, body)
			}
		}
	}
	for _, path := range []string{"/", "/vscode/", "/index.html"} {
		if status, _ := r.call("GET", path, "", asPeer(registration.Secret)); status != 401 {
			t.Errorf("%s: %d", path, status)
		}
	}
	// A wrong secret is not made good by a token beside it.
	if status, _ := r.call("GET", "/api/agents", "", with(peer.SecretHeader, "wrong")); status != 401 {
		t.Errorf("a wrong secret: %d", status)
	}
	if status, _ := r.call("GET", "/api/agents", "", asPeer(registration.Secret), with("Origin", "https://evil.example")); status != 403 {
		t.Errorf("a foreign origin: %d", status)
	}
}

func TestASecretEndsWithItsConnection(t *testing.T) {
	r := newRig(t)
	first, connection := r.connectPeer()
	second, _ := r.connectPeer()
	if first.Secret == second.Secret || len(first.Secret) < 40 {
		t.Fatal("the secrets are not each its own")
	}
	if first.Hello.Level != peer.APILevel {
		t.Errorf("%+v", first.Hello)
	}
	status := func(secret string) int { s, _ := r.call("GET", "/api/agents", "", asPeer(secret)); return s }
	if status(first.Secret) != 200 || status(second.Secret) != 200 {
		t.Fatal("a peer is not let in")
	}
	_ = connection.Body.Close()
	for deadline := time.Now().Add(10 * time.Second); status(first.Secret) != 401; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the secret outlives its connection")
		}
	}
	if status(second.Secret) != 200 {
		t.Error("the other connection ended too")
	}
	r.server.Stop() // must not wait for bridges
	r.server.Wait()
}

func TestWhoMayRegisterABridge(t *testing.T) {
	r := newRig(t)
	registration, _ := r.connectPeer()
	cookie := r.login()
	for name, c := range map[string]struct {
		change func(*http.Request)
		want   int
	}{"a browser": {browser(cookie), 403}, "a peer": {asPeer(registration.Secret), 403}, "nobody": {noToken, 401}} {
		if status, body := r.call("GET", peer.ConnectPath, "", c.change); status != c.want {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if status, _ := r.call("GET", peer.ConnectPath+"?peer=a%0Ab", ""); status != 400 {
		t.Errorf("a name of two lines: %d", status)
	}
}
