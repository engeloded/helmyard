package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/photos"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const chatID = "0b0e3f0e6f0a4c599a550c1d2e3f4a5b"

type fakeWriter struct {
	wentBack bool
	sent     []supervisor.UserMessage
	outcome  supervisor.Sent
	stop     supervisor.StopResult
	writeErr error

	answered []string // what came, in order
	ref      supervisor.QuestionRef
	answers  []supervisor.QuestionAnswer
	refusal  store.MessageRefusal

	commands []harness.Command
	kept     bool // what StopAgent was told
	queued   []harness.Queued
	screen   supervisor.AgentScreen
	models   []harness.Model
	chosen   supervisor.ModelResult
	modes    supervisor.SessionModes
	moded    supervisor.ModeResult

	plan supervisor.Plan
	made []supervisor.PlanAnswer
}

func (f *fakeWriter) PlanToApprove(context.Context, string) (supervisor.Plan, error) {
	return f.plan, f.writeErr
}

func (f *fakeWriter) AnswerPlan(_ context.Context, _ string, a supervisor.PlanAnswer) (store.SessionMessage, error) {
	f.made = append(f.made, a)
	return f.outcome.SessionMessage, f.writeErr
}

func (f *fakeWriter) SendFromChat(_ context.Context, _, id string, m supervisor.UserMessage) (supervisor.Sent, error) {
	f.sent = append(f.sent, m)
	f.outcome.ID = id
	return f.outcome, f.writeErr
}

func (f *fakeWriter) EditFromChat(_ context.Context, _, id string, ref supervisor.MessageRef, m supervisor.UserMessage) (supervisor.Edited, error) {
	f.answered, f.sent = append(f.answered, ref.Conversation+" "+ref.Entry), append(f.sent, m)
	f.outcome.ID = id
	return supervisor.Edited{Sent: f.outcome, WentBack: f.wentBack}, f.writeErr
}

func (f *fakeWriter) SentFromChat(session, id string) (store.SessionMessage, error) {
	if session != "s1" || id != chatID {
		return store.SessionMessage{}, store.ErrNotFound
	}
	return store.SessionMessage{ID: id, Outcome: store.MessageUnconfirmed}, nil
}

func (f *fakeWriter) AnswerFromChat(_ context.Context, _, id string, ref supervisor.QuestionRef, answers []supervisor.QuestionAnswer) (store.SessionMessage, error) {
	f.answered, f.ref, f.answers = append(f.answered, id), ref, answers
	return f.outcome.SessionMessage, f.writeErr
}

func (f *fakeWriter) DeclineFromChat(_ context.Context, _ string, ref supervisor.QuestionRef) (store.SessionMessage, error) {
	f.answered, f.ref = append(f.answered, "declined"), ref
	return f.outcome.SessionMessage, f.writeErr
}

func (f *fakeWriter) PressDialogKey(_ context.Context, _, key string, seen supervisor.Seen) (store.MessageRefusal, error) {
	f.answered = append(f.answered, strings.TrimSpace(key+" "+seen.Text+" "+seen.Reading))
	return f.refusal, f.writeErr
}

func (f *fakeWriter) EnterSignInAddress(_ context.Context, _, address string, seen supervisor.Seen) (store.MessageRefusal, error) {
	f.answered = append(f.answered, strings.TrimSpace("address "+address+" "+seen.Text+" "+seen.Reading))
	return f.refusal, f.writeErr
}

func (f *fakeWriter) CancelLine(session, id string) (bool, error) {
	f.answered = append(f.answered, "cancel "+session+" "+id)
	return true, f.writeErr
}

func (f *fakeWriter) StopAgent(_ context.Context, _ string, known []supervisor.UserMessage, kept bool) (supervisor.StopResult, error) {
	f.kept = kept
	f.sent = append(f.sent, known...)
	return f.stop, f.writeErr
}

func (f *fakeWriter) SendQueuedNow(_ context.Context, _ string, known []supervisor.UserMessage) (supervisor.QueueResult, error) {
	f.answered, f.sent = append(f.answered, "send"), append(f.sent, known...)
	return supervisor.QueueResult{Outcome: supervisor.QueueDone}, f.writeErr
}

