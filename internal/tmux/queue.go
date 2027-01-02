package tmux

import (
	"io"
	"sync"
)

// frameQueue holds the frames that a viewer has not taken. It never makes the reader of the
// control client wait: tmux stops reading a pane whose only clients cannot take more, which
// would hold up the program. So a viewer that falls behind loses the output that waits, and
// gets a snapshot once it takes again. A viewer that is stuck costs no more than one snapshot
// and the limit, and holds up neither the program nor others.
type frameQueue struct {
	limit int
	// ask asks tmux for a snapshot.
	ask func()

	mu     sync.Mutex
	moved  *sync.Cond
	frames []Frame
	bytes  int   // of output, a snapshot not counted
	behind bool  // output was thrown away, and only a snapshot makes up for it
	asked  bool  // that snapshot is on its way
	held   bool  // the window is not to be seen: nothing is taken in until release
	ended  bool  // no more comes
	err    error // set when the viewer is gone
}

func newFrameQueue(limit int, ask func()) *frameQueue {
	q := &frameQueue{limit: limit, ask: ask}
	q.moved = sync.NewCond(&q.mu)
	return q
}

// output adds bytes of the program, to the frame before them if that has room.
func (q *frameQueue) output(data []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case q.err != nil || q.held || q.behind:
		return
	case q.bytes > 0 && q.bytes+len(data) > q.limit:
		q.fallBehindLocked()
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

// snapshot takes the place of all that waits.
func (q *frameQueue) snapshot(f Frame) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil || q.held {
		return
	}
	q.frames, q.bytes, q.behind, q.asked = []Frame{f}, 0, false, false
	q.moved.Broadcast()
}

// outdated throws away the output that waits, for a snapshot that has been asked for.
func (q *frameQueue) outdated() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.fallBehindLocked()
	q.asked = true
}

// hold takes in nothing until release, and throws away the output that waits: the snapshot
// asked for after release has it.
func (q *frameQueue) hold() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.fallBehindLocked()
	q.held, q.asked = true, true
}

func (q *frameQueue) release() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.held = false
}

func (q *frameQueue) fallBehindLocked() {
	kept := q.frames[:0]
	for _, f := range q.frames {
		if f.Snapshot {
			kept = append(kept, f)
		}
	}
	clear(q.frames[len(kept):])
	q.frames, q.bytes, q.behind = kept, 0, true
	q.moved.Broadcast()
}

// take waits for the next frame. It is io.EOF after the last one of a client that ended.
func (q *frameQueue) take() (Frame, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.err == nil && len(q.frames) == 0 && !q.ended {
		if q.behind && !q.asked {
			q.asked = true
			q.mu.Unlock()
			q.ask()
			q.mu.Lock()
			continue
		}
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
	if !f.Snapshot {
		q.bytes -= len(f.Data)
	}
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
