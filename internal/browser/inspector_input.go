package browser

import (
	"encoding/json"
	"maps"
	"slices"
)

func (i *Inspector) evaluation(target *inspectorTarget, p map[string]json.RawMessage, callFrame bool) (map[string]any, bool) {
	flags := []string{
		"includeCommandLineAPI", "silent", "returnByValue", "generatePreview", "userGesture", "awaitPromise",
		"throwOnSideEffect", "disableBreaks", "replMode", "allowUnsafeEvalBlockedByCSP",
	}
	fields := []string{"expression", "objectGroup", "timeout", "contextId", "uniqueContextId"}
	if callFrame {
		fields = []string{"expression", "objectGroup", "timeout", "callFrameId"}
	}
	for key, value := range p {
		if !slices.Contains(fields, key) && (!slices.Contains(flags, key) || !inspectorBool(value)) {
			return nil, false
		}
	}
	var expression, group string
	if !inspectorText(p["expression"], &expression, 16384) ||
		(p["objectGroup"] != nil && !inspectorText(p["objectGroup"], &group, 128)) {
		return nil, false
	}
	var timeout float64 = 2000
	if p["timeout"] != nil && (!inspectorNumber(p["timeout"], 2000) ||
		json.Unmarshal(p["timeout"], &timeout) != nil || timeout == 0) {
		return nil, false
	}
	wire := map[string]any{"expression": expression, "includeCommandLineAPI": false}
	for _, key := range []string{"objectGroup", "silent", "returnByValue", "generatePreview", "throwOnSideEffect"} {
		if p[key] != nil {
			wire[key] = p[key]
		}
	}
	if callFrame {
		var id string
		if json.Unmarshal(p["callFrameId"], &id) != nil {
			return nil, false
		}
		_, known := target.calls[id]
		wire["callFrameId"] = id
		wire["throwOnSideEffect"] = true
		return wire, known
	}
	contextID := i.evaluationContext(target, p)
	if contextID == "" {
		return nil, false
	}
	wire["uniqueContextId"] = contextID
	wire["timeout"] = timeout
	wire["userGesture"] = false
	wire["allowUnsafeEvalBlockedByCSP"] = false
	wire["disableBreaks"] = false
	for _, key := range []string{"awaitPromise", "replMode"} {
		if p[key] != nil {
			wire[key] = p[key]
		}
	}
	return wire, true
}

func (i *Inspector) evaluationContext(target *inspectorTarget, p map[string]json.RawMessage) string {
	var id int
	var unique string
	switch {
	case p["contextId"] != nil:
		if p["uniqueContextId"] != nil || json.Unmarshal(p["contextId"], &id) != nil || id <= 0 {
			return ""
		}
		return target.contexts[id].Unique
	case p["uniqueContextId"] != nil:
		if json.Unmarshal(p["uniqueContextId"], &unique) != nil || unique == "" {
			return ""
		}
	}
	for _, ctx := range target.contexts {
		if unique != "" && ctx.Unique == unique ||
			unique == "" && (target != i.page || ctx.Aux.Frame == i.rootFrame) {
			return ctx.Unique
		}
	}
	return ""
}

func inspectorText(raw json.RawMessage, value *string, max int) bool {
	return len(raw) != 0 && raw[0] == '"' && json.Unmarshal(raw, value) == nil && len(*value) <= max
}

func inspectorNumber(raw json.RawMessage, max float64) bool {
	var value *float64
	return json.Unmarshal(raw, &value) == nil && value != nil && *value >= 0 && *value <= max
}

func inspectorInteger(raw json.RawMessage, max int) bool {
	var value *int
	return json.Unmarshal(raw, &value) == nil && value != nil && *value >= 0 && *value <= max
}

func inspectorEmulation(method string, p map[string]json.RawMessage) map[string]json.RawMessage {
	switch method {
	case "Emulation.clearDeviceMetricsOverride", "Emulation.resetPageScaleFactor":
		if len(p) == 0 {
			return p
		}
	case "Emulation.setTouchEmulationEnabled":
		if inspectorKeys(p, "enabled", "maxTouchPoints") && inspectorBool(p["enabled"]) &&
			(p["maxTouchPoints"] == nil || inspectorInteger(p["maxTouchPoints"], 10)) {
			return p
		}
	case "Emulation.setEmitTouchEventsForMouse":
		configuration := string(p["configuration"])
		if inspectorKeys(p, "enabled", "configuration") && inspectorBool(p["enabled"]) &&
			(configuration == "" || configuration == `"mobile"` || configuration == `"desktop"`) {
			return p
		}
	case "Emulation.setDeviceMetricsOverride":
		return inspectorMetrics(p)
	}
	return nil
}

func inspectorMetrics(p map[string]json.RawMessage) map[string]json.RawMessage {
	if !inspectorKeys(p, "width", "height", "deviceScaleFactor", "mobile", "scale", "screenOrientation", "screenWidth",
		"screenHeight", "positionX", "positionY", "dontSetVisibleSize", "viewport", "devicePosture") ||
		!inspectorInteger(p["width"], 3000) || !inspectorInteger(p["height"], 3000) ||
		!inspectorNumber(p["deviceScaleFactor"], 5) || !inspectorBool(p["mobile"]) {
		return nil
	}
	for _, key := range []string{"screenWidth", "screenHeight", "positionX", "positionY"} {
		if p[key] != nil && !inspectorInteger(p[key], 3000) {
			return nil
		}
	}
	if p["scale"] != nil && !inspectorNumber(p["scale"], 5) {
		return nil
	}
	if !inspectorMetricsObjects(p) {
		return nil
	}
	metrics := maps.Clone(p)
	if string(p["width"]) == "0" && p["screenWidth"] != nil {
		metrics["width"] = p["screenWidth"]
	}
	if string(p["height"]) == "0" && p["screenHeight"] != nil {
		metrics["height"] = p["screenHeight"]
	}
	metrics["dontSetVisibleSize"] = json.RawMessage("false")
	return metrics
}

func inspectorMetricsObjects(p map[string]json.RawMessage) bool {
	if p["screenOrientation"] != nil {
		var orientation map[string]json.RawMessage
		if json.Unmarshal(p["screenOrientation"], &orientation) != nil || !inspectorKeys(orientation, "type", "angle") {
			return false
		}
		switch string(orientation["type"]) {
		case `"portraitPrimary"`, `"landscapePrimary"`:
		default:
			return false
		}
		if angle := string(orientation["angle"]); angle != "0" && angle != "90" {
			return false
		}
	}
	if p["devicePosture"] != nil {
		var posture map[string]json.RawMessage
		if json.Unmarshal(p["devicePosture"], &posture) != nil ||
			!inspectorKeys(posture, "type") || string(posture["type"]) != `"continuous"` {
			return false
		}
	}
	if p["viewport"] != nil {
		var viewport map[string]json.RawMessage
		if json.Unmarshal(p["viewport"], &viewport) != nil || !inspectorKeys(viewport, "x", "y", "width", "height", "scale") ||
			!inspectorNumber(viewport["scale"], 5) {
			return false
		}
		for _, key := range []string{"x", "y", "width", "height"} {
			if !inspectorNumber(viewport[key], 3000) {
				return false
			}
		}
	}
	return true
}
