package gateway

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// A reply of very many calls is read in time in line with their number: a
// call isn't looked for among all the others, whole or streamed, given on
// or only passed through.
func TestManyCallsAreReadOnce(t *testing.T) {
	n, most := 60_000, 3*time.Second
	if raceOn {
		n = 4_800 // each step costs more than ten times as much there
	}
	added := func(i int, typ string) string {
		return fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"type":%q,"id":"i%d","call_id":"c%d","name":"read"}}`, i, typ, i, i)
	}
	ended := func(i int, typ string) string {
		return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, itemOfCall(i, typ))
	}
	each := func(n int, line func(i int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = line(i)
		}
		return out
	}
	completed := func(items []string) []string {
		return []string{`{"type":"response.completed","response":{"status":"completed","output":[` + strings.Join(items, ",") + `]}}`}
	}
	decoded := func(lines ...[]string) func() int {
		return func() int {
			d, calls := &responsesDecoder{}, 0
			for _, data := range slices.Concat(lines...) {
				if err := d.decode(data, func(ev Event) {
					if ev.Kind == KToolStart {
						calls++
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			return calls
		}
	}
	relayed := func(lines ...[]string) func() int {
		return func() int {
			tidy, ends := &unendedTidy{}, 0
			for _, data := range slices.Concat(lines...) {
				ends += strings.Count(string(tidy.write([]byte("data: "+data+"\n\n"))), `"response.output_item.done"`)
			}
			return ends
		}
	}
	const function, custom = "function_call", "custom_tool_call"
	addedAll := func(n int, typ string) []string { return each(n, func(i int) string { return added(i, typ) }) }
	endedAll := func(n int, typ string) []string { return each(n, func(i int) string { return ended(i, typ) }) }
	backwards := func(n int) []string { return each(n, func(i int) string { return ended(n-1-i, function) }) }
	listed := func(n int) []string {
		return completed(each(n, func(i int) string { return itemOfCall(i, function) }))
	}
	for _, c := range []struct {
		name string
		read func(n int) func() int // the calls it read of n
	}{
		{"ids", func(n int) func() int {
			var res Result
			for i := range n {
				res.Parts = append(res.Parts, Part{Kind: ToolCall, ID: fmt.Sprint("call_", i)})
			}
			return func() int {
				// half of them are the conversation's already
				changed := 0
				for i, p := range distinctIDResult(res, []Message{{Role: "assistant", Parts: res.Parts[:n/2]}}).Parts {
					if p.ID != res.Parts[i].ID {
						changed++
					}
				}
				return 2 * changed
			}
		}},
		{"in order", func(n int) func() int { return decoded(addedAll(n, function), endedAll(n, function)) }},
		{"backwards", func(n int) func() int { return decoded(addedAll(n, function), backwards(n)) }},
		{"while one is open", func(n int) func() int {
			// the first's arguments are on their way while the others end
			return decoded(addedAll(n, function),
				[]string{`{"type":"response.function_call_arguments.delta","output_index":0,"item_id":"i0","delta":"{"}`},
				each(n, func(i int) string { return ended((i+1)%n, function) }))
		}},
		{"custom", func(n int) func() int { return decoded(addedAll(n, custom), endedAll(n, custom)) }},
		{"listed at the end", func(n int) func() int { return decoded(addedAll(n, function), listed(n)) }},
		{"relayed", func(n int) func() int { return relayed(addedAll(n, function), backwards(n)) }},
		{"relayed, listed at the end", func(n int) func() int { return relayed(addedAll(n, function), listed(n)) }},
		{"relayed, only listed", func(n int) func() int { return relayed(listed(n)) }},
		{"relayed, all of one id", func(n int) func() int {
			return relayed(each(n, func(i int) string {
				return fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"type":"message","id":"m"}}`, i)
			}), completed(each(n, func(int) string {
				// under their id, and none of them
				return `{"id":"m","status":"incomplete","type":"message"}`
			})))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			took := func(n int) time.Duration {
				read := c.read(n)
				start := time.Now()
				if got := read(); got != n {
					t.Errorf("%d calls, want %d", got, n)
				}
				return time.Since(start)
			}
			// in line with their number is eight times as long, by its
			// square 64; a slow computer is slow with both, and one that is
			// busy for a moment isn't at every try
			var many, few time.Duration
			for range 3 {
				few = min(took(n/8), took(n/8))
				if many = took(n); many < most || many < 2*8*few {
					return
				}
			}
			t.Errorf("%d calls took %v, and %d took %v", n, many, n/8, few)
		})
	}
}

func itemOfCall(i int, typ string) string {
	key := "arguments"
	if typ == "custom_tool_call" {
		key = "input"
	}
	return fmt.Sprintf(`{"type":%q,"id":"i%d","call_id":"c%d","name":"read","status":"completed",%q:"{}"}`, typ, i, i, key)
}

type listTestItem struct {
	k [3]foundBy
	inOpen
}

func (i *listTestItem) keys() [3]foundBy { return i.k }

// An openList answers as a plain list looked through one by one would,
// however many it holds and whatever they share.
func TestOpenListAsAPlainList(t *testing.T) {
	for seed := range uint64(2_000) {
		r := rand.New(rand.NewPCG(seed, 1))
		var l openList[*listTestItem]
		var plain []*listTestItem
		kinds, most := 1+r.IntN(30), 1+r.IntN(80)
		key := func() foundBy {
			switch r.IntN(3) {
			case 0:
				return foundBy{}
			case 1:
				return keyOfID(fmt.Sprint(r.IntN(kinds)))
			}
			return keyOfPlace(int64(r.IntN(kinds)))
		}
		for range 300 {
			if len(plain) < most && r.IntN(5) > 1 {
				it := &listTestItem{k: [3]foundBy{key(), key()}}
				if it.k[0] == it.k[1] {
					it.k[1] = foundBy{}
				}
				l.add(it)
				plain = append(plain, it)
			} else if len(plain) > 0 {
				i := r.IntN(len(plain))
				if r.IntN(2) == 0 {
					i = 0
				}
				l.drop(plain[i])
				l.drop(plain[i]) // twice is once
				plain = slices.Delete(plain, i, i+1)
			}
			var first, want *listTestItem
			if len(plain) > 0 {
				first = plain[0]
			}
			k := key()
			if i := slices.IndexFunc(plain, func(it *listTestItem) bool { return slices.Contains(it.k[:], k) }); i >= 0 {
				want = plain[i]
			}
			if k.isNone() {
				want = nil
			}
			if l.first() != first || !k.isNone() && l.find(k) != want || l.n != len(plain) || !slices.Equal(l.all(), plain) {
				t.Fatalf("seed %d: %d items, want %d; first %v, want %v; %v is %v, want %v", seed, l.n, len(plain), l.first(), first, k, l.find(k), want)
			}
		}
	}
}
