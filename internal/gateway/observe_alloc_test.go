package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// An attempt told to an observer that wants the captured bodies copies
// the reply's first 256 KiB once for its record, a held reply or one
// that passed. It went through a capturedBody again too, three more
// copies an attempt.
func TestObservedAttemptCopiesReplyOnce(t *testing.T) {
	f := &fakeObserver{watch: true, bodies: usage.CapturedBodies}
	defer usage.Observe(f)()
	reply := strings.Repeat("r", 300<<10)
	for _, passing := range []bool{true, false} {
		held := &holdWriter{passing: passing}
		capture := &captureResponseWriter{}
		if passing {
			capture.body.add([]byte(reply))
		} else {
			held.held.WriteString(reply)
		}
		o := &observed{watches: []usage.Watch{fakeWatch{f}}}
		call := Call{Model: "m1", RequestBody: "hello"}
		o.attempt(call, Try{Model: "m1", Status: 200}, "p", "", held, capture)
		f.mu.Lock()
		got := f.attempts[len(f.attempts)-1].BodyOut
		f.attempts = nil
		f.mu.Unlock()
		if !strings.HasPrefix(got, reply[:callBodyLimit]) || !strings.HasSuffix(got, usage.BodyCut) {
			t.Fatalf("passing %v: body out %d bytes, want the first %d and the cut mark", passing, len(got), callBodyLimit)
		}
		n := testenv.AllocsPerRun(20, func() {
			o.attempt(call, Try{Model: "m1", Status: 200}, "p", "", held, capture)
		})
		var bytes uint64
		res := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				o.attempt(call, Try{Model: "m1", Status: 200}, "p", "", held, capture)
			}
		})
		bytes = uint64(res.AllocedBytesPerOp())
		f.mu.Lock()
		f.attempts = nil
		f.mu.Unlock()
		t.Logf("passing %v: %d bytes, %.0f allocations an attempt", passing, bytes, n)
		// the record's own copy and BodyOut's cut mark: about two
		// callBodyLimits; the old path made about five
		if bytes > 3*callBodyLimit {
			t.Errorf("passing %v: an attempt allocated %d bytes, over %d", passing, bytes, 3*callBodyLimit)
		}
	}
}
