package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

// sinkRW is a client that keeps nothing it is sent, past a copy of all of
// it when keep is set.
type sinkRW struct {
	h    http.Header
	keep bool
	got  bytes.Buffer
}

func (s *sinkRW) Header() http.Header {
	if s.h == nil {
		s.h = http.Header{}
	}
	return s.h
}
func (s *sinkRW) WriteHeader(int) {}
func (s *sinkRW) Write(p []byte) (int, error) {
	if s.keep {
		s.got.Write(p)
	}
	return len(p), nil
}

// TestSSEEventWritesAsMarshalled: an event written into the writer's own
// buffer is what sseBytes made of it, each kind of value, HTML in a
// string, a name or none, one Marshal fails on, a long one after short
// ones and a short one after the long.
func TestSSEEventWritesAsMarshalled(t *testing.T) {
	long := strings.Repeat("word <b>&</b>   ", 5000)
	events := []struct {
		name string
		v    any
	}{
		{"response.created", map[string]any{"type": "response.created", "response": map[string]any{"id": "resp_1", "output": []any{}}}},
		{"", map[string]any{"a": "<script>&</script>", "n": 1.5}},
		{"x", "raw [DONE]"},
		{"y", []byte(`{"k":1}`)},
		{"z", json.RawMessage(`{"r":2}`)},
		{"bad", map[string]any{"c": make(chan int)}},
		{"response.output_text.done", map[string]any{"text": long, "sequence_number": 9}},
		{"after", map[string]any{"text": "short"}},
		{"", nil},
	}
	rw := &sinkRW{keep: true}
	s := newSSEWriter(rw)
	var want bytes.Buffer
	for _, e := range events {
		s.event(e.name, e.v)
		want.Write(sseBytes(e.name, e.v))
	}
	if !bytes.Equal(rw.got.Bytes(), want.Bytes()) {
		t.Fatalf("written:\n%.600s\nwant:\n%.600s", rw.got.String(), want.String())
	}
}

// TestSSEEventCopiesNoLongEvent: the done events of a long reply carry its
// whole text, and each was marshalled to a new slice and copied into a
// new buffer again. Now the writer's buffer takes the next one, so
// writing a ~100 KB event 40 times allocates no 40 copies of it.
func TestSSEEventCopiesNoLongEvent(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	ev := map[string]any{"type": "response.output_text.done", "text": strings.Repeat("word and more ", 7000)}
	s := newSSEWriter(&sinkRW{})
	s.event("response.output_text.done", ev)
	least := uint64(1 << 62)
	var m0, m1 runtime.MemStats
	for range 5 {
		runtime.ReadMemStats(&m0)
		for range 40 {
			s.event("response.output_text.done", ev)
		}
		runtime.ReadMemStats(&m1)
		least = min(least, m1.TotalAlloc-m0.TotalAlloc)
	}
	size := uint64(len(sseBytes("response.output_text.done", ev)))
	if least > 4*size {
		t.Fatalf("%d bytes allocated writing a %d-byte event 40 times, want under 4 of it", least, size)
	}
}
