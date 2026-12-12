package gateway

import (
	"encoding/json"
	"fmt"
	"runtime"
	"testing"
	"unsafe"
)

func arenaBody(t *testing.T, msgs []any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"model": "m", "max_tokens": 1, "messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Messages read for a request's facts share one array of parts; one with
// more blocks than the room left gets its own, and every message keeps
// what it read: none is written over by a later one's parts.
func TestFactPartsPastTheArenasRoom(t *testing.T) {
	var msgs []any
	for i := range 12 {
		var blocks []any
		for j := range 1 + i%5 { // up to five blocks: past the room for 1.25 a message
			blocks = append(blocks, map[string]any{"type": "text", "text": fmt.Sprintf("m%d b%d", i, j)})
		}
		msgs = append(msgs, map[string]any{"role": "user", "content": blocks})
		if i%3 == 0 {
			msgs = append(msgs, map[string]any{"role": "user", "content": fmt.Sprintf("m%d s", i)})
		}
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "ok"})
	}
	r, err := readAdvised(arenaBody(t, msgs), false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range r.Messages {
		if m.Role == "assistant" {
			continue
		}
		for _, p := range m.Parts {
			got = append(got, p.Text)
		}
		if len(m.Parts) != cap(m.Parts) {
			t.Fatalf("a message's parts can grow into the next one's: len %d cap %d", len(m.Parts), cap(m.Parts))
		}
	}
	var want []string
	for i := range 12 {
		for j := range 1 + i%5 {
			want = append(want, fmt.Sprintf("m%d b%d", i, j))
		}
		if i%3 == 0 {
			want = append(want, fmt.Sprintf("m%d s", i))
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("parts read:\n%v\nwant\n%v", got, want)
	}
}

// The facts read of a conversation that is mostly the assistant's (taken
// as it is, with no parts read) makes no room for the assistant's parts:
// an arena of a ~390-byte Part for every message was ~86 KB of a Claude
// Code request, a third of it never used.
func TestFactPartsNoRoomForTheAssistant(t *testing.T) {
	msgs := []any{map[string]any{"role": "user", "content": "hi"}}
	for range 400 {
		msgs = append(msgs, map[string]any{"role": "assistant", "content": "ok"})
	}
	body := arenaBody(t, msgs)
	read := func() uint64 {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		for range 10 {
			if _, err := readAdvised(body, false, true, false); err != nil {
				t.Fatal(err)
			}
		}
		runtime.ReadMemStats(&b)
		return (b.TotalAlloc - a.TotalAlloc) / 10
	}
	read()
	got := read()
	arena := uint64(unsafe.Sizeof(Part{})) * uint64(len(msgs))
	if most := uint64(unsafe.Sizeof(Message{}))*uint64(len(msgs)) + arena/2; got > most {
		t.Fatalf("a read of 1 user and 400 assistant messages allocated %d bytes, want at most %d (an arena for every message is %d)", got, most, arena)
	}
}
