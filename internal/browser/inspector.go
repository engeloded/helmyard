package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"
)

const maxInspectorRequest = 1 << 20

var errInspectorRequest = errors.New("Invalid DevTools request")

// Inspector is a private, page-scoped attachment for one authorized DevTools viewer.
type Inspector struct {
	pipe        *cdpPipe
	reload      func(context.Context) error
	stop        context.CancelFunc
	events      chan []byte
	maintenance chan inspectorMaintenance
	lifetime    context.Context

	mu         sync.Mutex
	page       *inspectorTarget
	rootFrame  string
	frames     map[string]inspectorFrame
	children   map[string]*inspectorTarget // Chromium session ID to attachment.
	nextChild  uint64
	autoAttach bool
	inFlight   map[inspectorRequestID]struct{}
}

type inspectorRequest struct {
	ID      uint64          `json:"id"`
	Method  string          `json:"method"`
	Session string          `json:"sessionId,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type inspectorRequestID struct {
	id      uint64
	session string
}

type inspectorResponse struct {
	ID      uint64          `json:"id"`
	Session string          `json:"sessionId,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *inspectorError `json:"error,omitempty"`
}

type inspectorError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type inspectorCommand struct {
	target *inspectorTarget
	params any
}

func newInspector(ctx context.Context, pipe *cdpPipe, target string, reload func(context.Context) error) (*Inspector, error) {
	var attachment struct {
		Session string `json:"sessionId"`
	}
	// Network events and the debugger's initial script replay arrive in bursts.
	// Keep a bounded backlog without queuing the viewer's JPEG frames.
	input, unsubscribe := pipe.subscribe(4096, 16<<20, func(event cdpEvent) bool {
		return event.Method != "Page.screencastFrame"
	})
	if err := pipe.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &attachment); err != nil {
		unsubscribe()
		return nil, err
	}
	if attachment.Session == "" {
		unsubscribe()
		return nil, errInspectorRequest
	}
	lifetime, stop := context.WithCancel(context.Background())
	i := &Inspector{
		pipe: pipe, reload: reload, stop: stop, lifetime: lifetime, events: make(chan []byte, 64), maintenance: make(chan inspectorMaintenance, 32),
		page: newInspectorTarget(attachment.Session), children: make(map[string]*inspectorTarget),
		frames: make(map[string]inspectorFrame), inFlight: make(map[inspectorRequestID]struct{}),
	}
	if err := i.initialize(ctx); err != nil {
		unsubscribe()
		i.Close()
		i.detach(attachment.Session)
		return nil, err
	}
	go i.maintainChildren()
	go i.readEvents(input, unsubscribe)
	return i, nil
}

func (i *Inspector) initialize(ctx context.Context) error {
	if err := i.pipe.call(ctx, i.page.session, "Page.enable", nil, nil); err != nil {
		return err
	}
	var tree struct {
		FrameTree inspectorFrameTree `json:"frameTree"`
	}
	if err := i.pipe.call(ctx, i.page.session, "Page.getFrameTree", nil, &tree); err != nil {
		return err
	}
	if tree.FrameTree.Frame.ID == "" {
		return errInspectorRequest
	}
	i.rootFrame = tree.FrameTree.Frame.ID
	i.seedFrames(tree.FrameTree)
	return nil
}

// Close cancels commands and releases the private Chromium attachment.
func (i *Inspector) Close() { i.stop() }

// Events returns the inspector's translated CDP notifications.
func (i *Inspector) Events() <-chan []byte { return i.events }

// Send handles one frontend command and returns its CDP response.
func (i *Inspector) Send(ctx context.Context, msg []byte) ([]byte, error) {
	request, err := parseInspectorRequest(msg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	unsubscribe := context.AfterFunc(i.lifetime, cancel)
	defer unsubscribe()
	if i.lifetime.Err() != nil {
		return nil, errCDPClosed
	}
	key := inspectorRequestID{request.ID, request.Session}
	command, generation, admitted, err := i.admit(key, request)
	if err != nil {
		return nil, err
	}
	if !admitted {
		return inspectorFailure(request, "Outside the inspector policy")
	}
	defer i.finish(key)
	return i.execute(ctx, request, command, generation)
}

func parseInspectorRequest(msg []byte) (inspectorRequest, error) {
	var request inspectorRequest
	var wire struct {
		ID      *uint64         `json:"id"`
		Method  string          `json:"method"`
		Session json.RawMessage `json:"sessionId"`
		Params  json.RawMessage `json:"params"`
	}
	if len(msg) > maxInspectorRequest {
		return request, errInspectorRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(msg))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&wire) != nil || decoder.Decode(new(any)) != io.EOF ||
		wire.ID == nil || *wire.ID > (1<<53)-1 || wire.Method == "" {
		return request, errInspectorRequest
	}
	if len(wire.Params) > 0 && wire.Params[0] != '{' {
		return request, errInspectorRequest
	}
	var session string
	if len(wire.Session) > 0 && (json.Unmarshal(wire.Session, &session) != nil || session == "") {
		return request, errInspectorRequest
	}
	return inspectorRequest{ID: *wire.ID, Method: wire.Method, Session: session, Params: wire.Params}, nil
}

func (i *Inspector) admit(key inspectorRequestID, request inspectorRequest) (inspectorCommand, uint64, bool, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, duplicate := i.inFlight[key]; duplicate || len(i.inFlight) >= 64 {
		return inspectorCommand{}, 0, false, errInspectorRequest
	}
	command, ok := i.plan(request)
	if !ok {
		return inspectorCommand{}, 0, false, nil
	}
	i.inFlight[key] = struct{}{}
	return command, command.target.generation, true, nil
}

func (i *Inspector) finish(key inspectorRequestID) {
	i.mu.Lock()
	defer i.mu.Unlock()
	delete(i.inFlight, key)
}

func (i *Inspector) execute(ctx context.Context, request inspectorRequest, command inspectorCommand, generation uint64) ([]byte, error) {
	result := json.RawMessage("{}")
	target := command.target
	switch request.Method {
	case "Page.reload":
		if err := i.reload(ctx); err != nil {
			return inspectorFailure(request, "The page could not be reloaded")
		}
	case "Target.setAutoAttach":
		if target == i.page {
			if err := i.pipe.call(ctx, target.session, request.Method, command.params, nil); err != nil {
				return inspectorFailure(request, "DevTools could not observe child targets")
			}
		}
	default:
		if err := i.pipe.call(ctx, target.session, request.Method, command.params, &result); err != nil {
			return inspectorFailure(request, "Chromium could not complete the DevTools command")
		}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if ctx.Err() != nil || i.lifetime.Err() != nil {
		return nil, errCDPClosed
	}
	if request.Method != "Page.reload" && (target.generation != generation || i.target(request.Session) != target ||
		!i.recordResult(request, target, result)) {
		return inspectorFailure(request, "The inspected document or its grants changed")
	}
	return json.Marshal(inspectorResponse{ID: request.ID, Session: request.Session, Result: result})
}

func inspectorFailure(request inspectorRequest, message string) ([]byte, error) {
	return json.Marshal(inspectorResponse{ID: request.ID, Session: request.Session,
		Error: &inspectorError{Code: -32000, Message: message}})
}

func (i *Inspector) detach(session string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = i.pipe.call(ctx, "", "Target.detachFromTarget", map[string]string{"sessionId": session}, nil)
}
