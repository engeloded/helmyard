package browser

import (
	"context"
	"encoding/json"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxInspectorGrants = 8192

type inspectorFrame struct {
	ID     string `json:"id"`
	Parent string `json:"parentId"`
	Loader string `json:"loaderId"`
	URL    string `json:"url"`
	Origin string `json:"securityOrigin"`
}

type inspectorFrameTree struct {
	Frame    inspectorFrame       `json:"frame"`
	Children []inspectorFrameTree `json:"childFrames"`
}

type inspectorContext struct {
	ID     int    `json:"id"`
	Unique string `json:"uniqueId"`
	Origin string `json:"origin"`
	Aux    struct {
		Frame   string `json:"frameId"`
		Default bool   `json:"isDefault"`
	} `json:"auxData"`
}

type inspectorTarget struct {
	session, alias, parentFrame string
	generation                  uint64
	retired                     bool
	contexts                    map[int]inspectorContext
	requests                    map[string]inspectorNetworkRequest
	storage                     map[string]string
	scripts                     map[string]int
	calls                       map[string]struct{}
	objects                     map[string]struct{}
}

func newInspectorTarget(session string) *inspectorTarget {
	return &inspectorTarget{
		session: session, contexts: make(map[int]inspectorContext), requests: make(map[string]inspectorNetworkRequest),
		storage: make(map[string]string), scripts: make(map[string]int), calls: make(map[string]struct{}),
		objects: make(map[string]struct{}),
	}
}

func inspectorOrigin(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || strings.Contains(raw, "\\") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	address, err := parseAddress(raw)
	if err != nil {
		return ""
	}
	// Proxy resolution equates mapped IPv6 and IPv4 destinations. Chromium's
	// origin checks distinguish their spellings, as well as a trailing DNS dot.
	if ip, err := netip.ParseAddr(parsed.Hostname()); err == nil {
		address.host = ip.String()
	} else if strings.HasSuffix(parsed.Hostname(), ".") {
		address.host += "."
	}
	return address.origin()
}

func (f inspectorFrame) origin() string {
	origin := inspectorOrigin(f.URL)
	if f.Origin != "" && inspectorOrigin(f.Origin) != origin {
		return ""
	}
	return origin
}

func (i *Inspector) seedFrames(tree inspectorFrameTree) {
	i.frames[tree.Frame.ID] = tree.Frame
	for _, child := range tree.Children {
		i.seedFrames(child)
	}
}

func (i *Inspector) ownsFrame(id string) bool {
	origin := i.frames[i.rootFrame].origin()
	if origin == "" {
		return false
	}
	for steps := 0; id != "" && steps < len(i.frames); steps++ {
		frame := i.frames[id]
		if frame.origin() != origin {
			return false
		}
		if id == i.rootFrame {
			return true
		}
		id = frame.Parent
	}
	return false
}

func (i *Inspector) readEvents(input <-chan cdpEvent, unsubscribe func()) {
	defer i.detach(i.page.session)
	defer unsubscribe()
	defer i.Close()
	defer close(i.events)
	for {
		select {
		case <-i.lifetime.Done():
			return
		case event, ok := <-input:
			if !ok || !i.handleEvent(event) {
				return
			}
		}
	}
}

func (i *Inspector) handleEvent(event cdpEvent) bool {
	if event.Session == "" && event.Method == "Target.detachedFromTarget" {
		return inspectorString(event.Params, "sessionId") != i.page.session
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if event.Session == i.page.session {
		return i.pageEvent(event)
	}
	if target := i.children[event.Session]; target != nil && i.ownsFrame(target.parentFrame) && i.track(target, event) {
		return i.emit(target.alias, event.Method, event.Params)
	}
	return true
}

func (i *Inspector) pageEvent(event cdpEvent) bool {
	switch event.Method {
	case "Target.attachedToTarget":
		return i.attachChild(event.Params)
	case "Target.detachedFromTarget":
		return i.removeChild(inspectorString(event.Params, "sessionId"))
	case "Page.frameDetached", "Page.frameNavigated":
		if !i.track(i.page, event) {
			return true
		}
		for session, child := range i.children {
			if !i.ownsFrame(child.parentFrame) || child.retired {
				if !i.removeChild(session) {
					return false
				}
			}
		}
		return i.emit("", event.Method, event.Params)
	default:
		if i.track(i.page, event) {
			return i.emit("", event.Method, event.Params)
		}
		return true
	}
}

func (i *Inspector) attachChild(params json.RawMessage) bool {
	var attachment struct {
		Session string `json:"sessionId"`
		Waiting bool   `json:"waitingForDebugger"`
		Target  struct {
			Type   string `json:"type"`
			URL    string `json:"url"`
			Parent string `json:"parentFrameId"`
		} `json:"targetInfo"`
	}
	if json.Unmarshal(params, &attachment) != nil || attachment.Session == "" ||
		attachment.Session == i.page.session || i.children[attachment.Session] != nil {
		return true
	}
	info := attachment.Target
	if !i.autoAttach || info.Type != "worker" || attachment.Waiting || len(i.children) >= 32 ||
		!i.ownsFrame(info.Parent) || inspectorOrigin(info.URL) != i.frames[i.rootFrame].origin() {
		return i.queueDetach(attachment.Session)
	}
	i.nextChild++
	child := newInspectorTarget(attachment.Session)
	child.alias = "worker-" + strconv.FormatUint(i.nextChild, 10)
	child.parentFrame = info.Parent
	i.children[child.session] = child
	if !i.queueMaintenance(inspectorMaintenance{session: child.session, resume: true}) {
		return false
	}

	var translated map[string]json.RawMessage
	if json.Unmarshal(params, &translated) != nil {
		return false
	}
	translated["sessionId"], _ = json.Marshal(child.alias)
	return i.emit("", "Target.attachedToTarget", translated)
}

type inspectorMaintenance struct {
	session string
	resume  bool
}

func (i *Inspector) queueDetach(session string) bool {
	return i.queueMaintenance(inspectorMaintenance{session: session})
}

func (i *Inspector) queueMaintenance(job inspectorMaintenance) bool {
	select {
	case i.maintenance <- job:
		return true
	default:
		return false
	}
}

func (i *Inspector) maintainChildren() {
	for {
		select {
		case <-i.lifetime.Done():
			return
		case job := <-i.maintenance:
			if job.resume {
				ctx, cancel := context.WithTimeout(i.lifetime, time.Second)
				_ = i.pipe.call(ctx, job.session, "Runtime.runIfWaitingForDebugger", nil, nil)
				cancel()
			} else {
				i.detach(job.session)
			}
		}
	}
}

func (i *Inspector) removeChild(session string) bool {
	child := i.children[session]
	if child == nil {
		return true
	}
	delete(i.children, session)
	return i.emit("", "Target.detachedFromTarget", map[string]string{"sessionId": child.alias})
}

func (i *Inspector) emit(session, method string, params any) bool {
	packet, err := json.Marshal(struct {
		Session string `json:"sessionId,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{session, method, params})
	if err != nil || len(packet) > maxInspectorRequest {
		return false
	}
	select {
	case i.events <- packet:
		return true
	default:
		return false
	}
}

func (i *Inspector) track(target *inspectorTarget, event cdpEvent) bool {
	switch event.Method {
	case "Page.frameNavigated", "Page.frameAttached", "Page.frameDetached":
		return target == i.page && i.trackFrame(event)
	case "Runtime.executionContextCreated", "Runtime.executionContextDestroyed", "Runtime.executionContextsCleared":
		return i.trackContext(target, event)
	case "Debugger.scriptParsed", "Debugger.scriptFailedToParse", "Debugger.paused", "Debugger.resumed":
		return i.trackDebugger(target, event)
	}
	if strings.HasPrefix(event.Method, "Network.") {
		return i.trackNetwork(target, event)
	}
	domain, _, _ := strings.Cut(event.Method, ".")
	if !i.ownsFrame(i.rootFrame) {
		return domain == "Page" || domain == "Inspector"
	}
	switch event.Method {
	case "Runtime.consoleAPICalled", "Runtime.exceptionThrown":
		if !i.knownEventContext(target, event) {
			return false
		}
		target.recordObjects(event.Params)
	}
	switch domain {
	case "Accessibility", "CSS", "DOM", "DOMStorage", "Emulation", "Inspector", "Log", "Overlay", "Page", "Runtime", "Security":
		return true
	}
	return false
}

func (i *Inspector) trackFrame(event cdpEvent) bool {
	switch event.Method {
	case "Page.frameDetached":
		i.retireFrame(inspectorString(event.Params, "frameId"), "")
	case "Page.frameAttached":
		id := inspectorString(event.Params, "frameId")
		parent := inspectorString(event.Params, "parentFrameId")
		if id != "" && i.frames[parent].ID != "" && i.frames[id].ID == "" {
			i.frames[id] = inspectorFrame{ID: id, Parent: parent}
		}
	case "Page.frameNavigated":
		var nav struct {
			Frame inspectorFrame `json:"frame"`
		}
		if json.Unmarshal(event.Params, &nav) != nil || nav.Frame.ID == "" {
			return false
		}
		f := nav.Frame
		if f.Parent == "" && i.rootFrame != f.ID {
			i.retireFrame(i.rootFrame, "")
			i.rootFrame = f.ID
		}
		if old := i.frames[f.ID]; old.Loader != f.Loader || old.origin() != f.origin() {
			i.retireFrame(f.ID, f.Loader)
		}
		if f.ID == i.rootFrame || i.frames[f.Parent].ID != "" {
			i.frames[f.ID] = f
		}
	}
	return true
}

func (i *Inspector) retireFrame(id, loader string) {
	if id == "" {
		return
	}
	affected := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for frameID, frame := range i.frames {
			if affected[frame.Parent] && !affected[frameID] {
				affected[frameID] = true
				changed = true
			}
		}
	}
	for frame := range affected {
		delete(i.frames, frame)
		delete(i.page.storage, frame)
	}
	for contextID, entry := range i.page.contexts {
		if affected[entry.Aux.Frame] {
			i.page.removeContext(contextID)
		}
	}
	for request, current := range i.page.requests {
		if affected[current.frame] && (loader == "" || current.frame != id || current.loader != loader) {
			delete(i.page.requests, request)
		}
	}
	for _, child := range i.children {
		if affected[child.parentFrame] {
			child.retired = true
			if !i.queueDetach(child.session) {
				i.Close()
			}
		}
	}
	clear(i.page.calls)
	clear(i.page.objects)
	i.page.generation++
}

func (i *Inspector) trackContext(target *inspectorTarget, event cdpEvent) bool {
	var p struct {
		Context inspectorContext `json:"context"`
		ID      int              `json:"executionContextId"`
		Unique  string           `json:"executionContextUniqueId"`
	}
	if json.Unmarshal(event.Params, &p) != nil {
		return false
	}
	switch event.Method {
	case "Runtime.executionContextsCleared":
		clear(target.contexts)
		clear(target.scripts)
		clear(target.calls)
		clear(target.objects)
		target.generation++
		return true
	case "Runtime.executionContextDestroyed":
		existing, known := target.contexts[p.ID]
		if known && (p.Unique == "" || existing.Unique == p.Unique) {
			target.removeContext(p.ID)
			return true
		}
		return false
	}
	entry := p.Context
	if entry.ID <= 0 || entry.Unique == "" || len(target.contexts) >= maxInspectorGrants ||
		inspectorOrigin(entry.Origin) != i.frames[i.rootFrame].origin() || !i.ownsFrame(i.rootFrame) {
		return false
	}
	if target == i.page && (!entry.Aux.Default || !i.ownsFrame(entry.Aux.Frame)) {
		return false
	}
	target.contexts[entry.ID] = entry
	return true
}

func (t *inspectorTarget) removeContext(id int) {
	delete(t.contexts, id)
	for script, ctx := range t.scripts {
		if ctx == id {
			delete(t.scripts, script)
		}
	}
	clear(t.calls)
	clear(t.objects)
	t.generation++
}
