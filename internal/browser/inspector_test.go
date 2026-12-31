package browser

import (
	"context"
	"encoding/json"
	"testing"
)

func inspectorJSON(value string) json.RawMessage { return json.RawMessage(value) }

func TestInspectorDeniesPrivilegedCommandsAndForeignSessions(t *testing.T) {
	i := inspectorTestState()
	for _, method := range []string{
		"Page.navigate", "Page.navigateToHistoryEntry", "Target.createTarget", "Target.attachToTarget",
		"Target.sendMessageToTarget", "Browser.setDownloadBehavior", "DOM.setFileInputFiles",
		"Page.setInterceptFileChooserDialog", "Fetch.enable", "Network.setExtraHTTPHeaders",
		"Network.loadNetworkResource", "Security.setIgnoreCertificateErrors", "Runtime.callFunctionOn",
	} {
		command := inspectorRequest{Method: method}
		if _, ok := i.plan(command); ok {
			t.Errorf("allowed %s", method)
		}
	}
	if _, ok := i.plan(inspectorRequest{Method: "Runtime.enable", Session: "private-root"}); ok {
		t.Fatal("allowed raw session ID")
	}
}

func TestInspectorEvaluationUsesVerifiedUniqueContext(t *testing.T) {
	i := inspectorTestState()
	p := inspectorRequest{Method: "Runtime.evaluate", Params: inspectorJSON(
		`{"contextId":8,"expression":"2+2","includeCommandLineAPI":true,"userGesture":true,"allowUnsafeEvalBlockedByCSP":true}`)}
	if _, ok := i.plan(p); ok {
		t.Fatal("allowed unobserved context")
	}
	i.track(i.page, cdpEvent{Method: "Runtime.executionContextCreated", Params: inspectorJSON(
		`{"context":{"id":8,"uniqueId":"unique-8","origin":"https://page.test","auxData":{"isDefault":true,"frameId":"root"}}}`)})
	command, ok := i.plan(p)
	if !ok {
		t.Fatal("denied verified execution context")
	}
	wire, err := json.Marshal(command.params)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["uniqueContextId"] != "unique-8" || fields["contextId"] != nil ||
		fields["includeCommandLineAPI"] != false || fields["userGesture"] != false ||
		fields["allowUnsafeEvalBlockedByCSP"] != false {
		t.Fatalf("unexpected evaluation parameters: %s", wire)
	}
	i.track(i.page, cdpEvent{Method: "Page.frameNavigated", Params: inspectorJSON(
		`{"frame":{"id":"root","url":"https://page.test/next","loaderId":"replacement","securityOrigin":"https://page.test"}}`)})
	if _, ok := i.plan(p); ok {
		t.Fatal("allowed execution context after navigation")
	}
}

