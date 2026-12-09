package sessions

import (
	"testing"
	"time"
)

// A Reset that comes while a listing runs waits for it: what Reset
// forgets outside mu (the folders read, the kept reads) was emptied under
// a listing that had begun, and the Sessions page then showed none of this
// computer's sessions right after gateway mode was turned off (#7064).
func TestResetWaitsForAReading(t *testing.T) {
	storeMu.RLock() // a listing running
	done := make(chan struct{})
	go func() {
		Reset()
		close(done)
	}()
	// only the old Reset returns here: room on the slow side is the
	// time it may take the goroutine to start, which only lets a
	// broken Reset pass, never fails a right one
	select {
	case <-done:
		storeMu.RUnlock()
		t.Fatal("Reset forgot what a running listing reads, while it ran")
	case <-time.After(200 * time.Millisecond):
	}
	storeMu.RUnlock()
	<-done
}