func (f *fakeWriter) TakeBackQueued(_ context.Context, _ string, known []supervisor.UserMessage) (supervisor.QueueResult, error) {
	f.answered, f.sent = append(f.answered, "back"), append(f.sent, known...)
	return supervisor.QueueResult{Outcome: supervisor.QueueRefused, Reason: store.RefusedQueue}, f.writeErr
}

func (f *fakeWriter) Queued(context.Context, string, chat.File) ([]harness.Queued, bool) {
	return f.queued, f.queued != nil
}

func (f *fakeWriter) Commands(context.Context, string) (supervisor.Offer, error) {
	return supervisor.Offer{Commands: f.commands, Loading: true}, f.writeErr
}

func TestChatCommands(t *testing.T) {
	w := &fakeWriter{}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "commands", ""); status != http.StatusOK || body != `{"commands":[],"loading":true}` {
		t.Errorf("none: %d %s", status, body)
	}
	w.commands = []harness.Command{{Name: "/compact", Description: "Free up context"}}
	if status, body := ask(http.MethodGet, "commands", ""); status != http.StatusOK || body != `{"commands":[{"name":"/compact","description":"Free up context"}],"loading":true}` {
		t.Errorf("one: %d %s", status, body)
	}
	w.writeErr = store.ErrNotFound
	if status, _ := ask(http.MethodGet, "commands", ""); status != http.StatusNotFound {
		t.Errorf("no session: %d", status)
	}
	for _, err := range []error{supervisor.ErrStarting, supervisor.ErrStartQuestion} {
		w.writeErr = err
		if status, body := ask(http.MethodGet, "commands", ""); status != http.StatusConflict {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// chatWriteServer returns a function that asks a server with real photo storage.
func chatWriteServer(t *testing.T, w *fakeWriter) func(method, path, body string) (int, string) {
	t.Helper()
	r := newRig(t)
	r.sup.fakeWriter = *w
	r.server.cfg.Photos = photos.New(filepath.Join(t.TempDir(), "photos"))
	r.server.results.dir = t.TempDir()
	return func(method, path, body string) (int, string) {
		r.sup.fakeWriter = *w
		defer func() { *w = r.sup.fakeWriter }()
		return r.call(method, "/api/sessions/s1/chat/"+path, body)
	}
}

func TestChatSend(t *testing.T) {
	for name, tc := range map[string]struct {
		body    string
		outcome supervisor.Sent
		err     error
		status  int
		want    string
		types   bool
	}{
		"delivered": {body: `{"id":"` + chatID + `","text":" hello\n"}`, outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageDelivered}}, status: 200, want: `{"id":"` + chatID + `","outcome":"delivered"}`, types: true},
		"a menu":    {body: `{"id":"` + chatID + `","text":"hello"}`, outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageDelivered}, OpenedMenu: true}, status: 200, want: `{"id":"` + chatID + `","opened_menu":true,"outcome":"delivered"}`, types: true},
		"refused":   {body: `{"id":"` + chatID + `","text":"hello"}`, outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageRefused, Reason: store.RefusedDraft}}, status: 200, want: `{"id":"` + chatID + `","outcome":"refused","reason":"draft"}`, types: true},
		"an agent error": {body: `{"id":"` + chatID + `","text":"hello"}`, outcome: supervisor.Sent{
			SessionMessage: store.SessionMessage{Outcome: store.MessageRefused, Reason: store.RefusedNotSubmitted}, Detail: "Could not save the image",
		}, status: 200, want: `{"detail":"Could not save the image","id":"` + chatID + `","outcome":"refused","reason":"not-submitted"}`, types: true},
		"a fault":         {body: `{"id":"` + chatID + `","text":"hello"}`, err: errors.New("secret detail"), status: 500, want: `{"error":"The daemon could not do that."}`, types: true},
		"no id":           {body: `{"text":"hello"}`, status: 400},
		"empty":           {body: `{"id":"` + chatID + `","text":" \n"}`, status: 400},
		"escape codes":    {body: `{"id":"` + chatID + `","text":"he\u001b[201~l\u001b[31mlo\u0007"}`, status: 200, types: true},
		"only codes":      {body: `{"id":"` + chatID + `","text":"\u001b[201~\r\n"}`, status: 400},
		"a path":          {body: `{"id":"` + chatID + `","photos":["../ledger.db"]}`, status: http.StatusGone},
		"gone":            {body: `{"id":"` + chatID + `","photos":["photo-ABCDEF.png"]}`, status: http.StatusGone},
		"a plan and text": {body: `{"id":"` + chatID + `","start":"v1","text":"hello"}`, status: 400},
		"many photos":     {body: `{"id":"` + chatID + `","photos":["a","b","c","d","e","f","g"]}`, status: 400},
	} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWriter{outcome: tc.outcome, writeErr: tc.err}
			status, body := chatWriteServer(t, w)(http.MethodPost, "messages", tc.body)
			if status != tc.status || tc.want != "" && body != tc.want {
				t.Errorf("answer = %d %s, want %d %s", status, body, tc.status, tc.want)
			}
			if tc.types != (len(w.sent) == 1) || tc.types && w.sent[0].Text != "hello" {
				t.Errorf("sent %+v", w.sent)
			}
		})
	}
}

