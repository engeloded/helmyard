package browser

import (
	"container/list"
	"context"
	"encoding/json"
)

const (
	maxBrowserEvents = 128
	maxBrowserBytes  = 32 << 20
)

// The CDP reader never waits for the manager. Lifecycle and protection events
// retain their ordering. History events just ask the manager to read live
// state, so repeated requests can share a single pending entry.
type browserEvents struct {
	ready   chan struct{}
	queue   list.List
	pending map[browserEventKey]*list.Element
	bytes   int64
}

type browserEventKey struct {
	session string
	method  string
}

func newBrowserEvents() *browserEvents {
	return &browserEvents{ready: make(chan struct{}, 1), pending: make(map[browserEventKey]*list.Element)}
}

func (q *browserEvents) offer(event cdpEvent) bool {
	if !browserEvent(event) {
		return true
	}
	key := browserEventKey{event.Session, event.Method}
	switch event.Method {
	case "Page.screencastFrame":
		var frame struct {
			ID *int `json:"sessionId"`
		}
		if json.Unmarshal(event.Params, &frame) != nil || frame.ID == nil {
			return true
		}
		event.frameACK = frame.ID
		if previous := q.pending[key]; previous != nil {
			// Chromium counts acknowledgments even for images we supersede.
			// Keep the ACK in wire order and release the old image immediately.
			q.releaseImage(previous)
		}
	case "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		if previous := q.pending[key]; previous != nil {
			q.remove(previous)
		}
	}
	// Leave room for lifecycle traffic even when the page sends large images.
	// ACKs stay queued when their image cannot fit within the memory budget.
	for element := q.queue.Front(); element != nil && q.bytes+event.size() > maxBrowserBytes; element = element.Next() {
		if element.Value.(cdpEvent).frameACK != nil {
			q.releaseImage(element)
		}
	}
	if event.frameACK != nil && q.bytes+event.size() > maxBrowserBytes {
		event.Params = nil
	}
	if q.queue.Len() >= maxBrowserEvents || q.bytes+event.size() > maxBrowserBytes {
		return false
	}
	element := q.queue.PushBack(event)
	q.bytes += event.size()
	switch event.Method {
	case "Page.screencastFrame", "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		q.pending[key] = element
	}
	select {
	case q.ready <- struct{}{}:
	default:
	}
	return true
}

func (q *browserEvents) releaseImage(element *list.Element) {
	event := element.Value.(cdpEvent)
	q.bytes -= int64(len(event.Params))
	event.Params = nil
	element.Value = event
}

func (q *browserEvents) remove(element *list.Element) cdpEvent {
	event := q.queue.Remove(element).(cdpEvent)
	q.bytes -= event.size()
	key := browserEventKey{event.Session, event.Method}
	if q.pending[key] == element {
		delete(q.pending, key)
	}
	return event
}

func (p *cdpPipe) nextBrowserEvent(ctx context.Context) (cdpEvent, bool) {
	for {
		if ctx.Err() != nil {
			return cdpEvent{}, false
		}
		p.mu.Lock()
		select {
		case <-p.done:
			p.mu.Unlock()
			return cdpEvent{}, false
		default:
		}
		if element := p.browser.queue.Front(); element != nil {
			event := p.browser.remove(element)
			p.mu.Unlock()
			return event, true
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return cdpEvent{}, false
		case <-p.done:
			return cdpEvent{}, false
		case <-p.browser.ready:
		}
	}
}

func browserEvent(event cdpEvent) bool {
	switch event.Method {
	case "Page.frameNavigated":
		var navigation struct {
			Frame struct {
				ParentID string `json:"parentId"`
			} `json:"frame"`
		}
		return json.Unmarshal(event.Params, &navigation) == nil && navigation.Frame.ParentID == ""
	case "Target.attachedToTarget", "Target.detachedFromTarget",
		"Page.screencastFrame", "Page.navigatedWithinDocument", "Page.loadEventFired",
		"Browser.downloadWillBegin", "Page.fileChooserOpened", "Page.javascriptDialogOpening":
		return true
	}
	return false
}
