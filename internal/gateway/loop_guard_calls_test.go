package gateway

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// callEvents is a Chat Completions stream's events that write n calls, a
// few bytes to each, 500 calls an event.
func callEvents(n int) []string {
	var evs []string
	for i := 0; i < n; i += 500 {
		var b strings.Builder
		b.WriteString(`data: {"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[`)
		for j := i; j < min(i+500, n); j++ {
			if j > i {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"index":%d,"function":{"arguments":"{"}}`, j)
		}
		b.WriteString(`]}}]}`)
		evs = append(evs, b.String())
	}
	return evs
}

// A reply's calls are told apart by an index the vendor picks. One that
// gives every few bytes an index of their own is not followed call by call
// for as long as it goes on: 20,000 of them, 800 KB, held 350 MB.
func TestLoopGuardFollowsFewCalls(t *testing.T) {
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	evs := callEvents(20_000)
	before := heap()
	g := &loopGuard{}
	for _, ev := range evs {
		if trip, ok := g.feed([]byte(ev + "\n\n")); ok {
			t.Fatalf("a loop where there is none: %+v", trip)
		}
	}
	after := heap()
	runtime.KeepAlive(g)
	runtime.KeepAlive(evs)
	if held := int64(after) - int64(before); held > 16<<20 {
		t.Errorf("20,000 calls of a byte each hold %d MB, want under 16", held>>20)
	}

	// and a call that loops after all of them is still found
	line := `{\"path\": \"internal/gateway/loop_guard.go\", \"again\": true},\n`
	for i := range 4000 {
		ev := fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":20001,"function":{"arguments":"%s"}}]}}]}`+"\n\n", line)
		if trip, ok := g.feed([]byte(ev)); ok {
			if !trip.tool {
				t.Errorf("found after %d lines, but not as a call's: %+v", i, trip)
			}
			return
		}
	}
	t.Error("a call that writes one line 4,000 times is not found")
}