// Only a request that says so has a shell run the text.
func TestChatShellLine(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		status int
		shell  bool
	}{
		"a shell line":          {`"text":"!ls","shell":true`, 200, true},
		"a message with a mark": {`"text":"!ls"`, 200, false},
		"no mark":               {`"text":"ls","shell":true`, 400, false},
		"no command":            {`"text":"! ","shell":true`, 400, false},
		"a space before":        {`"text":" !ls","shell":true`, 400, false},
		"a line break before":   {`"text":"\n!ls","shell":true`, 400, false},
		"photos":                {`"text":"!ls","photos":["a"],"shell":true`, 400, false},
		"a plan":                {`"start":"v1","shell":true`, 400, false},
	} {
		w := &fakeWriter{outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageDelivered}}}
		status, body := chatWriteServer(t, w)(http.MethodPost, "messages", `{"id":"`+chatID+`",`+tc.body+`}`)
		if status != tc.status || (status == 200) != (len(w.sent) == 1) || len(w.sent) == 1 && w.sent[0].Shell != tc.shell {
			t.Errorf("%s: %d %s, sent %+v", name, status, body, w.sent)
		}
	}
}

func TestChatStartsAPlan(t *testing.T) {
	w := &fakeWriter{outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageRefused, Reason: store.RefusedChanged}}}
	status, body := chatWriteServer(t, w)(http.MethodPost, "messages", `{"id":"`+chatID+`","start":"v1"}`)
	if want := `{"id":"` + chatID + `","outcome":"refused","reason":"changed"}`; status != http.StatusOK || body != want || len(w.sent) != 1 || w.sent[0].Start != "v1" {
		t.Errorf("answer = %d %s; sent %+v", status, body, w.sent)
	}
}

func TestChatPhotosOfAMessage(t *testing.T) {
	w := &fakeWriter{outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageDelivered}}}
	ask := chatWriteServer(t, w)
	const png = "\x89PNG\r\n\x1a\nxx"
	status, body := ask(http.MethodPost, "photos", png)
	var stored struct{ Name string }
	if err := json.Unmarshal([]byte(body), &stored); err != nil || status != 200 || strings.Contains(body, "/") {
		t.Fatalf("upload = %d %s", status, body)
	}
	if status, body = ask(http.MethodGet, "photos/"+stored.Name, ""); status != 200 || body != strings.TrimSpace(png) {
		t.Fatalf("preview = %d %q", status, body)
	}
	if status, _ = ask(http.MethodGet, "photos/photo-NOPE.png", ""); status != 404 {
		t.Fatalf("a missing one = %d", status)
	}
	if status, _ = ask(http.MethodPost, "photos", "text"); status != http.StatusUnsupportedMediaType {
		t.Fatalf("a text = %d", status)
	}
	if status, body = ask(http.MethodPost, "messages", `{"id":"`+chatID+`","photos":["`+stored.Name+`"]}`); status != 200 {
		t.Fatalf("send = %d %s", status, body)
	}
	if _, err := os.Stat(w.sent[0].Photos[0]); err != nil || !filepath.IsAbs(w.sent[0].Photos[0]) {
		t.Fatalf("photos %v: %v", w.sent[0].Photos, err)
	}
}

