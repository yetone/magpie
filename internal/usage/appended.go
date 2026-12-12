package usage

import "sync"

// appendWake is the channel a reader waiting for the next row (the Usage
// API's stream) waits on: nil until a reader asks for one, closed and
// cleared once a row is written. A writer never makes one: a channel is
// made by the goroutine of the reader that asks (Appended), so a row
// written from a test's synctest bubble never leaves a bubble's channel
// for the next writer outside it to close, which is fatal.
var appendWake struct {
	sync.Mutex
	c chan struct{}
}

// Appended is a channel closed once the next row is in the log, from
// this process's Append or AppendWith (spentNew, the last of their steps,
// runs once the line is written) or IngestReported.
func Appended() <-chan struct{} {
	appendWake.Lock()
	defer appendWake.Unlock()
	if appendWake.c == nil {
		appendWake.c = make(chan struct{})
	}
	return appendWake.c
}

func appended() {
	appendWake.Lock()
	if appendWake.c != nil {
		close(appendWake.c)
		appendWake.c = nil
	}
	appendWake.Unlock()
}
