package browser

import (
	"encoding/json"
	"slices"
	"strings"
)

var inspectorPageMethods = inspectorMethods(`
	Accessibility.enable Accessibility.disable Accessibility.getPartialAXTree
	CSS.enable CSS.disable CSS.getComputedStyleForNode CSS.getMatchedStylesForNode
	CSS.getInlineStylesForNode CSS.getStyleSheetText CSS.getPlatformFontsForNode CSS.getLayersForNode
	CSS.setStyleTexts CSS.setEffectivePropertyValueForNode
	DOM.enable DOM.disable DOM.getDocument DOM.requestChildNodes DOM.describeNode
	DOM.getOuterHTML DOM.getBoxModel DOM.getNodeForLocation DOM.pushNodesByBackendIdsToFrontend
	DOM.querySelector DOM.querySelectorAll DOM.getAttributes DOM.getFrameOwner
	DOM.performSearch DOM.getSearchResults DOM.discardSearchResults
	DOMStorage.enable DOMStorage.disable IndexedDB.enable IndexedDB.disable
	Overlay.enable Overlay.disable Overlay.hideHighlight Overlay.highlightNode Overlay.setInspectMode
	Page.enable Page.getResourceTree Page.getFrameTree Page.getNavigationHistory
	Performance.enable Performance.disable Performance.getMetrics Security.enable Security.disable
`)

var inspectorCommonMethods = inspectorMethods(`
	Debugger.enable Debugger.disable Debugger.setAsyncCallStackDepth Debugger.setPauseOnExceptions
	Debugger.setBreakpointsActive Debugger.setBreakpointByUrl Debugger.setBreakpoint
	Debugger.removeBreakpoint Debugger.getPossibleBreakpoints
	Debugger.pause Debugger.resume Debugger.stepInto Debugger.stepOut Debugger.stepOver
	Inspector.enable Inspector.disable Log.enable Log.disable Log.clear
	Network.disable Runtime.enable Runtime.disable Runtime.releaseObjectGroup
	Runtime.discardConsoleEntries Runtime.runIfWaitingForDebugger
`)

func inspectorMethods(methods string) map[string]bool {
	result := make(map[string]bool)
	for _, method := range strings.Fields(methods) {
		result[method] = true
	}
	return result
}

func (i *Inspector) target(alias string) *inspectorTarget {
	if alias == "" {
		return i.page
	}
	for _, child := range i.children {
		if child.alias == alias && !child.retired && i.ownsFrame(child.parentFrame) {
			return child
		}
	}
	return nil
}

func (i *Inspector) plan(request inspectorRequest) (inspectorCommand, bool) {
	target := i.target(request.Session)
	if target == nil {
		return inspectorCommand{}, false
	}
	params := make(map[string]json.RawMessage)
	if len(request.Params) > 0 && json.Unmarshal(request.Params, &params) != nil {
		return inspectorCommand{}, false
	}
	isPage := target == i.page
	origin := i.frames[i.rootFrame].origin()
	command := inspectorCommand{target: target, params: params}
	switch request.Method {
	case "Target.setAutoAttach":
		return i.planAutoAttach(command, params)
	case "Target.getTargetInfo":
		return command, len(params) == 0
	case "Page.enable":
		command.params = map[string]any{}
		return command, isPage
	case "Network.enable":
		// Use Chromium's bounded defaults instead of accepting buffer sizes.
		command.params = map[string]any{}
		return command, true
	case "Runtime.disable":
		clear(target.contexts)
		clear(target.scripts)
		clear(target.objects)
		clear(target.calls)
	case "Debugger.disable":
		clear(target.scripts)
		clear(target.calls)
	case "Network.disable":
		clear(target.requests)
	}
	if inspectorCommonMethods[request.Method] {
		return command, true
	}
	if origin == "" {
		return command, isPage && request.Method == "Page.getFrameTree"
	}
	if inspectorPageMethods[request.Method] {
		return command, isPage
	}
	return i.planScoped(request.Method, command, params, origin)
}