func TestChatSentAndStop(t *testing.T) {
	w := &fakeWriter{stop: supervisor.StopResult{Outcome: supervisor.StopDone, Returned: supervisor.Returned{Messages: []supervisor.UserMessage{{Text: "hello", Photos: []string{"/x/a.png"}}}, Left: true}}}
	ask := chatWriteServer(t, w)
	got := []string{}
	for _, r := range [][2]string{{http.MethodGet, "messages/" + chatID}, {http.MethodGet, "messages/other"}, {http.MethodPost, "stop"}} {
		_, body := ask(r[0], r[1], `{"id":"`+chatID+`"}`)
		got = append(got, body)
	}
	want := []string{`{"id":"` + chatID + `","outcome":"unconfirmed"}`, `{"error":"There is no such thing."}`, `{"left":true,"outcome":"stopped","returned":[{"text":"hello","photos":["a.png"]}]}`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

// A shell line that waits has no other way back than this.
func TestChatCancelShellLine(t *testing.T) {
	w := &fakeWriter{}
	status, body := chatWriteServer(t, w)(http.MethodDelete, "messages/"+chatID, "")
	if status != 200 || body != `{"cancelled":true}` || strings.Join(w.answered, "|") != "cancel s1 "+chatID {
		t.Fatalf("%d %s, %q", status, body, w.answered)
	}
}

// Another site cannot take a line back in the user's browser.
func TestChatCancelNeedsTheOwnOrigin(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	path := "/api/sessions/s1/chat/messages/" + chatID
	if status, _ := r.call(http.MethodDelete, path, "", browser(cookie, with("Origin", "https://evil.example"))); status != http.StatusForbidden || len(r.sup.answered) > 0 {
		t.Errorf("another origin: %d, %q", status, r.sup.answered)
	}
	if status, _ := r.call(http.MethodDelete, path, "", noToken); status != http.StatusUnauthorized || len(r.sup.answered) > 0 {
		t.Errorf("nobody: %d, %q", status, r.sup.answered)
	}
	if status, _ := r.call(http.MethodDelete, path, "", browser(cookie, with("Origin", r.page))); status != http.StatusOK || len(r.sup.answered) != 1 {
		t.Errorf("the page: %d, %q", status, r.sup.answered)
	}
}

// The page where Stop was pressed may not be the one that sent the shell line.
func TestChatStopReturnsTheShellLine(t *testing.T) {
	w := &fakeWriter{stop: supervisor.StopResult{Outcome: supervisor.StopRefused, Reason: store.RefusedBusy, Line: &supervisor.WaitingLine{ID: "m", Text: "!ls", Why: store.RefusedShellBusy}}}
	_, body := chatWriteServer(t, w)(http.MethodPost, "stop", `{"id":"`+chatID+`"}`)
	if want := `{"line":{"id":"m","text":"!ls","since":"0001-01-01T00:00:00Z","why":"shell-busy"},"outcome":"refused","reason":"busy","returned":[]}`; body != want {
		t.Errorf("body = %s", body)
	}
}

func TestChatAnswers(t *testing.T) {
	const ref = `"id":"` + chatID + `","conversation":"c","entry":"12.0"`
	for name, tc := range map[string]struct {
		path, body string
		err        error
		refusal    store.MessageRefusal
		status     int
		want       string
		came       string
	}{
		"an answer":             {path: "answers", body: `{` + ref + `,"answers":[{"choices":[1]},{"choices":[],"own":"mine"}]}`, status: 200, want: `{"id":"","outcome":"delivered"}`, came: chatID},
		"none":                  {path: "answers", body: `{` + ref + `,"decline":true}`, status: 200, want: `{"id":"","outcome":"delivered"}`, came: "declined"},
		"one with a mark":       {path: "answers", body: `{` + ref + `}`, err: supervisor.ErrMarkedAnswer, status: 400, came: chatID},
		"one that is off":       {path: "answers", body: `{` + ref + `}`, err: supervisor.ErrBadAnswer, status: 400, came: chatID},
		"of another time":       {path: "answers", body: `{` + ref + `}`, err: chat.ErrStartAgain, status: 409, came: chatID},
		"without an id":         {path: "answers", body: `{"entry":"12.0"}`, status: 400},
		"a key":                 {path: "keys", body: `{"key":"Up","seen":"1. Yes"}`, status: 200, want: `{"pressed":true}`, came: "Up 1. Yes"},
		"a key that waits":      {path: "keys", body: `{"key":"1","seen":"x"}`, refusal: store.RefusedQuestion, status: 200, want: `{"pressed":false,"reason":"question"}`, came: "1 x"},
		"a line":                {path: "keys", body: `{"line":"Deny","seen":"x","reading":"r.1"}`, status: 200, want: `{"pressed":true}`, came: "line Deny x r.1"},
		"an address":            {path: "keys", body: `{"address":"http://localhost/?code=1","seen":"x","reading":"r.1"}`, status: 200, want: `{"pressed":true}`, came: "address http://localhost/?code=1 x r.1"},
		"an address and a line": {path: "keys", body: `{"address":"a","line":"Deny","seen":"x"}`, status: 400},
		"an endless address":    {path: "keys", body: `{"address":"` + strings.Repeat("a", 4097) + `","seen":"x"}`, status: 400},
		"a line and a key":      {path: "keys", body: `{"line":"Deny","key":"1","seen":"x"}`, status: 400},
		"neither":               {path: "keys", body: `{"seen":"x"}`, status: 400},
		"no such key":           {path: "keys", body: `{"key":"C-c","seen":"x"}`, status: 400},
	} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWriter{writeErr: tc.err, refusal: tc.refusal}
			w.outcome.Outcome = store.MessageDelivered
			status, body := chatWriteServer(t, w)(http.MethodPost, tc.path, tc.body)
			if status != tc.status || tc.want != "" && body != tc.want || strings.Join(w.answered, ",") != tc.came {
				t.Errorf("%d %s; came %q", status, body, w.answered)
			}
			if name == "an answer" && (w.ref != (supervisor.QuestionRef{Conversation: "c", Entry: "12.0"}) || len(w.answers) != 2 || w.answers[0].Choices[0] != 1 || w.answers[1].Own != "mine") {
				t.Errorf("got %+v %+v", w.ref, w.answers)
			}
		})
	}
}

