//go:build !(darwin && cgo)

package deafthread

// LoseSignal does nothing: only a Mac's dispatch queues refuse signals.
func LoseSignal() error { return nil }
