package browser

import (
	"encoding/json"
	"strings"
)

func inspectorString(params json.RawMessage, field string) string {
	var fields map[string]json.RawMessage
	var value string
	if json.Unmarshal(params, &fields) == nil {
		_ = json.Unmarshal(fields[field], &value)
	}
	return value
}

func (i *Inspector) knownEventContext(target *inspectorTarget, event cdpEvent) bool {
	var p struct {
		ID        int `json:"executionContextId"`
		Exception struct {
			ID int `json:"executionContextId"`
		} `json:"exceptionDetails"`
	}
	if json.Unmarshal(event.Params, &p) != nil {
		return false
	}
	if p.ID == 0 {
		p.ID = p.Exception.ID
	}
	_, known := target.contexts[p.ID]
	return known
}

func (i *Inspector) trackDebugger(target *inspectorTarget, event cdpEvent) bool {
	switch event.Method {
	case "Debugger.scriptParsed", "Debugger.scriptFailedToParse":
		var p struct {
			ID      string `json:"scriptId"`
			Context int    `json:"executionContextId"`
		}
		if json.Unmarshal(event.Params, &p) != nil || p.ID == "" || len(target.scripts) >= maxInspectorGrants {
			return false
		}
		if _, known := target.contexts[p.Context]; !known {
			return false
		}
		target.scripts[p.ID] = p.Context
	case "Debugger.paused":
		clear(target.calls)
		var p struct {
			Frames []struct {
				ID       string `json:"callFrameId"`
				Location struct {
					Script string `json:"scriptId"`
				} `json:"location"`
			} `json:"callFrames"`
		}
		if json.Unmarshal(event.Params, &p) != nil {
			return false
		}
		for _, frame := range p.Frames {
			if _, known := target.scripts[frame.Location.Script]; known && frame.ID != "" {
				target.calls[frame.ID] = struct{}{}
			}
		}
		if len(p.Frames) != 0 && len(p.Frames) == len(target.calls) {
			target.recordObjects(event.Params)
		}
	case "Debugger.resumed":
		clear(target.calls)
	}
	return true
}

type inspectorNetworkRequest struct{ frame, loader string }

func (i *Inspector) trackNetwork(target *inspectorTarget, event cdpEvent) bool {
	var p struct {
		ID       string               `json:"requestId"`
		Frame    string               `json:"frameId"`
		Loader   string               `json:"loaderId"`
		Type     string               `json:"type"`
		Request  struct{ URL string } `json:"request"`
		Response struct{ URL string } `json:"response"`
	}
	if json.Unmarshal(event.Params, &p) != nil || p.ID == "" {
		return false
	}
	switch event.Method {
	case "Network.requestWillBeSent":
		delete(target.requests, p.ID)
		if len(target.requests) >= maxInspectorGrants || inspectorOrigin(p.Request.URL) == "" {
			return false
		}
		frame := p.Frame
		if target != i.page {
			frame = target.parentFrame
		}
		mainDocument := target == i.page && frame == i.rootFrame && p.Type == "Document" && p.Loader != ""
		if !mainDocument && (!i.ownsFrame(frame) || (target == i.page && i.frames[frame].Loader != p.Loader)) {
			return false
		}
		target.requests[p.ID] = inspectorNetworkRequest{frame: frame, loader: p.Loader}
	case "Network.responseReceived":
		if inspectorOrigin(p.Response.URL) == "" {
			delete(target.requests, p.ID)
		}
	case "Network.loadingFailed":
		_, known := target.requests[p.ID]
		delete(target.requests, p.ID)
		return known
	}
	_, known := target.requests[p.ID]
	return known
}

func (i *Inspector) recordResult(request inspectorRequest, target *inspectorTarget, result json.RawMessage) bool {
	switch request.Method {
	case "Storage.getStorageKey", "Storage.getStorageKeyForFrame":
		key := inspectorString(result, "storageKey")
		origin := i.frames[i.rootFrame].origin()
		if origin == "" || (key != origin && key != origin+"/") {
			return false
		}
		target.storage[inspectorString(request.Params, "frameId")] = key
	case "Runtime.evaluate", "Runtime.getProperties", "Debugger.evaluateOnCallFrame", "DOM.resolveNode":
		target.recordObjects(result)
	}
	return true
}

// Traverse protocol-defined object containers. Arbitrary JavaScript values and
// previews can look like protocol objects and must never mint an object grant.
func (t *inspectorTarget) recordObjects(data json.RawMessage) {
	var packet any
	if json.Unmarshal(data, &packet) == nil {
		t.collectObjects(packet, 0)
	}
}

func (t *inspectorTarget) collectObjects(packet any, depth int) {
	if depth >= 12 || len(t.objects) >= maxInspectorGrants {
		return
	}
	switch node := packet.(type) {
	case []any:
		for _, item := range node {
			t.collectObjects(item, depth+1)
		}
	case map[string]any:
		if id, ok := node["objectId"].(string); ok && id != "" {
			t.objects[id] = struct{}{}
			return
		}
		for _, key := range inspectorObjectContainers {
			if value, ok := node[key]; ok {
				// Only property descriptors have a name and a RemoteObject
				// under value. A RemoteObject's value is user-provided data.
				if key == "value" && (node["name"] == nil || node["type"] != nil) {
					continue
				}
				t.collectObjects(value, depth+1)
			}
		}
	}
}

var inspectorObjectContainers = strings.Fields(`
	result exceptionDetails exception object args internalProperties privateProperties
	value get set symbol callFrames this returnValue scopeChain
`)