// chatWriteServerIn keeps the results in that directory.
func chatWriteServerIn(t *testing.T, w *fakeWriter, results string) func(method, path, body string) (int, string) {
	t.Helper()
	r := newRig(t)
	r.sup.fakeWriter = *w
	r.server.results.dir = results
	return func(method, path, body string) (int, string) {
		r.sup.fakeWriter = *w
		defer func() { *w = r.sup.fakeWriter }()
		return r.call(method, "/api/sessions/s1/chat/"+path, body)
	}
}

func TestChatQueue(t *testing.T) {
	w := &fakeWriter{}
	ask := chatWriteServer(t, w)
	const known = `"known":[{"text":"a\nb"},{"text":"gone","photos":["photo-NOPE.png"]}]`
	long := `{"text":"` + strings.Repeat("\u00e9", maxMessageBytes/2) + `"},`
	n := 0
	for body, want := range map[string]string{
		`{"action":"send","known":[` + strings.Repeat(long, maxKnown-1) + `{"text":"x"}]}`: `200 {"outcome":"done","returned":[]}`,
		`{"action":"send",` + known + `}`:                                                  `200 {"outcome":"done","returned":[]}`,
		`{"action":"back",` + known + `}`:                                                  `200 {"outcome":"refused","reason":"queue","returned":[]}`,
		`{"action":"drop"}`:                                                                `400 {"error":"the action is send or back"}`,
		`{`:                                                                                `400 {"error":"invalid request body: unexpected EOF"}`,

		`{"known":[` + strings.Repeat(`{},`, maxKnown) + `{}]}`: `400 {"error":"too many messages"}`,
	} {
		w.sent = nil
		n++
		status, got := ask(http.MethodPost, "queue", strings.Replace(body, `{"`, fmt.Sprintf(`{"id":"%032x","`, n), 1))
		if got = fmt.Sprintf("%d %s", status, got); got != want {
			t.Errorf("%.40s: %s, want %s", body, got, want)
		}
		if strings.Contains(body, known) && !reflect.DeepEqual(w.sent, []supervisor.UserMessage{{Text: "a\nb"}}) {
			t.Errorf("%.40s: known %+v", body, w.sent)
		}
	}
}

