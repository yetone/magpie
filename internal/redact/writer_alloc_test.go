package redact

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

// A stream whose values are put back allocates what it writes, not a
// copy of every event as well, and an event no text of which is held
// isn't walked for which text it goes on with. Each event was copied out
// of the writer's buffer, and its context read by a walk of its JSON
// (a third walk beside its type and the values put back), for every
// event of every stream while anything was masked.
func TestWriterStreamAllocates(t *testing.T) {
	p := placeholder("SECRET", "hunter2-correct-horse-battery")
	delta := func(s string) string {
		b, _ := json.Marshal(map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "text_delta", "text": s}})
		return "event: content_block_delta\ndata: " + string(b) + "\n\n"
	}
	var in, want strings.Builder
	for i := 0; in.Len() < 1<<20; i++ {
		s := "some words of the answer, one after another "
		switch {
		case i%50 == 0:
			s += p + " "
			in.WriteString(delta(s))
			want.WriteString(delta(strings.ReplaceAll(s, p, "hunter2-correct-horse-battery")))
			continue
		case i%50 == 25:
			// a placeholder cut between two events comes back whole
			in.WriteString(delta(s + p[:7]))
			in.WriteString(delta(p[7:] + " and on"))
			want.WriteString(delta(s))
			want.WriteString(delta("hunter2-correct-horse-battery and on"))
			continue
		}
		in.WriteString(delta(s))
		want.WriteString(delta(s))
	}
	stream := []byte(in.String())
	run := func() string {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/event-stream")
		w := NewWriter(rec)
		w.WriteHeader(200)
		for b := stream; len(b) > 0; {
			n := min(len(b), 4096)
			w.Write(b[:n])
			b = b[n:]
		}
		w.Finish()
		return rec.Body.String()
	}
	if got := run(); got != want.String() {
		i := 0
		for i < len(got) && i < want.Len() && got[i] == want.String()[i] {
			i++
		}
		t.Fatalf("stream differs at %d:\n got %.200q\nwant %.200q", i, got[max(i-80, 0):], want.String()[max(i-80, 0):])
	}
	if raceOn {
		// -race allocates ~16× the plain run's bytes (#10100); the stream
		// is checked above, the count only without it
		return
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	run()
	runtime.ReadMemStats(&after)
	got := after.TotalAlloc - before.TotalAlloc
	t.Logf("a %d-byte stream: %d bytes, %d allocations", len(stream), got, after.Mallocs-before.Mallocs)
	if got > uint64(len(stream))*10 {
		t.Errorf("a %d-byte stream allocated %d bytes (%.2f×)", len(stream), got, float64(got)/float64(len(stream)))
	}
}