func TestInspectorFrameOwnership(t *testing.T) {
	i := inspectorTestState()
	i.frames["child"] = inspectorFrame{ID: "child", Parent: "root", URL: "https://page.test/child"}
	i.frames["foreign"] = inspectorFrame{ID: "foreign", Parent: "root", URL: "https://other.test"}
	i.frames["nested"] = inspectorFrame{ID: "nested", Parent: "foreign", URL: "https://page.test/nested"}
	for _, tc := range []struct {
		frame string
		owned bool
	}{{"root", true}, {"child", true}, {"foreign", false}, {"nested", false}, {"missing", false}} {
		params, err := json.Marshal(map[string]string{"frameId": tc.frame, "url": "https://page.test/source.js"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := i.plan(inspectorRequest{Method: "Page.getResourceContent", Params: params}); ok != tc.owned {
			t.Errorf("frame %q allowed=%v, want %v", tc.frame, ok, tc.owned)
		}
	}
}

func inspectorTestState() *Inspector {
	return &Inspector{
		lifetime:  context.Background(),
		page:      newInspectorTarget("private-root"),
		rootFrame: "root",
		frames: map[string]inspectorFrame{
			"root": {ID: "root", URL: "https://page.test/", Loader: "initial"},
		},
		children: make(map[string]*inspectorTarget),
	}
}

func TestInspectorWorkerRequiresOwnedParentAndTranslatesSession(t *testing.T) {
	i := inspectorTestState()
	i.events = make(chan []byte, 4)
	i.maintenance = make(chan inspectorMaintenance, 4)
	i.autoAttach = true

	foreign := inspectorJSON(`{"sessionId":"foreign-session","targetInfo":{
		"type":"worker","url":"https://page.test/worker.js","parentFrameId":"unknown"},"waitingForDebugger":false}`)
	if !i.attachChild(foreign) || len(i.children) != 0 || len(i.events) != 0 {
		t.Fatal("forwarded a worker without verified ancestry")
	}
	if job := <-i.maintenance; job != (inspectorMaintenance{session: "foreign-session"}) {
		t.Fatalf("unexpected worker maintenance: %+v", job)
	}
	owned := inspectorJSON(`{"sessionId":"private-worker","targetInfo":{
		"type":"worker","url":"https://page.test/worker.js","parentFrameId":"root"},"waitingForDebugger":false}`)
	if !i.attachChild(owned) || len(i.children) != 1 {
		t.Fatal("did not attach verified worker")
	}
	if job := <-i.maintenance; job != (inspectorMaintenance{session: "private-worker", resume: true}) {
		t.Fatalf("unexpected worker maintenance: %+v", job)
	}
	var event cdpEvent
	if err := json.Unmarshal(<-i.events, &event); err != nil {
		t.Fatal(err)
	}
	alias := inspectorString(event.Params, "sessionId")
	if alias != "worker-1" {
		t.Fatalf("announced %q, want worker-1", alias)
	}
	if _, ok := i.plan(inspectorRequest{Method: "Runtime.enable", Session: alias}); !ok {
		t.Fatal("denied worker alias")
	}
	if _, ok := i.plan(inspectorRequest{Method: "Runtime.enable", Session: "private-worker"}); ok {
		t.Fatal("accepted private session ID")
	}
	i.pageEvent(cdpEvent{Method: "Page.frameNavigated", Params: inspectorJSON(
		`{"frame":{"id":"root","url":"https://page.test/next","loaderId":"replacement"}}`)})
	if _, ok := i.plan(inspectorRequest{Method: "Runtime.enable", Session: alias}); ok {
		t.Fatal("accepted previous document worker")
	}
	if job := <-i.maintenance; job != (inspectorMaintenance{session: "private-worker"}) {
		t.Fatalf("unexpected worker maintenance: %+v", job)
	}
}

func TestInspectorNetworkAndStorageGrantsRetireOnNavigation(t *testing.T) {
	i := inspectorTestState()
	body := inspectorRequest{Method: "Network.getResponseBody", Params: inspectorJSON(`{"requestId":"request"}`)}
	if _, ok := i.plan(body); ok {
		t.Fatal("allowed unobserved request")
	}
	i.track(i.page, cdpEvent{Method: "Network.requestWillBeSent", Params: inspectorJSON(
		`{"requestId":"request","frameId":"root","loaderId":"initial","request":{"url":"https://page.test/data"}}`)})
	if _, ok := i.plan(body); !ok {
		t.Fatal("denied observed request owned by current document")
	}
	storage := inspectorRequest{Method: "DOMStorage.getDOMStorageItems", Params: inspectorJSON(
		`{"storageId":{"storageKey":"https://page.test/","isLocalStorage":true}}`)}
	if _, ok := i.plan(storage); ok {
		t.Fatal("allowed unobserved storage key")
	}
	storageKey := inspectorRequest{Method: "Storage.getStorageKey", Params: inspectorJSON(`{"frameId":"root"}`)}
	if i.recordResult(storageKey, i.page, inspectorJSON(`{"storageKey":"https://page.test/^0https://foreign.test"}`)) {
		t.Fatal("accepted unrelated partitioned storage")
	}
	if !i.recordResult(storageKey, i.page, inspectorJSON(`{"storageKey":"https://page.test/"}`)) {
		t.Fatal("denied observed origin storage key")
	}
	if _, ok := i.plan(storage); !ok {
		t.Fatal("denied observed origin storage")
	}
	i.track(i.page, cdpEvent{Method: "Page.frameNavigated", Params: inspectorJSON(
		`{"frame":{"id":"root","url":"https://page.test/next","loaderId":"replacement"}}`)})
	for _, request := range []inspectorRequest{body, storage} {
		if _, ok := i.plan(request); ok {
			t.Errorf("%s retained a previous document grant", request.Method)
		}
	}
}

func TestInspectorObjectsAreOnlyMintedByProtocolObjects(t *testing.T) {
	i := inspectorTestState()
	i.page.recordObjects(inspectorJSON(`{"result":{"type":"object","value":{"objectId":"synthetic"}}}`))
	i.page.recordObjects(inspectorJSON(`{"result":[{"name":"property","value":{"type":"object","objectId":"known"}}]}`))
	for _, tc := range []struct {
		id      string
		allowed bool
	}{{"synthetic", false}, {"known", true}, {"unknown", false}} {
		params, err := json.Marshal(map[string]string{"objectId": tc.id})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := i.plan(inspectorRequest{Method: "Runtime.getProperties", Params: params}); ok != tc.allowed {
			t.Errorf("%s allowed=%v, want %v", tc.id, ok, tc.allowed)
		}
	}
}

func TestInspectorOriginRetainsBrowserOriginBoundaries(t *testing.T) {
	for _, pair := range [][2]string{
		{"http://127.0.0.1/", "http://[::ffff:127.0.0.1]/"},
		{"https://example.test/", "https://example.test./"},
	} {
		a, b := inspectorOrigin(pair[0]), inspectorOrigin(pair[1])
		if a == "" || b == "" || a == b {
			t.Fatalf("browser origins collapsed: %q, %q", a, b)
		}
	}
}

func TestInspectorKeepsTheProvisionalDocumentRequestAtCommit(t *testing.T) {
	page := newInspectorTarget("page")
	i := &Inspector{
		page: page, rootFrame: "root",
		frames: map[string]inspectorFrame{"root": {ID: "root", Loader: "previous", URL: "https://before.test/"}},
	}
	sendNetwork := func(params string) bool {
		return i.trackNetwork(page, cdpEvent{Method: "Network.requestWillBeSent", Params: json.RawMessage(params)})
	}
	if !sendNetwork(`{"requestId":"old","frameId":"root","loaderId":"previous","type":"Fetch","request":{"url":"https://before.test/api"}}`) {
		t.Fatal("active fetch was rejected")
	}
	if sendNetwork(`{"requestId":"foreign","frameId":"unknown","loaderId":"next","type":"Document","request":{"url":"https://foreign.test/"}}`) {
		t.Fatal("unowned document was admitted")
	}
	if !sendNetwork(`{"requestId":"document","frameId":"root","loaderId":"next","type":"Document","request":{"url":"https://after.test/"}}`) {
		t.Fatal("the top-level document request was rejected before commit")
	}
	i.trackFrame(cdpEvent{Method: "Page.frameNavigated", Params: json.RawMessage(`{"frame":{"id":"root","loaderId":"next","url":"https://after.test/"}}`)})
	if !i.trackNetwork(page, cdpEvent{Method: "Network.responseReceived", Params: json.RawMessage(`{"requestId":"document","response":{"url":"https://after.test/"}}`)}) {
		t.Fatal("the top-level document response was rejected after commit")
	}
	if _, ok := page.requests["old"]; ok {
		t.Fatal("an old document's fetch grant survived navigation")
	}
}

func TestInspectorCancelsWhenOutputIsFull(t *testing.T) {
	i := inspectorTestState()
	i.lifetime, i.stop = context.WithCancel(i.lifetime)
	i.events = make(chan []byte, 1)
	i.events <- []byte("queued")
	i.Close()
	if i.emit("", "Network.loadingFinished", nil) {
		t.Fatal("closed inspector accepted another event")
	}
}