// The connection can end before the answer, and the daemon before the page is back.
func TestChatResultIsKept(t *testing.T) {
	dir := t.TempDir()
	w := &fakeWriter{stop: supervisor.StopResult{Outcome: supervisor.StopDone, Returned: supervisor.Returned{Messages: []supervisor.UserMessage{{Text: "hello"}}}}}
	const result, came = "results/" + chatID, `200 {"outcome":"stopped","returned":[{"text":"hello","photos":[]}]}`
	expect := func(ask func(method, path, body string) (int, string), method, path, want string) {
		t.Helper()
		status, got := ask(method, path, `{"id":"`+chatID+`"}`)
		if got = strings.TrimSpace(fmt.Sprintf("%d %s", status, got)); got != want {
			t.Errorf("%s %s: %s, want %s", method, path, got, want)
		}
	}
	ask := chatWriteServerIn(t, w, dir)
	expect(ask, http.MethodGet, result, `404 {"error":"no such request"}`)
	expect(ask, http.MethodPost, "stop", came)
	w.stop = supervisor.StopResult{Outcome: supervisor.StopNotWorking}
	expect(ask, http.MethodPost, "stop", came) // it is not done again
	ask = chatWriteServerIn(t, w, dir)         // the daemon was restarted
	expect(ask, http.MethodGet, result, came)
	expect(ask, http.MethodDelete, result, "204")
	expect(ask, http.MethodDelete, result, "204")
	expect(ask, http.MethodGet, result, `404 {"error":"no such request"}`)

	// It ended while it pressed the keys.
	results := chatResults{dir: dir}
	if err := results.write(results.path("s1", chatID), nil); err != nil {
		t.Fatal(err)
	}
	expect(ask, http.MethodGet, result, `200 {"lost":true,"outcome":"unconfirmed","returned":[]}`)
	results.prune(time.Now().Add(time.Minute))
	expect(ask, http.MethodGet, result, `404 {"error":"no such request"}`)
}

// Without a place for what comes back nothing is taken back, but an agent can still be stopped.
func TestChatResultCannotBeStored(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{file, filepath.Join(file, "sub")} {
		w := &fakeWriter{stop: supervisor.StopResult{Outcome: supervisor.StopDone}, kept: true}
		ask := chatWriteServerIn(t, w, dir)
		if status, got := ask(http.MethodPost, "stop", `{"id":"`+chatID+`"}`); status != 200 || got != `{"outcome":"stopped","returned":[]}` || w.kept {
			t.Errorf("stop: %d %s, kept %t", status, got, w.kept)
		}
		if status, got := ask(http.MethodPost, "queue", `{"id":"`+chatID+`","action":"back"}`); status != 200 || got != `{"outcome":"refused","reason":"unkept","returned":[]}` {
			t.Errorf("take back: %d %s", status, got)
		}
	}
}

// A page that asks again meanwhile waits for the same result. A request that failed can be made again.
func TestChatResultOnce(t *testing.T) {
	results := &chatResults{dir: t.TempDir()}
	begun, end := make(chan struct{}), make(chan struct{})
	first := make(chan string)
	go func() {
		got, err := results.once(t.Context(), "s", "a", func(bool) (map[string]any, error) {
			close(begun)
			<-end
			return map[string]any{"n": 1}, nil
		})
		first <- fmt.Sprint(string(got), err)
	}()
	<-begun
	second := make(chan string)
	go func() {
		got, err := results.once(t.Context(), "s", "a", func(bool) (map[string]any, error) { return nil, errors.New("done twice") })
		second <- fmt.Sprint(string(got), err)
	}()
	close(end)
	for _, got := range []string{<-first, <-second} {
		if got != `{"n":1}<nil>` {
			t.Error(got)
		}
	}
	if _, err := results.once(t.Context(), "s", "b", func(bool) (map[string]any, error) { return nil, store.ErrNotFound }); !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
	if _, err := results.wait(t.Context(), "s", "b"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
}

func (f *fakeWriter) ChooseDialogLine(_ context.Context, _, line string, seen supervisor.Seen) (store.MessageRefusal, error) {
	f.answered = append(f.answered, "line "+line+" "+seen.Text+" "+seen.Reading)
	return f.refusal, f.writeErr
}

func (f *fakeWriter) AgentReady(context.Context, string) (bool, error) { return false, nil }

func (f *fakeWriter) AgentScreen(context.Context, string) (supervisor.AgentScreen, error) {
	return f.screen, f.writeErr
}

func TestChatScreenAndLines(t *testing.T) {
	w := &fakeWriter{screen: supervisor.AgentScreen{Hold: supervisor.HoldMenu, Text: "1. a", Reading: "r.1", SetupShown: harness.SetupShown{Now: harness.Setup{Mode: "plan mode"}}}}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "screen", ""); status != 200 || body != `{"answered":false,"began":{},"cut":false,"fresh":false,"hold":"menu","idle":false,"line":null,"now":{"mode":"plan mode"},"reading":"r.1","said":null,"servers":null,"start":false,"text":"1. a","time_left":"","unread":false,"waits":false,"works":false}` {
		t.Errorf("screen: %d %s", status, body)
	}
	w.writeErr = errors.New("no pane")
	if status, _ := ask(http.MethodGet, "screen", ""); status < 500 {
		t.Errorf("without a screen: %d", status)
	}
	w.writeErr = nil
	if status, body := ask(http.MethodPost, "keys", `{"line":"Deny","seen":"x","reading":"r.1"}`); status != 200 || body != `{"pressed":true}` {
		t.Errorf("line: %d %s", status, body)
	}
	if len(w.answered) != 1 || w.answered[0] != "line Deny x r.1" {
		t.Errorf("came %q", w.answered)
	}
	for _, body := range []string{`{}`, `{"key":"1","line":"Deny"}`} {
		if status, _ := ask(http.MethodPost, "keys", body); status != http.StatusBadRequest {
			t.Errorf("%s: %d", body, status)
		}
	}
}

