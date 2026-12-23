package skydive

import (
	"bufio"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// notes writes an engine's notes a line each, in the order they were put.
// The engine tells them with its lock held, so put never waits for a
// reader that is slow to take them.
type notes struct {
	mu    sync.Mutex
	queue []Note
	busy  bool // the writer has notes still to write
	idle  *sync.Cond
	enc   *json.Encoder
}

func newNotes(w io.Writer) *notes {
	n := &notes{enc: json.NewEncoder(w)}
	n.idle = sync.NewCond(&n.mu)
	return n
}

func (n *notes) put(v Note) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.queue = append(n.queue, v)
	if !n.busy {
		n.busy = true
		go n.write()
	}
}

func (n *notes) write() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for len(n.queue) > 0 {
		q := n.queue
		n.queue = nil
		n.mu.Unlock()
		for _, v := range q {
			_ = n.enc.Encode(v)
		}
		n.mu.Lock()
	}
	n.busy = false
	n.idle.Broadcast()
}

// flush waits until what was put is written, or for the time given.
func (n *notes) flush(wait time.Duration) {
	done := make(chan struct{})
	go func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		for n.busy {
			n.idle.Wait()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

// Orders carries out the orders of r, a line each, until it ends. One that
// can't be read is said, never dropped. over, unless it is nil, is called as
// soon as r ends, whatever order is still being carried out.
func (e *Engine) Orders(r io.Reader, over func()) {
	orders := make(chan func(), 256)
	go func() {
		defer close(orders)
		s := bufio.NewScanner(r)
		s.Buffer(nil, 16<<20)
		for s.Scan() {
			var o Order
			if err := json.Unmarshal(s.Bytes(), &o); err != nil {
				orders <- func() { e.Tell(Note{Note: "error", Reason: "invalid_order", Error: err.Error()}) }
				continue
			}
			orders <- func() { e.Do(o) }
		}
		if over != nil {
			over()
		}
	}()
	for do := range orders {
		do()
	}
}
