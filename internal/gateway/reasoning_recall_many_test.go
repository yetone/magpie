package gateway

import (
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
)

// The calls of a remembered reply count toward what is kept, and a reply
// of very many isn't remembered: its calls were kept for recallTTL, as
// many as a provider sent, and each was looked for among all of them when
// the conversation came back.
func TestRecallCountsTheCalls(t *testing.T) {
	const n = 20_000
	var chat, whole, msgs strings.Builder
	chat.WriteString(`data: {"choices":[{"index":0,"delta":{"reasoning_content":"Read them."}}]}` + "\n\n")
	whole.WriteString(`{"choices":[{"index":0,"message":{"reasoning_content":"Read them.","tool_calls":[`)
	msgs.WriteString(`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"Read them."}}` + "\n\n")
	for i := range n {
		fmt.Fprintf(&chat, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"c%d","function":{"name":"read"}}]}}]}`+"\n\n", i, i)
		if i > 0 {
			whole.WriteByte(',')
		}
		fmt.Fprintf(&whole, `{"id":"c%d","function":{"name":"read"}}`, i)
		fmt.Fprintf(&msgs, `data: {"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"c%d","name":"read","input":{}}}`+"\n\n", i+1, i)
	}
	whole.WriteString(`]}}]}`)
	long := `data: {"choices":[{"index":0,"delta":{"reasoning_content":"Read.","tool_calls":[{"index":0,"id":"c0","function":{"name":"` +
		strings.Repeat("n", recallOne) + `"}}]}}]}` + "\n\n"
	for _, c := range []struct {
		name, reply string
		msgs        bool
	}{
		{"a Chat stream", chat.String(), false},
		{"a whole Chat reply", whole.String(), false},
		{"a Messages stream", msgs.String(), true},
		{"a call of a long name", long, false},
	} {
		rr := &reasoningRecall{}
		tap := &recallTap{ReadCloser: io.NopCloser(strings.NewReader(c.reply)), rr: rr, scope: "a", msgs: c.msgs}
		if _, err := io.Copy(io.Discard, tap); err != nil {
			t.Fatal(err)
		}
		tap.Close()
		if rr.has("a") {
			t.Errorf("%s: %d calls kept", c.name, len(rr.byCall))
		}
	}

	// many replies of as many calls as one is remembered with
	rr, most := &reasoningRecall{}, recallOne/(recallCallCost+16)
	const replies = recallBytes/recallOne + 8
	for i := range replies {
		calls := make([]recallCall, most)
		for j := range calls {
			calls[j] = recallCall{fmt.Sprintf("c%d_%d", i, j), "read"}
		}
		rr.remember("a", "Read them.", calls)
	}
	if e, ok := rr.recall("a", fmt.Sprintf("c%d_%d", replies-1, most-1), "read"); !ok || len(e.calls) != most {
		t.Error("the newest isn't kept")
	}
	if held := len(rr.byCall) * recallCallCost; held > recallBytes || rr.size > recallBytes {
		t.Errorf("%d calls and %d bytes kept", len(rr.byCall), rr.size)
	}
}

// A remembered reply's calls are found the same whether they are looked
// through or indexed.
func TestRecallIndexAsAPlainLook(t *testing.T) {
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 7))
		n := 1 + r.IntN(3*scanCalls)
		plain := recallEntry{}
		for i := range n {
			id := fmt.Sprint("c", r.IntN(n))
			if r.IntN(3) == 0 {
				id = idAnew(id, r.IntN(3))
			}
			plain.calls = append(plain.calls, recallCall{id, string(rune('a' + r.IntN(3)))})
			plain.ins = append(plain.ins, fmt.Sprint(i))
		}
		indexed := plain
		indexed.index()
		if (indexed.named != nil) != (n > scanCalls) {
			t.Fatalf("%d calls indexed: %v", n, indexed.named != nil)
		}
		for range 50 {
			c := recallCall{fmt.Sprint("c", r.IntN(n+2)), string(rune('a' + r.IntN(4)))}
			if r.IntN(3) == 0 {
				c.id = idAnew(c.id, r.IntN(3))
			}
			if plain.has(c) != indexed.has(c) || plain.firstOf(c.id) != indexed.firstOf(c.id) {
				t.Fatalf("seed %d: %v found %v at %d, indexed %v at %d", seed, c, plain.has(c), plain.firstOf(c.id), indexed.has(c), indexed.firstOf(c.id))
			}
			want := ""
			for i, o := range plain.calls {
				if o.id == c.id || o.id == firstCallID(c.id) {
					want = plain.ins[i]
					break
				}
			}
			if got := indexed.input(c.id); got != want {
				t.Fatalf("seed %d: the input of %q is %q, want %q", seed, c.id, got, want)
			}
		}
	}
}

// idAnew is id as a call that repeats it is given it, k telling them apart.
func idAnew(id string, k int) string {
	return fmt.Sprintf("%s%s%0*x", id, distinctMark, distinctLen, k)
}