func TestChatPlan(t *testing.T) {
	w := &fakeWriter{plan: supervisor.Plan{ID: "p1", Text: "# Do it", Choices: []supervisor.PlanChoice{{Number: 1, Label: "Yes"}, {Number: 2, Label: "Change it", Own: true}}, Reading: "r.1"}}
	ask := chatWriteServer(t, w)
	if status, body := ask(http.MethodGet, "plan", ""); status != http.StatusOK || body != `{"id":"p1","text":"# Do it","choices":[{"number":1,"label":"Yes"},{"number":2,"label":"Change it","own":true}],"reading":"r.1"}` {
		t.Errorf("the plan: %d %s", status, body)
	}
	w.outcome.SessionMessage = store.SessionMessage{Outcome: store.MessageDelivered}
	if status, body := ask(http.MethodPost, "plan", `{"plan":"p1","number":2,"label":"Change it","own":"Smaller","reading":"r.1"}`); status != http.StatusOK || body != `{"outcome":"delivered"}` {
		t.Errorf("a choice: %d %s", status, body)
	}
	if want := (supervisor.PlanAnswer{Plan: "p1", Number: 2, Label: "Change it", Own: "Smaller", Reading: "r.1"}); len(w.made) != 1 || w.made[0] != want {
		t.Errorf("made %+v", w.made)
	}
	w.outcome.SessionMessage = store.SessionMessage{Outcome: store.MessageRefused, Reason: store.RefusedQuestion}
	if status, body := ask(http.MethodPost, "plan", `{"plan":"p1","number":0}`); status != http.StatusOK || body != `{"outcome":"refused","reason":"question"}` {
		t.Errorf("refused: %d %s", status, body)
	}
	for _, bad := range []string{`{`, `{"number":1}`, `{"plan":"p1","number":10}`, `{"plan":"p1","number":-1}`} {
		if status, _ := ask(http.MethodPost, "plan", bad); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
	if len(w.made) != 2 {
		t.Errorf("a bad answer went through: %+v", w.made)
	}
	w.writeErr = supervisor.ErrBadAnswer
	if status, _ := ask(http.MethodPost, "plan", `{"plan":"p1","number":2}`); status != http.StatusBadRequest {
		t.Errorf("without words: %d", status)
	}
}

func TestChatEdit(t *testing.T) {
	const body = `{"id":"` + chatID + `","text":" other words ","conversation":"c~1","entry":"20.0"}`
	delivered := supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageDelivered}}
	for name, tc := range map[string]struct {
		writer fakeWriter
		body   string
		status int
		want   string
		asked  int
	}{
		"sent":             {fakeWriter{outcome: delivered, wentBack: true}, body, 200, `{"id":"` + chatID + `","outcome":"delivered","went_back":true}`, 1},
		"nothing changed":  {fakeWriter{outcome: supervisor.Sent{SessionMessage: store.SessionMessage{Outcome: store.MessageRefused, Reason: store.RefusedUnfound}}}, body, 200, `{"id":"` + chatID + `","outcome":"refused","reason":"unfound"}`, 1},
		"a fault after it": {fakeWriter{wentBack: true, writeErr: errors.New("secret detail")}, body, 200, `{"id":"` + chatID + `","outcome":"unconfirmed","went_back":true}`, 1},
		"no text":          {fakeWriter{}, `{"id":"` + chatID + `","entry":"20.0"}`, 400, `{"error":"the message is empty"}`, 0},
		"a plan's start":   {fakeWriter{}, `{"id":"` + chatID + `","entry":"20.0","start":"v1"}`, 400, `{"error":"a message cannot become the start of a plan, or a shell line"}`, 0},
		"a shell line":     {fakeWriter{}, `{"id":"` + chatID + `","entry":"20.0","text":"!ls","shell":true}`, 400, `{"error":"a message cannot become the start of a plan, or a shell line"}`, 0},
	} {
		w := tc.writer
		ask := chatWriteServer(t, &w)
		for range 2 { // the page asks again when it lost the answer
			if status, got := ask(http.MethodPost, "edits", tc.body); status != tc.status || got != tc.want {
				t.Errorf("%s: %d %s, want %s", name, status, got, tc.want)
			}
		}
		if len(w.sent) != tc.asked || tc.asked > 0 && (w.sent[0].Text != "other words" || w.answered[0] != "c~1 20.0") {
			t.Errorf("%s: %+v %q", name, w.sent, w.answered)
		}
	}
	w := &fakeWriter{}
	notADirectory := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADirectory, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if status, got := chatWriteServerIn(t, w, notADirectory)(http.MethodPost, "edits", body); status != 200 || !strings.Contains(got, `"unkept"`) || len(w.sent) > 0 {
		t.Errorf("when the result cannot be kept: %d %s, %+v", status, got, w.sent)
	}
}

