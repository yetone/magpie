package gateway

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// unmarshaledWholeHistory is clientWholeHistory as it was: each item
// decoded into a map.
func unmarshaledWholeHistory(fresh []json.RawMessage) bool {
	if len(fresh) < 2 {
		return false
	}
	for _, raw := range fresh[:len(fresh)-1] {
		var it map[string]json.RawMessage
		if json.Unmarshal(raw, &it) != nil {
			continue
		}
		if _, has := it["id"]; !has {
			continue
		}
		var typ string
		json.Unmarshal(it["type"], &typ)
		if typ == "reasoning" || idOptional[typ] {
			return true
		}
	}
	return false
}

// codexWholeInput is a store-off Codex request's input: its whole
// history, as the client replays it.
func codexWholeInput(t testing.TB, words int) []json.RawMessage {
	var q struct {
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(largeConversation(provider.Responses, "gpt-5.5", words), &q); err != nil {
		t.Fatal(err)
	}
	_, fresh := prevInput(q.Input)
	return fresh
}

// Whether an input is a history the client brought back whole is read off
// each item's keys as the map decode read them — an id escaped, given
// twice or in another case, a type of any kind or given twice, an item
// that isn't an object — and a long history is read without a copy of it.
func TestClientWholeHistoryReadsInPlace(t *testing.T) {
	items := []string{
		`{"type":"message","role":"user","content":"hi"}`,
		`{"type":"message","id":"msg_1","role":"assistant","content":[]}`,
		`{"type":"reasoning","id":"rs_1","summary":[]}`,
		`{"id":"fc_1","type":"function_call","name":"f","arguments":"{}"}`,
		`{"type":"function_call_output","call_id":"c","output":"x"}`,
		`{"ID":"x","type":"message"}`, `{"Id":"x","type":"reasoning"}`,
		`{"id":"x","type":"reasoning"}`, `{"id":null,"type":"message"}`,
		`{"id":1,"type":"reasoning","type":"message"}`, `{"id":1,"type":"zzz","type":"reasoning"}`,
		`{"id":"a","type":null}`, `{"id":"a","type":7}`, `{"id":"a","type":["reasoning"]}`, `{"id":"a"}`,
		`{"id":"a","type":"reasoning","type":null}`, `{"id":"a","type":"reasoning","type":1}`,
		`{"id":"a","id":"b","type":"function_call"}`, `{"type":"Reasoning","id":"a"}`, `{"type":"reasoning ","id":"a"}`,
		` { "id" : "a" , "type" : "reasoning" } `, `{"type":"reasoning","id":"a"}`, `{"type":"é","id":"a"}`,
		`{"x":{"id":"a","type":"reasoning"}}`, `{"x":["id","reasoning"],"type":"reasoning"}`,
		`null`, `"reasoning"`, `7`, `[{"id":"a","type":"reasoning"}]`, `{}`, `true`,
		`{"id\"":"a","type":"reasoning"}`, `{"type":"message","id":"\ud800"}`, `{"type":"local_shell_call","id":"x"}`,
	}
	r := rand.New(rand.NewPCG(3, 9))
	for i := range 60000 {
		n := r.IntN(5)
		fresh := make([]json.RawMessage, n)
		for j := range fresh {
			fresh[j] = json.RawMessage(items[r.IntN(len(items))])
		}
		if got, want := clientWholeHistory(fresh), unmarshaledWholeHistory(fresh); got != want {
			t.Fatalf("%d: %s: %v, the map decode %v", i, fresh, got, want)
		}
	}
	for _, it := range items {
		_, id := itemIDType([]byte(it))
		var m map[string]json.RawMessage
		_, has := m["id"]
		if json.Unmarshal([]byte(it), &m) == nil {
			_, has = m["id"]
		}
		if id != has {
			t.Fatalf("%s: id %v, the map decode %v", it, id, has)
		}
	}

	fresh := codexWholeInput(t, 300_000)
	if clientWholeHistory(fresh) || unmarshaledWholeHistory(fresh) {
		t.Fatal("a history of items without ids reads as one brought back whole")
	}
	if raceOn {
		return
	}
	size := 0
	for _, it := range fresh {
		size += len(it)
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	for range 5 {
		clientWholeHistory(fresh)
	}
	runtime.ReadMemStats(&m1)
	if got := (m1.TotalAlloc - m0.TotalAlloc) / 5; got > uint64(size)/64 {
		t.Fatalf("a %d-byte history allocated %d bytes to read", size, got)
	}
}

func BenchmarkClientWholeHistory(b *testing.B) {
	for _, words := range []int{30_000, 300_000} {
		fresh := codexWholeInput(b, words)
		size := 0
		for _, it := range fresh {
			size += len(it)
		}
		b.Run(fmt.Sprintf("%dKB", size/1024), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for range b.N {
				clientWholeHistory(fresh)
			}
		})
	}
}
