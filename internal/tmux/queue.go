package tmux

import (
	"io"
	"sync"
)

// frameQueue holds the frames that a viewer has not taken. When it is full the reader of the
// control client waits, so tmux falls behind and in the end pauses the pane: a viewer that is
// stuck costs no more memory than the queue, and holds up neither the program nor others.
type frameQueue struct {
	limit int

	mu     sync.Mutex
	moved  *sync.Cond
	frames []Frame
	bytes  int
	ended  bool  // no more comes
	err    error // set when the viewer is gone
}

func newFrameQueue(limit int) *frameQueue {
	q := &frameQueue{limit: limit}
	q.moved = sync.NewCond(&q.mu)
	return q
}

// output adds bytes of the program, to the frame before them if that has room.
func (q *frameQueue) output(data []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.roomLocked(len(data)) {
		return
	}
	if n := len(q.frames); n > 0 && !q.frames[n-1].Snapshot && len(q.frames[n-1].Data) < outputFrame {
		q.frames[n-1].Data = append(q.frames[n-1].Data, data...)
	} else {
		q.frames = append(q.frames, Frame{Data: data})
	}
	q.bytes += len(data)
	q.moved.Broadcast()
}

// put adds a frame of its own.
func (q *frameQueue) put(f Frame) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.roomLocked(len(f.Data)) {
		return
	}
	q.frames = append(q.frames, f)
	q.bytes += len(f.Data)
	q.moved.Broadcast()
}

// roomLocked waits until n bytes fit, or the queue is empty. It is false when no one takes
// them any more.
func (q *frameQueue) roomLocked(n int) bool {
	for q.err == nil && len(q.frames) > 0 && q.bytes+n > q.limit {
		q.moved.Wait()
	}
	return q.err == nil
}

// drop throws away what waits.
func (q *frameQueue) drop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.frames, q.bytes = nil, 0
	q.moved.Broadcast()
}

// take waits for the next frame. It is io.EOF after the last one of a client that ended.
func (q *frameQueue) take() (Frame, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.err == nil && len(q.frames) == 0 && !q.ended {
		q.moved.Wait()
	}
	switch {
	case q.err != nil:
		return Frame{}, q.err
	case len(q.frames) == 0:
		return Frame{}, io.EOF
	}
	f := q.frames[0]
	q.frames[0] = Frame{}
	q.frames = q.frames[1:]
	q.bytes -= len(f.Data)
	q.moved.Broadcast()
	return f, nil
}

// waiting is the number of bytes that wait.
func (q *frameQueue) waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes
}

func (q *frameQueue) end() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ended = true
	q.moved.Broadcast()
}

// close lets the writer and the reader go with err.
func (q *frameQueue) close(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.err, q.frames, q.bytes = err, nil, 0
	q.moved.Broadcast()
}