// A paste from a terminal is cleaned, and what that brings to the start of the text runs nothing.
func TestChatCleansWhatIsTyped(t *testing.T) {
	send := func(path, body string) *fakeWriter {
		t.Helper()
		w := &fakeWriter{}
		if status, got := chatWriteServer(t, w)(http.MethodPost, path, body); status != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, status, got)
		}
		return w
	}
	for given, want := range map[string]string{
		`one\r\ntwo\rthree\tfour`: "one\ntwo\nthree\tfour",
		`\u001b[32m/exit`:         " /exit",
		`\u001b[32m!rm x`:         " !rm x",
		`\u001b[0m  /compact\r\n`: " /compact",
		`/compact`:                "/compact",
	} {
		if w := send("messages", `{"id":"`+chatID+`","text":"`+given+`"}`); len(w.sent) != 1 || w.sent[0].Text != want || w.sent[0].Shell {
			t.Errorf("%s: sent %+v, want %q", given, w.sent, want)
		}
	}
	if w := send("messages", `{"id":"`+chatID+`","text":"!echo \u001b[1mhi","shell":true}`); len(w.sent) != 1 || w.sent[0].Text != "!echo hi" || !w.sent[0].Shell {
		t.Errorf("shell: %+v", w.sent)
	}
	for _, text := range []string{`\u001b[0m!ls`, `!\u001b[0m`} {
		w := &fakeWriter{}
		if status, _ := chatWriteServer(t, w)(http.MethodPost, "messages", `{"id":"`+chatID+`","text":"`+text+`","shell":true}`); status != http.StatusBadRequest || len(w.sent) != 0 {
			t.Errorf("shell %s: %d %+v", text, status, w.sent)
		}
	}
	if w := send("answers", `{"id":"`+chatID+`","answers":[{"own":"a\u001b[201~b"}]}`); len(w.answers) != 1 || w.answers[0].Own != "ab" {
		t.Errorf("answer: %+v", w.answers)
	}
	if w := send("plan", `{"plan":"p","number":1,"own":"a\u001b[201~b"}`); len(w.made) != 1 || w.made[0].Own != "ab" {
		t.Errorf("plan: %+v", w.made)
	}
}