func (i *Inspector) planAutoAttach(command inspectorCommand, p map[string]json.RawMessage) (inspectorCommand, bool) {
	if !inspectorKeys(p, "autoAttach", "flatten", "waitForDebuggerOnStart", "filter") ||
		!inspectorBool(p["autoAttach"]) || !inspectorBool(p["waitForDebuggerOnStart"]) ||
		string(p["flatten"]) != "true" {
		return command, false
	}
	enabled := string(p["autoAttach"]) == "true"
	if command.target == i.page {
		i.autoAttach = enabled
	}
	command.params = map[string]any{
		"autoAttach": enabled, "flatten": true, "waitForDebuggerOnStart": false,
		"filter": []map[string]any{{"type": "worker", "exclude": false}, {"exclude": true}},
	}
	return command, true
}

func (i *Inspector) planScoped(method string, command inspectorCommand, p map[string]json.RawMessage, origin string) (inspectorCommand, bool) {
	target := command.target
	page := target == i.page
	var frame, resource, requestID, objectID, scriptID string
	_ = json.Unmarshal(p["frameId"], &frame)
	_ = json.Unmarshal(p["url"], &resource)
	_ = json.Unmarshal(p["requestId"], &requestID)
	_ = json.Unmarshal(p["objectId"], &objectID)
	_ = json.Unmarshal(p["scriptId"], &scriptID)
	switch method {
	case "Page.reload":
		return command, page && i.reload != nil && inspectorKeys(p, "ignoreCache") &&
			inspectorOptionalBool(p["ignoreCache"])
	case "Page.getResourceContent":
		return command, page && i.ownsFrame(frame) && inspectorOrigin(resource) == origin
	case "Network.getResponseBody", "Network.getRequestPostData":
		_, ok := target.requests[requestID]
		return command, ok
	case "Network.getCookies":
		command.params = inspectorCookies(p, origin)
		return command, command.params.(map[string][]string) != nil
	case "Storage.getStorageKey", "Storage.getStorageKeyForFrame":
		return command, page && i.ownsFrame(frame) || !page && method == "Storage.getStorageKey" && len(p) == 0
	case "DOMStorage.getDOMStorageItems":
		return command, page && inspectorStorage(p, target, origin)
	case "Runtime.evaluate", "Debugger.evaluateOnCallFrame":
		params, ok := i.evaluation(target, p, method == "Debugger.evaluateOnCallFrame")
		command.params = params
		return command, ok
	case "Runtime.getProperties", "Runtime.releaseObject", "DOM.requestNode":
		_, ok := target.objects[objectID]
		return command, ok && (page || method != "DOM.requestNode")
	case "DOM.resolveNode":
		// The frontend may ask for a particular execution context. A numeric
		// context ID is reusable across processes, so resolve in the node's world.
		return command, page && inspectorKeys(p, "nodeId", "backendNodeId", "objectGroup")
	case "Debugger.getScriptSource":
		_, ok := target.scripts[scriptID]
		return command, ok
	}
	params := inspectorEmulation(method, p)
	command.params = params
	return command, page && params != nil
}

func inspectorCookies(p map[string]json.RawMessage, origin string) map[string][]string {
	urls := []string{origin + "/"}
	if len(p) != 0 {
		if !inspectorKeys(p, "urls") || json.Unmarshal(p["urls"], &urls) != nil || len(urls) == 0 || len(urls) > 32 {
			return nil
		}
		for _, candidate := range urls {
			if inspectorOrigin(candidate) != origin {
				return nil
			}
		}
	}
	return map[string][]string{"urls": urls}
}

func inspectorStorage(p map[string]json.RawMessage, target *inspectorTarget, origin string) bool {
	var storage struct {
		Key    string `json:"storageKey"`
		Origin string `json:"securityOrigin"`
		Local  bool   `json:"isLocalStorage"`
	}
	if json.Unmarshal(p["storageId"], &storage) != nil || !storage.Local ||
		(storage.Origin != "" && storage.Origin != origin) || storage.Key == "" {
		return false
	}
	for _, key := range target.storage {
		if key == storage.Key {
			return true
		}
	}
	return false
}

func inspectorKeys(p map[string]json.RawMessage, allowed ...string) bool {
	for key := range p {
		if !slices.Contains(allowed, key) {
			return false
		}
	}
	return true
}

func inspectorBool(value json.RawMessage) bool {
	return string(value) == "true" || string(value) == "false"
}

func inspectorOptionalBool(value json.RawMessage) bool {
	return value == nil || inspectorBool(value)
}
