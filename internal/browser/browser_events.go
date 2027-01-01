package browser

import (
	"container/list"
	"context"
	"encoding/json"
)

const (
	maxBrowserEvents = 128
	maxBrowserBytes  = 32 << 20
	maxBrowserFrames = 2 * maxPanes
)

// The CDP reader never waits for the manager. Lifecycle and protection events
// retain their ordering. History events just ask the manager to read live
// state, so repeated requests can share a single pending entry.
type browserEvents struct {
	ready, framesReady chan struct{}
	queue, frames      list.List
	pending            map[browserEventKey]*list.Element
	bytes              int64
	frameSequence      uint64
}

type browserEventKey struct {
	session string
	method  string
}

func newBrowserEvents() *browserEvents {
	return &browserEvents{
		ready: make(chan struct{}, 1), framesReady: make(chan struct{}, 1),
		pending: make(map[browserEventKey]*list.Element),
	}
}

func (q *browserEvents) offer(event cdpEvent) bool {
	if !browserEvent(event) {
		return true
	}
	key := browserEventKey{event.Session, event.Method}
	if event.Method == "Page.screencastFrame" {
		q.offerFrame(key, event)
		return true
	}
	replaceable := false
	switch event.Method {
	case "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		replaceable = true
		if previous := q.pending[key]; previous != nil {
			q.remove(&q.queue, previous)
		}
	}
	q.trimFrames(event.size(), nil)
	if q.queue.Len() >= maxBrowserEvents || q.bytes+event.size() > maxBrowserBytes {
		return false
	}
	element := q.queue.PushBack(event)
	q.bytes += event.size()
	if replaceable {
		q.pending[key] = element
	}
	signalBrowserInbox(q.ready)
	return true
}

func (q *browserEvents) offerFrame(key browserEventKey, event cdpEvent) {
	// A pending session keeps its place even when a newer image arrives.
	// Otherwise two busy panes can continually pass one another in the queue.
	element := q.pending[key]
	if element != nil && event.capture.precedes(element.Value.(cdpEvent).capture) {
		return
	}
	q.frameSequence++
	event.frameSequence = q.frameSequence
	if element != nil {
		q.bytes -= element.Value.(cdpEvent).size()
		element.Value = event
	} else {
		if q.frames.Len() == maxBrowserFrames {
			q.remove(&q.frames, q.frames.Front())
		}
		element = q.frames.PushBack(event)
		q.pending[key] = element
	}
	q.bytes += event.size()
	q.trimFrames(0, element)
	if q.bytes > maxBrowserBytes {
		q.remove(&q.frames, element)
		return
	}
	signalBrowserInbox(q.framesReady)
}

func (q *browserEvents) trimFrames(required int64, keep *list.Element) {
	for frame := q.frames.Front(); frame != nil && q.bytes+required > maxBrowserBytes; {
		next := frame.Next()
		if frame != keep {
			q.remove(&q.frames, frame)
		}
		frame = next
	}
}

func signalBrowserInbox(ready chan<- struct{}) {
	select {
	case ready <- struct{}{}:
	default:
	}
}

func (q *browserEvents) remove(inbox *list.List, element *list.Element) cdpEvent {
	event := inbox.Remove(element).(cdpEvent)
	q.bytes -= event.size()
	key := browserEventKey{event.Session, event.Method}
	if q.pending[key] == element {
		delete(q.pending, key)
	}
	return event
}

func (p *cdpPipe) discardBrowserFrame(session string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := browserEventKey{session, "Page.screencastFrame"}
	if element := p.browser.pending[key]; element != nil {
		p.browser.remove(&p.browser.frames, element)
	}
	return p.browser.frameSequence
}

func (p *cdpPipe) nextBrowserEvent(ctx context.Context) (cdpEvent, bool) {
	return p.nextBrowserMessage(ctx, &p.browser.queue, p.browser.ready)
}

func (p *cdpPipe) nextBrowserFrame(ctx context.Context) (cdpEvent, bool) {
	return p.nextBrowserMessage(ctx, &p.browser.frames, p.browser.framesReady)
}

func (p *cdpPipe) nextBrowserMessage(ctx context.Context, inbox *list.List, ready <-chan struct{}) (cdpEvent, bool) {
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
		if element := inbox.Front(); element != nil {
			event := p.browser.remove(inbox, element)
			p.mu.Unlock()
			return event, true
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return cdpEvent{}, false
		case <-p.done:
			return cdpEvent{}, false
		case <-ready:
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
